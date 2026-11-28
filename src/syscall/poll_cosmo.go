// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// ppoll on a macOS host, over select.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

// Apple's own poll does not watch a device, and a terminal is one. Its select
// does.

// pollFd is Linux's struct pollfd.
type pollFd struct {
	fd      int32
	events  int16
	revents int16
}

// Linux's poll events, from include/uapi/asm-generic/poll.h.
const (
	pollIn     = 0x1
	pollPri    = 0x2
	pollOut    = 0x4
	pollNval   = 0x20
	pollRdNorm = 0x40
	pollWrNorm = 0x100
)

// darwinFdSetSize is Apple's FD_SETSIZE, the number of descriptors one select takes.
const darwinFdSetSize = 1024

// darwinFdSet is a set of descriptors as select reads it: one bit each, least significant first.
type darwinFdSet [darwinFdSetSize / 64]uint64

func (set *darwinFdSet) add(fd int32)      { set[fd/64] |= 1 << (uint(fd) % 64) }
func (set *darwinFdSet) has(fd int32) bool { return set[fd/64]&(1<<(uint(fd)%64)) != 0 }

// darwinPollTrap reports whether a syscall is a ppoll on a macOS host.
//
//go:nosplit
func darwinPollTrap(trap uintptr) bool {
	return trap == SYS_PPOLL && cosmo.Darwin()
}

// darwinPollSyscall serves the ppoll. The addresses become pointers here,
// where the stack cannot move.
//
//go:nosplit
func darwinPollSyscall(a1, a2, a3 uintptr) (r1, r2 uintptr, err Errno) {
	return darwinPoll((*pollFd)(unsafe.Pointer(a1)), int(a2), (*Timespec)(unsafe.Pointer(a3)))
}

// darwinPoll waits until one of count descriptors is ready, or for timeout. A nil timeout waits with no end.
func darwinPoll(first *pollFd, count int, timeout *Timespec) (r1, r2 uintptr, err Errno) {
	if count < 0 || (count > 0 && first == nil) {
		return ^uintptr(0), 0, EINVAL
	}
	fds := unsafe.Slice(first, count)
	for idx := range fds {
		fds[idx].revents = 0
		if fds[idx].fd >= darwinFdSetSize {
			return ^uintptr(0), 0, EINVAL
		}
	}
	found, failure := darwinPollSelect(fds, timeout)
	if failure != EBADF {
		if failure != 0 {
			return ^uintptr(0), 0, failure
		}
		return uintptr(found), 0, 0
	}
	// select refuses the whole set for one closed descriptor. poll names that descriptor and answers for the rest at once.
	closed := 0
	for idx := range fds {
		if fds[idx].fd < 0 {
			continue
		}
		if _, _, probe := hostSyscall6(SYS_FCNTL, uintptr(fds[idx].fd), F_GETFD, 0, 0, 0, 0); probe == EBADF {
			fds[idx].revents = pollNval
			closed++
		}
	}
	found, failure = darwinPollSelect(fds, &Timespec{})
	if failure != 0 {
		return ^uintptr(0), 0, failure
	}
	return uintptr(found + closed), 0, 0
}

// darwinPollSelect runs one select over the descriptors that carry no answer
// yet. It writes each's ready events and reports how many it answered for.
func darwinPollSelect(fds []pollFd, timeout *Timespec) (int, Errno) {
	var reads, writes, urgent darwinFdSet
	highest := int32(-1)
	for idx := range fds {
		entry := &fds[idx]
		if entry.fd < 0 || entry.revents != 0 {
			continue
		}
		if entry.events&(pollIn|pollRdNorm) != 0 {
			reads.add(entry.fd)
		}
		if entry.events&(pollOut|pollWrNorm) != 0 {
			writes.add(entry.fd)
		}
		if entry.events&pollPri != 0 {
			urgent.add(entry.fd)
		}
		highest = max(highest, entry.fd)
	}
	_, _, failure := hostSyscall6(SYS_PSELECT6, uintptr(highest+1), uintptr(unsafe.Pointer(&reads)),
		uintptr(unsafe.Pointer(&writes)), uintptr(unsafe.Pointer(&urgent)), uintptr(unsafe.Pointer(timeout)), 0)
	if failure != 0 {
		return 0, failure
	}
	found := 0
	for idx := range fds {
		entry := &fds[idx]
		if entry.fd < 0 || entry.revents != 0 {
			continue
		}
		if reads.has(entry.fd) {
			entry.revents |= entry.events & (pollIn | pollRdNorm)
		}
		if writes.has(entry.fd) {
			entry.revents |= entry.events & (pollOut | pollWrNorm)
		}
		if urgent.has(entry.fd) {
			entry.revents |= pollPri
		}
		if entry.revents != 0 {
			found++
		}
	}
	return found, 0
}
