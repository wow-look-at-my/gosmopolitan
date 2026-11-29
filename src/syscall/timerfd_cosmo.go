// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// timerfd on a macOS host, which has no such call.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"sync"
	"sync/atomic"
	"unsafe"
)

// The descriptor a caller gets is one end of a socket pair. The timer is
// here.

const (
	linuxTFD_NONBLOCK      = 0x800
	linuxTFD_CLOEXEC       = 0x80000
	linuxTFD_TIMER_ABSTIME = 0x1

	// timerfdSize is the size of the count a read moves.
	timerfdSize = 8
	// timerfdForever is the wait of a timer that is not set.
	timerfdForever = -1

	nanosPerSecond = 1000000000
	nanosPerMicro  = 1000
)

// timerfdSpec is Linux's struct itimerspec.
type timerfdSpec struct {
	Interval Timespec
	Value    Timespec
}

type timerfdInstance struct {
	mu      sync.Mutex
	changed sync.Cond // on mu: the timer fired, a caller set it, or a descriptor closed
	clock   uintptr
	// next is when the timer fires, in nanoseconds of the clock. Zero is a timer that is not set.
	next     int64
	interval int64
	signal   int  // the end of the pair the caller does not see
	ready    bool // a byte waits in the caller's end
	// wake is a socket pair. A byte in it tells the waiter that the timer changed.
	wake [2]int
	open int // descriptors that name this instance
}

var timerfds struct {
	sync.Mutex
	m map[int]*timerfdInstance
}

// timerfdFds is the published list of live descriptors, a *[]int32. A nosplit check reads it with no lock.
var timerfdFds unsafe.Pointer

// timerfdTrap reports whether trap is a timerfd call on a host with none.
//
//go:nosplit
func timerfdTrap(trap uintptr) bool {
	return (trap == SYS_TIMERFD_CREATE || trap == SYS_TIMERFD_SETTIME || trap == SYS_TIMERFD_GETTIME) && cosmo.Darwin()
}

