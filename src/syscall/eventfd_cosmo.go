// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// eventfd on a macOS host, which has no such call.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"sync"
	"sync/atomic"
	"unsafe"
)

// The descriptor a caller gets is one end of a socket pair. The count is
// here, and a read or a write of the descriptor works on the count.

const (
	linuxEFD_SEMAPHORE = 0x1
	linuxEFD_NONBLOCK  = 0x800
	linuxEFD_CLOEXEC   = 0x80000

	// eventfdMax is the largest count an eventfd holds.
	eventfdMax = ^uint64(0) - 1
	// eventfdTokens bounds the bytes that wait in the socket.
	eventfdTokens = 16
	// eventfdSize is the size of the value a read or a write moves.
	eventfdSize = 8
)

type eventfdInstance struct {
	mu        sync.Mutex
	changed   sync.Cond // on mu: the count changed, or a descriptor closed
	count     uint64
	semaphore bool
	signal    int // the end of the pair the caller does not see
	tokens    int // bytes that wait in the caller's end
	open      int // descriptors that name this instance
}

var eventfds struct {
	sync.Mutex
	m map[int]*eventfdInstance
}

// eventfdFds is the published list of live descriptors, a *[]int32. A nosplit check reads it with no lock.
var eventfdFds unsafe.Pointer

// eventfdTrap reports whether trap makes an eventfd on a host with none.
//
//go:nosplit
func eventfdTrap(trap uintptr) bool {
	return (trap == SYS_EVENTFD2 || trap == eventfdOldTrap) && cosmo.Darwin()
}

// eventfdFd reports whether fd is a live eventfd of this emulation.
//
//go:nosplit
func eventfdFd(fd uintptr) bool {
	list := (*[]int32)(atomic.LoadPointer(&eventfdFds))
	if list == nil {
		return false
	}
	for _, known := range *list {
		if uintptr(known) == fd {
			return true
		}
	}
	return false
}

// eventfdFdTrap reports whether a syscall works on a live eventfd in a way
// that differs from its socket.
//
//go:nosplit
func eventfdFdTrap(trap, a1 uintptr) bool {
	switch trap {
	case SYS_READ, SYS_WRITE, SYS_CLOSE:
		return eventfdFd(a1)
	}
	return false
}

// eventfdDupTrap reports whether a syscall duplicates a live eventfd, or
// puts another descriptor in the place of one.
//
//go:nosplit
func eventfdDupTrap(trap, a1, a2 uintptr) bool {
	switch trap {
	case SYS_FCNTL:
		return (a2 == F_DUPFD || a2 == F_DUPFD_CLOEXEC) && eventfdFd(a1)
	case SYS_DUP:
		return eventfdFd(a1)
	case SYS_DUP3, inotifyDup2Trap:
		return eventfdFd(a1) || eventfdFd(a2)
	}
	return false
}

// eventfdFdSyscall serves a read or a write. The pointer may be into the
// caller's stack, and the emulation can grow that stack.
//
//go:nosplit
func eventfdFdSyscall(trap, a1, a2, a3 uintptr) (r1, r2 uintptr, err Errno) {
	return epollResult(eventfdTransfer(trap == SYS_WRITE, int(a1), unsafe.Pointer(a2), int(a3)))
}

// eventfdPublish makes eventfdFds match the table. The caller holds its lock.
func eventfdPublish() {
	if len(eventfds.m) == 0 {
		atomic.StorePointer(&eventfdFds, nil)
		return
	}
	list := make([]int32, 0, len(eventfds.m))
	for fd := range eventfds.m {
		list = append(list, int32(fd))
	}
	atomic.StorePointer(&eventfdFds, unsafe.Pointer(&list))
}

// eventfdCreate serves eventfd and eventfd2.
func eventfdCreate(trap, initial, flags uintptr) (r1, r2 uintptr, err Errno) {
	if trap != SYS_EVENTFD2 {
		flags = 0
	}
	if flags&^uintptr(linuxEFD_SEMAPHORE|linuxEFD_NONBLOCK|linuxEFD_CLOEXEC) != 0 {
		return epollResult(0, EINVAL)
	}
	pair, failure := Socketpair(AF_UNIX, SOCK_STREAM|SOCK_NONBLOCK|SOCK_CLOEXEC, 0)
	if failure != nil {
		return epollResult(0, failure.(Errno))
	}
	user, signal := pair[0], pair[1]
	if flags&linuxEFD_CLOEXEC == 0 {
		_, failure = fcntl(user, F_SETFD, 0)
	}
	if failure == nil && flags&linuxEFD_NONBLOCK == 0 {
		failure = SetNonblock(user, false)
	}
	if failure != nil {
		hostSyscall6(SYS_CLOSE, uintptr(user), 0, 0, 0, 0, 0)
		hostSyscall6(SYS_CLOSE, uintptr(signal), 0, 0, 0, 0, 0)
		return epollResult(0, failure.(Errno))
	}
	instance := &eventfdInstance{
		count:     uint64(uint32(initial)),
		semaphore: flags&linuxEFD_SEMAPHORE != 0,
		signal:    signal,
		open:      1,
	}
	instance.changed.L = &instance.mu
	instance.mu.Lock()
	instance.signalLocked()
	instance.mu.Unlock()
	eventfds.Lock()
	if eventfds.m == nil {
		eventfds.m = make(map[int]*eventfdInstance)
	}
	eventfds.m[user] = instance
	eventfdPublish()
	eventfds.Unlock()
	return uintptr(user), 0, 0
}

