// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// splice and vmsplice on a macOS host, which has neither.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

// A splice here reads the bytes and writes them. Bytes it read from a pipe
// and could not write are lost, where Linux leaves them in the pipe.

const (
	linuxSPLICE_F_MOVE     = 0x1
	linuxSPLICE_F_NONBLOCK = 0x2
	linuxSPLICE_F_MORE     = 0x4
	linuxSPLICE_F_GIFT     = 0x8
	linuxSpliceFlags       = linuxSPLICE_F_MOVE | linuxSPLICE_F_NONBLOCK | linuxSPLICE_F_MORE | linuxSPLICE_F_GIFT

	// spliceChunk is the most one splice moves.
	spliceChunk = 1 << 16
	// spliceSure is PIPE_BUF: what a pipe takes with no wait when a poll finds it writable.
	spliceSure = 4096
	// pollForever is the time limit of a poll with none.
	pollForever = -1
)

// pipeCallTrap reports whether trap is one of the calls of this file on a host with none.
//
//go:nosplit
func pipeCallTrap(trap uintptr) bool {
	return (trap == SYS_SPLICE || trap == SYS_VMSPLICE) && cosmo.Darwin()
}

// pipeCallSyscall serves a trapped call. The offsets may be on the caller's
// stack, and the work below can grow that stack.
//
//go:nosplit
func pipeCallSyscall(trap, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err Errno) {
	if trap == SYS_VMSPLICE {
		return epollResult(vmspliceWrite(int(a1), a2, a3, a4))
	}
	return epollResult(spliceCopy(int(a1), (*int64)(unsafe.Pointer(a2)), int(a3), (*int64)(unsafe.Pointer(a4)), int(a5), a6))
}

// pollReady reports whether a poll finds fd ready for events within nanos.
func pollReady(fd int, events int16, nanos int64) (bool, Errno) {
	entry := pollFd{fd: int32(fd), events: events}
	var limit *Timespec
	if nanos != pollForever {
		value := NsecToTimespec(nanos)
		limit = &value
	}
	for {
		n, _, failure := Syscall6(SYS_PPOLL, uintptr(unsafe.Pointer(&entry)), 1, uintptr(unsafe.Pointer(limit)), 0, 0, 0)
		if failure == EINTR {
			continue
		}
		return n == 1, failure
	}
}

// isPipe reports whether fd is a pipe.
func isPipe(fd int) (bool, Errno) {
	var st Stat_t
	if failure := Fstat(fd, &st); failure != nil {
		return false, failure.(Errno)
	}
	return st.Mode&S_IFMT == S_IFIFO, 0
}

// spliceCopy moves up to length bytes from one descriptor to another, one
// of which is a pipe. A nil offset is the descriptor's own, which then moves.
func spliceCopy(from int, fromAt *int64, to int, toAt *int64, length int, flags uintptr) (uintptr, Errno) {
	if flags&^uintptr(linuxSpliceFlags) != 0 || length < 0 {
		return 0, EINVAL
	}
	fromPipe, failure := isPipe(from)
	if failure != 0 {
		return 0, failure
	}
	toPipe, failure := isPipe(to)
	if failure != 0 {
		return 0, failure
	}
	if !fromPipe && !toPipe {
		return 0, EINVAL
	}
	if (fromPipe && fromAt != nil) || (toPipe && toAt != nil) {
		return 0, ESPIPE
	}
	if length == 0 {
		return 0, 0
	}
	size := min(length, spliceChunk)
	if flags&linuxSPLICE_F_NONBLOCK != 0 {
		// The copy must not wait, so it takes no more than the output has room for.
		size = min(size, spliceSure)
		for _, side := range [...]struct {
			fd     int
			events int16
		}{{to, pollOut}, {from, pollIn}} {
			ready, failure := pollReady(side.fd, side.events, 0)
			if failure != 0 {
				return 0, failure
			}
			if !ready {
				return 0, EAGAIN
			}
		}
	}
	buf := make([]byte, size)
	var got int
	for {
		var failure error
		if fromAt != nil {
			got, failure = pread(from, buf, *fromAt)
		} else {
			got, failure = read(from, buf)
		}
		if failure == EINTR {
			continue
		}
		if failure != nil {
			return 0, failure.(Errno)
		}
		break
	}
	if fromAt != nil {
		*fromAt += int64(got)
	}
	for written := 0; written < got; {
		var put int
		var failure error
		if toAt != nil {
			put, failure = pwrite(to, buf[written:got], *toAt)
		} else {
			put, failure = write(to, buf[written:got])
		}
		switch failure {
		case nil:
		case EINTR:
			continue
		case EAGAIN:
			// The bytes are out of the input, so the copy waits for room.
			if _, failure := pollReady(to, pollOut, pollForever); failure != 0 {
				return copyRangeEnd(written, failure)
			}
			continue
		default:
			return copyRangeEnd(written, failure)
		}
		if toAt != nil {
			*toAt += int64(put)
		}
		written += put
	}
	return uintptr(got), 0
}

// vmspliceWrite writes the memory of a caller to a pipe.
func vmspliceWrite(fd int, vectors, count, flags uintptr) (uintptr, Errno) {
	if flags&^uintptr(linuxSpliceFlags) != 0 {
		return 0, EINVAL
	}
	pipe, failure := isPipe(fd)
	if failure != 0 {
		return 0, failure
	}
	if !pipe {
		return 0, EBADF
	}
	if flags&linuxSPLICE_F_NONBLOCK != 0 {
		ready, failure := pollReady(fd, pollOut, 0)
		if failure != 0 {
			return 0, failure
		}
		if !ready {
			return 0, EAGAIN
		}
	}
	wrote, _, failure := Syscall(SYS_WRITEV, uintptr(fd), vectors, count)
	return wrote, failure
}