// timerfdFd reports whether fd is a live timerfd of this emulation.
//
//go:nosplit
func timerfdFd(fd uintptr) bool {
	list := (*[]int32)(atomic.LoadPointer(&timerfdFds))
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

// timerfdFdTrap reports whether a syscall works on a live timerfd in a way
// that differs from its socket.
//
//go:nosplit
func timerfdFdTrap(trap, a1 uintptr) bool {
	switch trap {
	case SYS_READ, SYS_WRITE, SYS_CLOSE:
		return timerfdFd(a1)
	}
	return false
}

// timerfdDupTrap reports whether a syscall duplicates a live timerfd, or
// puts another descriptor in the place of one.
//
//go:nosplit
func timerfdDupTrap(trap, a1, a2 uintptr) bool {
	switch trap {
	case SYS_FCNTL:
		return (a2 == F_DUPFD || a2 == F_DUPFD_CLOEXEC) && timerfdFd(a1)
	case SYS_DUP:
		return timerfdFd(a1)
	case SYS_DUP3, inotifyDup2Trap:
		return timerfdFd(a1) || timerfdFd(a2)
	}
	return false
}

// timerfdSyscall serves a trapped timerfd call. A pointer may be into the
// caller's stack, and the emulation can grow that stack.
//
//go:nosplit
func timerfdSyscall(trap, a1, a2, a3, a4 uintptr) (r1, r2 uintptr, err Errno) {
	switch trap {
	case SYS_TIMERFD_CREATE:
		return timerfdCreate(a1, a2)
	case SYS_TIMERFD_SETTIME:
		return epollResult(0, timerfdSet(int(a1), a2, (*timerfdSpec)(unsafe.Pointer(a3)), (*timerfdSpec)(unsafe.Pointer(a4))))
	}
	return epollResult(0, timerfdGet(int(a1), (*timerfdSpec)(unsafe.Pointer(a2))))
}

// timerfdFdSyscall serves a read or a write. A timerfd takes no write.
//
//go:nosplit
func timerfdFdSyscall(trap, a1, a2, a3 uintptr) (r1, r2 uintptr, err Errno) {
	if trap == SYS_WRITE {
		return epollResult(0, EINVAL)
	}
	return epollResult(timerfdRead(int(a1), unsafe.Pointer(a2), int(a3)))
}

// timerfdPublish makes timerfdFds match the table. The caller holds its lock.
func timerfdPublish() {
	if len(timerfds.m) == 0 {
		atomic.StorePointer(&timerfdFds, nil)
		return
	}
	list := make([]int32, 0, len(timerfds.m))
	for fd := range timerfds.m {
		list = append(list, int32(fd))
	}
	atomic.StorePointer(&timerfdFds, unsafe.Pointer(&list))
}

// timerfdNow reads a clock, in nanoseconds.
func timerfdNow(clock uintptr) (int64, Errno) {
	var now Timespec
	if _, _, failure := RawSyscall(SYS_CLOCK_GETTIME, clock, uintptr(unsafe.Pointer(&now)), 0); failure != 0 {
		return 0, failure
	}
	return TimespecToNsec(now), 0
}

// timerfdClose closes descriptors a call that failed made.
func timerfdClose(fds ...int) {
	for _, fd := range fds {
		hostSyscall6(SYS_CLOSE, uintptr(fd), 0, 0, 0, 0, 0)
	}
}

// timerfdCreate serves timerfd_create.
func timerfdCreate(clock, flags uintptr) (r1, r2 uintptr, err Errno) {
	if flags&^uintptr(linuxTFD_NONBLOCK|linuxTFD_CLOEXEC) != 0 {
		return epollResult(0, EINVAL)
	}
	// A clock the host cannot read is one no timer can use.
	if _, failure := timerfdNow(clock); failure != 0 {
		return epollResult(0, EINVAL)
	}
	pair, failure := Socketpair(AF_UNIX, SOCK_STREAM|SOCK_NONBLOCK|SOCK_CLOEXEC, 0)
	if failure != nil {
		return epollResult(0, failure.(Errno))
	}
	user, signal := pair[0], pair[1]
	wake, failure := Socketpair(AF_UNIX, SOCK_STREAM|SOCK_CLOEXEC, 0)
	if failure != nil {
		timerfdClose(user, signal)
		return epollResult(0, failure.(Errno))
	}
	if flags&linuxTFD_CLOEXEC == 0 {
		_, failure = fcntl(user, F_SETFD, 0)
	}
	if failure == nil && flags&linuxTFD_NONBLOCK == 0 {
		failure = SetNonblock(user, false)
	}
	if failure == nil {
		// The waiter reads one end with a time limit. A full pair must not hold the writer of the other.
		failure = SetNonblock(wake[1], true)
	}
	if failure == nil {
		// A host that takes no time limit cannot run the timer.
		failure = SetsockoptTimeval(wake[0], SOL_SOCKET, SO_RCVTIMEO, &Timeval{})
	}
	if failure != nil {
		timerfdClose(user, signal, wake[0], wake[1])
		return epollResult(0, failure.(Errno))
	}
	instance := &timerfdInstance{clock: clock, signal: signal, wake: [2]int{wake[0], wake[1]}, open: 1}
	instance.changed.L = &instance.mu
	timerfds.Lock()
	if timerfds.m == nil {
		timerfds.m = make(map[int]*timerfdInstance)
	}
	timerfds.m[user] = instance
	timerfdPublish()
	timerfds.Unlock()
	go instance.wait()
	return uintptr(user), 0, 0
}

// timerfdOf returns the instance of a descriptor.
func timerfdOf(fd int) *timerfdInstance {
	timerfds.Lock()
	defer timerfds.Unlock()
	return timerfds.m[fd]
}

// timerfdNanos returns a time of a caller in nanoseconds. The second result is false for a time Linux refuses.
func timerfdNanos(value Timespec) (int64, bool) {
	if value.Sec < 0 || value.Nsec < 0 || value.Nsec >= nanosPerSecond {
		return 0, false
	}
	return TimespecToNsec(value), true
}

// timerfdSet serves timerfd_settime.
func timerfdSet(fd int, flags uintptr, value, old *timerfdSpec) Errno {
	instance := timerfdOf(fd)
	if instance == nil {
		return EBADF
	}
	if value == nil {
		return EFAULT
	}
	if flags&^uintptr(linuxTFD_TIMER_ABSTIME) != 0 {
		return EINVAL
	}
	first, good := timerfdNanos(value.Value)
	interval, goodInterval := timerfdNanos(value.Interval)
	if !good || !goodInterval {
		return EINVAL
	}
	instance.mu.Lock()
	defer instance.mu.Unlock()
	now, failure := timerfdNow(instance.clock)
	if failure != 0 {
		return failure
	}
	if old != nil {
		*old = instance.leftLocked(now)
	}
	// A new setting forgets the times the timer fired before it.
	instance.drainLocked(fd)
	switch {
	case first == 0:
		instance.next, instance.interval = 0, 0
	case flags&linuxTFD_TIMER_ABSTIME != 0:
		instance.next, instance.interval = first, interval
	default:
		instance.next, instance.interval = now+first, interval
	}
	instance.kickLocked()
	instance.changed.Broadcast()
	return 0
}

// timerfdGet serves timerfd_gettime.
func timerfdGet(fd int, value *timerfdSpec) Errno {
	instance := timerfdOf(fd)
	if instance == nil {
		return EBADF
	}
	if value == nil {
		return EFAULT
	}
	instance.mu.Lock()
	defer instance.mu.Unlock()
	now, failure := timerfdNow(instance.clock)
	if failure != 0 {
		return failure
	}
	*value = instance.leftLocked(now)
	return 0
}

// timerfdRead serves a read: the times the timer fired since the last
// read. It waits while that count is zero.
func timerfdRead(fd int, buf unsafe.Pointer, size int) (uintptr, Errno) {
	instance := timerfdOf(fd)
	if instance == nil {
		return 0, EBADF
	}
	if size < timerfdSize {
		return 0, EINVAL
	}
	if buf == nil {
		return 0, EFAULT
	}
	instance.mu.Lock()
	defer instance.mu.Unlock()
	for {
		if instance.open == 0 {
			return 0, EBADF
		}
		now, failure := timerfdNow(instance.clock)
		if failure != 0 {
			return 0, failure
		}
		if count := instance.takeLocked(now); count > 0 {
			instance.drainLocked(fd)
			instance.kickLocked()
			// The buffer has no alignment a uint64 needs.
			*(*[timerfdSize]byte)(buf) = *(*[timerfdSize]byte)(unsafe.Pointer(&count))
			return timerfdSize, 0
		}
		if eventfdNonblock(fd) {
			return 0, EAGAIN
		}
		instance.changed.Wait()
	}
}

// takeLocked returns the times the timer fired up to now, and moves the timer past them.
func (t *timerfdInstance) takeLocked(now int64) uint64 {
	if t.next == 0 || now < t.next {
		return 0
	}
	if t.interval == 0 {
		t.next = 0
		return 1
	}
	count := 1 + (now-t.next)/t.interval
	t.next += count * t.interval
	return uint64(count)
}

// leftLocked returns the time until the timer fires next, and its interval.
func (t *timerfdInstance) leftLocked(now int64) timerfdSpec {
	if t.next == 0 {
		return timerfdSpec{}
	}
	left := t.next - now
	if left < 0 {
		left = 0
		if t.interval > 0 {
			left = t.interval - (now-t.next)%t.interval
		}
	}
	return timerfdSpec{Interval: NsecToTimespec(t.interval), Value: NsecToTimespec(left)}
}

// fireLocked puts a byte in the caller's end, so that a poll sees the timer.
func (t *timerfdInstance) fireLocked() {
	if t.ready || t.open == 0 {
		return
	}
	var token [1]byte
	sent, _, failure := hostSyscall6(SYS_WRITE, uintptr(t.signal), uintptr(unsafe.Pointer(&token[0])), 1, 0, 0, 0)
	if failure == 0 && sent == 1 {
		t.ready = true
	}
	t.changed.Broadcast()
}

// drainLocked reads the byte that waits in the caller's end. It reads only
// a byte this instance wrote, so the read does not wait.
func (t *timerfdInstance) drainLocked(fd int) {
	var sink [1]byte
	for t.ready {
		got, _, failure := hostSyscall6(SYS_READ, uintptr(fd), uintptr(unsafe.Pointer(&sink[0])), 1, 0, 0, 0)
		if failure == EINTR {
			continue
		}
		if failure != 0 || got == 0 {
			return
		}
		t.ready = false
	}
}

// kickLocked tells the waiter that the timer changed. A pair that is full
// already holds a byte that tells it.
func (t *timerfdInstance) kickLocked() {
	var token [1]byte
	hostSyscall6(SYS_WRITE, uintptr(t.wake[1]), uintptr(unsafe.Pointer(&token[0])), 1, 0, 0, 0)
}

// wait runs for the life of the instance. It sleeps until the timer is due,
// or until a byte tells it that the timer changed.
func (t *timerfdInstance) wait() {
	for {
		t.mu.Lock()
		if t.open == 0 {
			timerfdClose(t.wake[0], t.wake[1])
			t.mu.Unlock()
			return
		}
		sleep := int64(timerfdForever)
		if t.next != 0 && !t.ready {
			now, failure := timerfdNow(t.clock)
			switch {
			case failure != 0 || now >= t.next:
				t.fireLocked()
			default:
				sleep = t.next - now
			}
		}
		t.mu.Unlock()
		timerfdSleep(t.wake[0], sleep)
	}
}

// timerfdSleep reads the bytes of a kick, and waits for one no longer than
// nanos. The time limit of a socket is the wait here, since a goroutine of
// this package has no timer of the runtime.
func timerfdSleep(fd int, nanos int64) {
	var limit Timeval
	if nanos != timerfdForever {
		// A limit of zero is no limit, so a wait is never shorter than the smallest limit.
		limit = NsecToTimeval(max(nanos, nanosPerMicro) + nanosPerMicro - 1)
	}
	// A limit the host refuses leaves the one before it, and the read then returns at the next kick.
	SetsockoptTimeval(fd, SOL_SOCKET, SO_RCVTIMEO, &limit)
	var sink [64]byte
	read(fd, sink[:])
}

// release drops one descriptor. The last one closes the hidden end of the
// pair, and the waiter then closes its own pair.
func (t *timerfdInstance) release() {
	t.mu.Lock()
	t.open--
	if t.open == 0 {
		hostSyscall6(SYS_CLOSE, uintptr(t.signal), 0, 0, 0, 0, 0)
		t.kickLocked()
	}
	t.changed.Broadcast()
	t.mu.Unlock()
}

// timerfdForget stops fd meaning a timerfd, before the descriptor number
// can be used again.
func timerfdForget(fd int) {
	timerfds.Lock()
	instance := timerfds.m[fd]
	delete(timerfds.m, fd)
	timerfdPublish()
	timerfds.Unlock()
	if instance != nil {
		instance.release()
	}
}

// timerfdDup runs a call that duplicates a descriptor, and makes the table
// match what the descriptors mean after it. A dup2 or dup3 closes the
// descriptor it puts the copy in.
func timerfdDup(trap, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err Errno) {
	named := trap == SYS_DUP3 || trap == inotifyDup2Trap
	r1, r2, err = hostSyscall6(trap, a1, a2, a3, a4, a5, a6)
	if err != 0 || (named && a1 == a2) {
		return r1, r2, err
	}
	target := int(r1)
	if named {
		target = int(a2)
	}
	timerfds.Lock()
	replaced := timerfds.m[target]
	source := timerfds.m[int(a1)]
	if source != nil {
		source.mu.Lock()
		source.open++
		source.mu.Unlock()
		timerfds.m[target] = source
	} else {
		delete(timerfds.m, target)
	}
	timerfdPublish()
	timerfds.Unlock()
	if replaced != nil {
		replaced.release()
	}
	return r1, r2, 0
}