// eventfdTransfer serves a read or a write of size bytes at buf.
func eventfdTransfer(write bool, fd int, buf unsafe.Pointer, size int) (uintptr, Errno) {
	eventfds.Lock()
	instance := eventfds.m[fd]
	eventfds.Unlock()
	if instance == nil {
		return 0, EBADF
	}
	if size < eventfdSize {
		return 0, EINVAL
	}
	if buf == nil {
		return 0, EFAULT
	}
	// The buffer has no alignment a uint64 needs.
	bytes := (*[eventfdSize]byte)(buf)
	var value uint64
	if write {
		*(*[eventfdSize]byte)(unsafe.Pointer(&value)) = *bytes
		if failure := instance.add(fd, value); failure != 0 {
			return 0, failure
		}
		return eventfdSize, 0
	}
	value, failure := instance.take(fd)
	if failure != 0 {
		return 0, failure
	}
	*bytes = *(*[eventfdSize]byte)(unsafe.Pointer(&value))
	return eventfdSize, 0
}

// eventfdNonblock reports whether fd is in nonblocking mode now. A caller
// can change the mode after it makes the descriptor.
func eventfdNonblock(fd int) bool {
	flags, failure := fcntl(fd, F_GETFL, 0)
	return failure == nil && flags&O_NONBLOCK != 0
}

// add is a write: it adds value to the count. It waits while the sum does
// not fit, as Linux does.
func (e *eventfdInstance) add(fd int, value uint64) Errno {
	if value == ^uint64(0) {
		return EINVAL
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for value > eventfdMax-e.count {
		if e.open == 0 {
			return EBADF
		}
		if eventfdNonblock(fd) {
			return EAGAIN
		}
		e.changed.Wait()
	}
	e.count += value
	e.signalLocked()
	e.changed.Broadcast()
	return 0
}

// take is a read: it returns the count and sets it to zero. In semaphore
// mode it returns one and takes one. It waits while the count is zero.
func (e *eventfdInstance) take(fd int) (uint64, Errno) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for e.count == 0 {
		if e.open == 0 {
			return 0, EBADF
		}
		if eventfdNonblock(fd) {
			return 0, EAGAIN
		}
		e.changed.Wait()
	}
	value := e.count
	if e.semaphore {
		value = 1
	}
	e.count -= value
	e.drainLocked(fd)
	e.signalLocked()
	e.changed.Broadcast()
	return value, 0
}

// signalLocked makes the caller's end readable when the count is not zero.
// Each call adds a byte, so a waiter that asked for edges sees each write.
func (e *eventfdInstance) signalLocked() {
	if e.count == 0 || e.open == 0 || e.tokens >= eventfdTokens {
		return
	}
	var token [1]byte
	sent, _, failure := hostSyscall6(SYS_WRITE, uintptr(e.signal), uintptr(unsafe.Pointer(&token[0])), 1, 0, 0, 0)
	if failure == 0 && sent == 1 {
		e.tokens++
	}
}

// drainLocked reads the bytes that wait in the caller's end. It asks for
// no more than this instance wrote, so the read does not wait.
func (e *eventfdInstance) drainLocked(fd int) {
	var sink [eventfdTokens]byte
	for e.tokens > 0 {
		got, _, failure := hostSyscall6(SYS_READ, uintptr(fd), uintptr(unsafe.Pointer(&sink[0])), uintptr(e.tokens), 0, 0, 0)
		if failure == EINTR {
			continue
		}
		if failure != 0 || got == 0 {
			return
		}
		e.tokens -= int(got)
	}
}

// release drops one descriptor. The last one closes the hidden end of the
// pair, under the lock that signalLocked writes to it under.
func (e *eventfdInstance) release() {
	e.mu.Lock()
	e.open--
	if e.open == 0 {
		hostSyscall6(SYS_CLOSE, uintptr(e.signal), 0, 0, 0, 0, 0)
	}
	e.changed.Broadcast()
	e.mu.Unlock()
}

// eventfdForget stops fd meaning an eventfd, before the descriptor number
// can be used again.
func eventfdForget(fd int) {
	eventfds.Lock()
	instance := eventfds.m[fd]
	delete(eventfds.m, fd)
	eventfdPublish()
	eventfds.Unlock()
	if instance != nil {
		instance.release()
	}
}

// eventfdDup runs a call that duplicates a descriptor, and makes the table
// match what the descriptors mean after it. A dup2 or dup3 closes the
// descriptor it puts the copy in.
func eventfdDup(trap, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err Errno) {
	named := trap == SYS_DUP3 || trap == inotifyDup2Trap
	r1, r2, err = hostSyscall6(trap, a1, a2, a3, a4, a5, a6)
	if err != 0 || (named && a1 == a2) {
		return r1, r2, err
	}
	target := int(r1)
	if named {
		target = int(a2)
	}
	eventfds.Lock()
	replaced := eventfds.m[target]
	source := eventfds.m[int(a1)]
	if source != nil {
		source.mu.Lock()
		source.open++
		source.mu.Unlock()
		eventfds.m[target] = source
	} else {
		delete(eventfds.m, target)
	}
	eventfdPublish()
	eventfds.Unlock()
	if replaced != nil {
		replaced.release()
	}
	return r1, r2, 0
}
