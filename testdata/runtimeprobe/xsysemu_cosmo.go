// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsysemu_cosmo.go checks the calls a macOS host has no call of the same shape for: scheduling, ids, message queues,
// semaphores and futex. This also covers timerfd and memfd_create.

package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

func xsysEmulated(s *softStep) {
	xsysSched(s)
	xsysSetIds(s)
	xsysMemoryAndFiles(s)
	xsysSuspend(s)
	xsysMessages(s)
	xsysSemaphores(s)
	xsysFutexWaits(s)
	xsysTimerfd(s)
	xsysMemfd(s)
	xsysPipesAndPaths(s)
	xsysSocketTimeLimit(s)
}

// errnoIn reports an error for an errno that is not one of the good ones.
func errnoIn(errno syscall.Errno, good ...syscall.Errno) error {
	for _, one := range good {
		if errno == one {
			return nil
		}
	}
	return fmt.Errorf("%v (%d)", errno, int(errno))
}

func xsysSched(s *softStep) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const other, fifo, batch = 0, 1, 3
	policy, _, errno := syscall.RawSyscall(xsysSchedGetscheduler, 0, 0, 0)
	if s.do("sched_getscheduler", errnoError(errno)) && policy != other {
		s.do("sched_getscheduler", fmt.Errorf("the policy is %d, want the default", policy))
	}
	priority := int32(-1)
	_, _, errno = syscall.RawSyscall(xsysSchedGetparam, 0, uintptr(unsafe.Pointer(&priority)), 0)
	if s.do("sched_getparam", errnoError(errno)) && priority != 0 {
		s.do("sched_getparam", fmt.Errorf("the priority of the default policy is %d, want 0", priority))
	}
	most, _, errno := syscall.RawSyscall(xsysSchedPriorityMax, fifo, 0, 0)
	s.do("sched_get_priority_max", errnoError(errno))
	least, _, errno := syscall.RawSyscall(xsysSchedPriorityMin, fifo, 0, 0)
	if s.do("sched_get_priority_min", errnoError(errno)) && (int(least) < 1 || int(most) <= int(least)) {
		s.do("sched_get_priority_min", fmt.Errorf("the priorities of SCHED_FIFO go from %d to %d", int(least), int(most)))
	}
	if top, _, errno := syscall.RawSyscall(xsysSchedPriorityMax, other, 0, 0); errno != 0 || top != 0 {
		s.do("sched_get_priority_max of the default policy", fmt.Errorf("%d, %v, want 0", int(top), errno))
	}
	if _, _, errno = syscall.RawSyscall(xsysSchedPriorityMax, 0x7fff, 0, 0); errno != syscall.EINVAL {
		s.do("sched_get_priority_max of a policy no system has", fmt.Errorf("%v, want EINVAL", errno))
	}
	zero := int32(0)
	_, _, errno = syscall.RawSyscall(xsysSchedSetparam, 0, uintptr(unsafe.Pointer(&zero)), 0)
	s.do("sched_setparam to the priority it has", errnoError(errno))
	// Linux lets only a privileged thread take a realtime policy.
	want := int32(most)
	_, _, errno = syscall.RawSyscall(xsysSchedSetscheduler, 0, fifo, uintptr(unsafe.Pointer(&want)))
	if errno == syscall.EPERM {
		return
	}
	if !s.do("sched_setscheduler to SCHED_FIFO", errnoError(errno)) {
		return
	}
	policy, _, errno = syscall.RawSyscall(xsysSchedGetscheduler, 0, 0, 0)
	_, _, failure := syscall.RawSyscall(xsysSchedGetparam, 0, uintptr(unsafe.Pointer(&priority)), 0)
	if errno != 0 || failure != 0 || policy != fifo || priority != want {
		s.do("sched_setscheduler to SCHED_FIFO", fmt.Errorf("the thread then has policy %d and priority %d (%v, %v), want %d and %d", policy, priority, errno, failure, fifo, want))
	}
	_, _, errno = syscall.RawSyscall(xsysSchedSetscheduler, 0, other, uintptr(unsafe.Pointer(&zero)))
	if s.do("sched_setscheduler back to the default", errnoError(errno)) {
		if policy, _, errno = syscall.RawSyscall(xsysSchedGetscheduler, 0, 0, 0); errno != 0 || policy != other {
			s.do("sched_setscheduler back to the default", fmt.Errorf("the policy is then %d, %v", policy, errno))
		}
	}
}

func xsysSetIds(s *softStep) {
	const same = ^uintptr(0)
	var cpu, node uint32 = ^uint32(0), ^uint32(0)
	_, _, errno := syscall.RawSyscall(xsysGetcpu, uintptr(unsafe.Pointer(&cpu)), uintptr(unsafe.Pointer(&node)), 0)
	if s.do("getcpu", errnoError(errno)) && (cpu > 4096 || node > 4096) {
		s.do("getcpu", fmt.Errorf("the thread runs on cpu %d of node %d", cpu, node))
	}
	_, _, errno = syscall.RawSyscall(xsysSetresuid, same, same, same)
	s.do("setresuid that changes nothing", errnoError(errno))
	_, _, errno = syscall.RawSyscall(xsysSetresuid, same, uintptr(os.Geteuid()), same)
	s.do("setresuid to the effective id it has", errnoError(errno))
	_, _, errno = syscall.RawSyscall(xsysSetresgid, same, uintptr(os.Getegid()), same)
	s.do("setresgid to the effective id it has", errnoError(errno))
	if id, _, _ := syscall.RawSyscall(xsysSetfsuid, same, 0, 0); int(int32(id)) != os.Geteuid() {
		s.do("setfsuid", fmt.Errorf("the id that reads files is %d, want the effective id %d", int32(id), os.Geteuid()))
	}
	if id, _, _ := syscall.RawSyscall(xsysSetfsgid, same, 0, 0); int(int32(id)) != os.Getegid() {
		s.do("setfsgid", fmt.Errorf("the id that reads files is %d, want the effective id %d", int32(id), os.Getegid()))
	}
}

func xsysMemoryAndFiles(s *softStep) {
	page := os.Getpagesize()
	memory, err := syscall.Mmap(-1, 0, page, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if s.do("mmap", err) {
		// A host can limit the memory a process locks.
		_, _, errno := syscall.RawSyscall(xsysMlock2, uintptr(unsafe.Pointer(&memory[0])), uintptr(page), 0)
		if s.do("mlock2", errnoIn(errno, 0, syscall.ENOMEM, syscall.EPERM, syscall.EAGAIN)) && errno == 0 {
			s.do("munlock", syscall.Munlock(memory))
		}
		if _, _, errno = syscall.RawSyscall(xsysMlock2, uintptr(unsafe.Pointer(&memory[0])), uintptr(page), 0x40); errno != syscall.EINVAL {
			s.do("mlock2 with a flag no system has", fmt.Errorf("%v, want EINVAL", errno))
		}
		syscall.Munmap(memory)
	}

	path := filepath.Join(os.TempDir(), fmt.Sprintf("runtimeprobe-readahead-%d", os.Getpid()))
	if s.do("write a file", os.WriteFile(path, make([]byte, 1<<16), 0o600)) {
		defer os.Remove(path)
		file, err := os.Open(path)
		if s.do("open the file", err) {
			_, _, errno := syscall.RawSyscall(xsysReadahead, file.Fd(), 0, 1<<16)
			s.do("readahead", errnoError(errno))
			file.Close()
		}
	}
	if _, _, errno := syscall.RawSyscall(xsysReadahead, ^uintptr(0)>>1, 0, 4096); errno != syscall.EBADF {
		s.do("readahead of no descriptor", fmt.Errorf("%v, want EBADF", errno))
	}

	missing, _ := syscall.BytePtrFromString(filepath.Join(os.TempDir(), "runtimeprobe-no-such-directory", "file"))
	// Only the superuser sets the accounting file or unmounts, and a Linux kernel can be built with no accounting.
	_, _, errno := syscall.RawSyscall(xsysAcct, uintptr(unsafe.Pointer(missing)), 0, 0)
	good := []syscall.Errno{syscall.EPERM, syscall.ENOENT, syscall.ENOTDIR}
	if cosmoHostOS() == "linux" {
		good = append(good, syscall.ENOSYS)
	}
	s.do("acct of a file that is not there", errnoIn(errno, good...))
	_, _, errno = syscall.RawSyscall(xsysUmount2, uintptr(unsafe.Pointer(missing)), 0, 0)
	s.do("umount2 of a directory that is not there", errnoIn(errno, syscall.EPERM, syscall.ENOENT, syscall.ENOTDIR, syscall.EINVAL))
}

// xsysSuspend waits in rt_sigsuspend for a signal another goroutine sends to this thread.
func xsysSuspend(s *softStep) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	arrived := make(chan os.Signal, 8)
	signal.Notify(arrived, syscall.SIGUSR2)
	defer signal.Stop(arrived)

	process := uintptr(syscall.Getpid())
	thread, _, _ := syscall.RawSyscall(syscall.SYS_GETTID, 0, 0, 0)
	var done atomic.Bool
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		// A signal that arrives before the wait starts wakes nothing, so this sends until the wait is over.
		for !done.Load() {
			time.Sleep(20 * time.Millisecond)
			syscall.RawSyscall(xsysTgkill, process, thread, uintptr(syscall.SIGUSR2))
		}
	}()
	var nothingBlocked uint64
	_, _, errno := syscall.Syscall(xsysSigsuspend, uintptr(unsafe.Pointer(&nothingBlocked)), 8, 0)
	done.Store(true)
	<-stopped
	if errno != syscall.EINTR {
		s.do("rt_sigsuspend", fmt.Errorf("%v, want EINTR", errno))
	}
	if _, _, errno = syscall.RawSyscall(xsysSigsuspend, uintptr(unsafe.Pointer(&nothingBlocked)), 4, 0); errno != syscall.EINVAL {
		s.do("rt_sigsuspend with a set of the wrong size", fmt.Errorf("%v, want EINVAL", errno))
	}
}

// xsysMessage is a message of a queue: its type, then its text.
type xsysMessage struct {
	Kind int64
	Text [16]byte
}

func xsysMessages(s *softStep) {
	const private, create, remove, noWait = 0, 0o1000, 0, 0o4000
	queue, _, errno := syscall.RawSyscall(xsysMsgget, private, create|0o600, 0)
	if !s.do("msgget", errnoError(errno)) {
		return
	}
	defer func() {
		_, _, errno := syscall.RawSyscall(xsysMsgctl, queue, remove, 0)
		s.do("msgctl to remove the queue", errnoError(errno))
	}()
	sent := xsysMessage{Kind: 7}
	copy(sent.Text[:], "a message")
	_, _, errno = syscall.Syscall6(xsysMsgsnd, queue, uintptr(unsafe.Pointer(&sent)), unsafe.Sizeof(sent.Text), noWait, 0, 0)
	if !s.do("msgsnd", errnoError(errno)) {
		return
	}
	var got xsysMessage
	size, _, errno := syscall.Syscall6(xsysMsgrcv, queue, uintptr(unsafe.Pointer(&got)), unsafe.Sizeof(got.Text), 7, noWait, 0)
	if s.do("msgrcv", errnoError(errno)) && (size != unsafe.Sizeof(got.Text) || got != sent) {
		s.do("msgrcv", fmt.Errorf("it read %d bytes of type %d, %q", size, got.Kind, got.Text[:]))
	}
	if _, _, errno = syscall.Syscall6(xsysMsgrcv, queue, uintptr(unsafe.Pointer(&got)), unsafe.Sizeof(got.Text), 0, noWait, 0); errno != syscall.ENOMSG {
		s.do("msgrcv of a queue with no message", fmt.Errorf("%v, want ENOMSG", errno))
	}
}

// xsysSemaphoreStep is one step of a semop: the semaphore, the change and the flags.
type xsysSemaphoreStep struct {
	Number uint16
	Change int16
	Flags  int16
}

func xsysSemaphores(s *softStep) {
	const private, create, remove, noWait = 0, 0o1000, 0, 0o4000
	const getValue, getAll, setValue = 12, 13, 16
	set, _, errno := syscall.RawSyscall(xsysSemget, private, 1, create|0o600)
	if !s.do("semget", errnoError(errno)) {
		return
	}
	defer func() {
		_, _, errno := syscall.RawSyscall6(xsysSemctl, set, 0, remove, 0, 0, 0)
		s.do("semctl to remove the set", errnoError(errno))
	}()
	value := func(what string, want uintptr) {
		got, _, errno := syscall.RawSyscall6(xsysSemctl, set, 0, getValue, 0, 0, 0)
		if s.do(what, errnoError(errno)) && got != want {
			s.do(what, fmt.Errorf("the semaphore is then %d, want %d", got, want))
		}
	}
	_, _, errno = syscall.RawSyscall6(xsysSemctl, set, 0, setValue, 3, 0, 0)
	if !s.do("semctl to set the value", errnoError(errno)) {
		return
	}
	value("semctl to set the value", 3)
	take := xsysSemaphoreStep{Change: -1}
	_, _, errno = syscall.Syscall(xsysSemop, set, uintptr(unsafe.Pointer(&take)), 1)
	if s.do("semop", errnoError(errno)) {
		value("semop", 2)
	}
	tooMuch := xsysSemaphoreStep{Change: -5, Flags: noWait}
	if _, _, errno = syscall.Syscall(xsysSemop, set, uintptr(unsafe.Pointer(&tooMuch)), 1); errno != syscall.EAGAIN {
		s.do("semop that cannot go on", fmt.Errorf("%v, want EAGAIN", errno))
	}
	give := xsysSemaphoreStep{Change: 1}
	_, _, errno = syscall.Syscall6(xsysSemtimedop, set, uintptr(unsafe.Pointer(&give)), 1, 0, 0, 0)
	if s.do("semtimedop with no time limit", errnoError(errno)) {
		value("semtimedop with no time limit", 3)
	}
	var all [1]uint16
	_, _, errno = syscall.RawSyscall6(xsysSemctl, set, 0, getAll, uintptr(unsafe.Pointer(&all[0])), 0, 0)
	if s.do("semctl to read every value", errnoError(errno)) && all[0] != 3 {
		s.do("semctl to read every value", fmt.Errorf("the values are %v, want 3", all))
	}
}

// xsysFutexWait waits on a word that holds zero, until a wake or the limit.
// On every host a signal ends a wait that has a limit with EINTR. This counts
// the signal and waits for the time left.
func xsysFutexWait(word *uint32, limit time.Duration, interrupted *atomic.Int32) syscall.Errno {
	const wait, private = 0, 128
	deadline := time.Now().Add(limit)
	for {
		left := syscall.NsecToTimespec(int64(max(time.Until(deadline), 0)))
		_, _, errno := syscall.Syscall6(xsysFutex, uintptr(unsafe.Pointer(word)), wait|private, 0, uintptr(unsafe.Pointer(&left)), 0, 0)
		if errno != syscall.EINTR {
			return errno
		}
		interrupted.Add(1)
	}
}

func xsysFutexWaits(s *softStep) {
	const wait, wake, private = 0, 1, 128
	word := new(uint32)
	if _, _, errno := syscall.Syscall6(xsysFutex, uintptr(unsafe.Pointer(word)), wait|private, 1, 0, 0, 0); errno != syscall.EAGAIN {
		s.do("futex wait on a word with another value", fmt.Errorf("%v, want EAGAIN", errno))
	}
	const limit = 30 * time.Millisecond
	var interrupted atomic.Int32
	start := time.Now()
	errno := xsysFutexWait(word, limit, &interrupted)
	if waited := time.Since(start); errno != syscall.ETIMEDOUT || waited < limit-time.Millisecond {
		s.do("futex wait with a time limit", fmt.Errorf("%v after %v, want ETIMEDOUT after %v", errno, waited, limit))
	}
	if woke, _, errno := syscall.Syscall6(xsysFutex, uintptr(unsafe.Pointer(word)), wake|private, 1, 0, 0, 0); errno != 0 || woke != 0 {
		s.do("futex wake with no waiter", fmt.Errorf("%d, %v, want 0", woke, errno))
	}

	interrupted.Store(0)
	result := make(chan syscall.Errno, 1)
	waiter := make(chan uintptr, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		thread, _, _ := syscall.RawSyscall(syscall.SYS_GETTID, 0, 0, 0)
		waiter <- thread
		result <- xsysFutexWait(word, 10*time.Second, &interrupted)
	}()
	deadline := time.Now().Add(10 * time.Second)
	// The runtime sends SIGURG to a thread at any time, so the wait must also end correctly after one.
	process, thread := uintptr(syscall.Getpid()), <-waiter
	for interrupted.Load() == 0 && time.Now().Before(deadline) {
		if _, _, errno = syscall.RawSyscall(xsysTgkill, process, thread, uintptr(syscall.SIGURG)); errno != 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if interrupted.Load() == 0 {
		s.do("futex wait that a signal interrupts", fmt.Errorf("no signal ended the wait, tgkill: %v", errno))
	}
	// The wake counts a thread only after that thread waits, so this wakes until it counts one.
	woke := uintptr(0)
	for woke == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		woke, _, errno = syscall.Syscall6(xsysFutex, uintptr(unsafe.Pointer(word)), wake|private, 1, 0, 0, 0)
		if errno != 0 {
			break
		}
	}
	if errno != 0 || woke != 1 {
		s.do("futex wake", fmt.Errorf("it woke %d, %v, want 1", woke, errno))
	}
	select {
	case errno = <-result:
		s.do("futex wait that a wake ends", errnoError(errno))
	case <-time.After(15 * time.Second):
		s.do("futex wait that a wake ends", fmt.Errorf("the wait did not return"))
	}
}

// xsysTimerSetting is Linux's struct itimerspec.
type xsysTimerSetting struct {
	Interval syscall.Timespec
	Value    syscall.Timespec
}

// xsysReadable reports whether a ppoll finds fd readable within limit.
func xsysReadable(fd uintptr, limit time.Duration) (bool, error) {
	const pollIn = 0x1
	entry := struct {
		fd      int32
		events  int16
		revents int16
	}{fd: int32(fd), events: pollIn}
	wait := syscall.NsecToTimespec(int64(limit))
	for {
		n, _, errno := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&entry)), 1, uintptr(unsafe.Pointer(&wait)), 0, 0, 0)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			return false, errno
		}
		return n == 1 && entry.revents&pollIn != 0, nil
	}
}

func xsysTimerfd(s *softStep) {
	const monotonic, nonblock, cloexec = 1, 0x800, 0x80000
	fd, _, errno := syscall.RawSyscall(syscall.SYS_TIMERFD_CREATE, monotonic, nonblock|cloexec, 0)
	if !s.do("timerfd_create", errnoError(errno)) {
		return
	}
	defer syscall.Close(int(fd))
	count := func() (uint64, error) {
		var fired uint64
		n, err := syscall.Read(int(fd), (*[8]byte)(unsafe.Pointer(&fired))[:])
		if err == nil && n != 8 {
			err = fmt.Errorf("a read of %d bytes", n)
		}
		return fired, err
	}
	if _, err := count(); err != syscall.EAGAIN {
		s.do("read of a timerfd that is not set", fmt.Errorf("%v, want EAGAIN", err))
	}
	const first = 30 * time.Millisecond
	setting := xsysTimerSetting{Value: syscall.NsecToTimespec(int64(first))}
	_, _, errno = syscall.RawSyscall6(syscall.SYS_TIMERFD_SETTIME, fd, 0, uintptr(unsafe.Pointer(&setting)), 0, 0, 0)
	if !s.do("timerfd_settime", errnoError(errno)) {
		return
	}
	var left xsysTimerSetting
	_, _, errno = syscall.RawSyscall(syscall.SYS_TIMERFD_GETTIME, fd, uintptr(unsafe.Pointer(&left)), 0)
	if rest := time.Duration(syscall.TimespecToNsec(left.Value)); s.do("timerfd_gettime", errnoError(errno)) && (rest <= 0 || rest > first) {
		s.do("timerfd_gettime", fmt.Errorf("the timer has %v left, want more than zero and no more than %v", rest, first))
	}
	readable, err := xsysReadable(fd, 5*time.Second)
	if s.do("ppoll of a timerfd", err) && !readable {
		s.do("ppoll of a timerfd", fmt.Errorf("the timer never became readable"))
	}
	if fired, err := count(); err != nil || fired != 1 {
		s.do("read of a timerfd that fired", fmt.Errorf("%d, %v, want 1", fired, err))
	}
	copied, err := syscall.Dup(int(fd))
	if !s.do("dup of a timerfd", err) {
		return
	}
	defer syscall.Close(copied)
	const interval = 5 * time.Millisecond
	setting = xsysTimerSetting{Interval: syscall.NsecToTimespec(int64(interval)), Value: syscall.NsecToTimespec(int64(interval))}
	_, _, errno = syscall.RawSyscall6(syscall.SYS_TIMERFD_SETTIME, fd, 0, uintptr(unsafe.Pointer(&setting)), 0, 0, 0)
	if !s.do("timerfd_settime with an interval", errnoError(errno)) {
		return
	}
	time.Sleep(6 * interval)
	var fired uint64
	n, err := syscall.Read(copied, (*[8]byte)(unsafe.Pointer(&fired))[:])
	if err != nil || n != 8 || fired < 5 {
		s.do("read of the copy of a timerfd", fmt.Errorf("%d bytes, %v, and the timer fired %d times, want 5 or more", n, err, fired))
	}
}

func xsysMemfd(s *softStep) {
	name, _ := syscall.BytePtrFromString("runtimeprobe")
	const cloexec = 1
	fd, _, errno := syscall.Syscall(xsysMemfdCreate, uintptr(unsafe.Pointer(name)), cloexec, 0)
	if !s.do("memfd_create", errnoError(errno)) {
		return
	}
	file := int(fd)
	defer syscall.Close(file)
	text := []byte("what a memfd holds")
	if n, err := syscall.Write(file, text); err != nil || n != len(text) {
		s.do("write to a memfd", fmt.Errorf("%d bytes, %v", n, err))
		return
	}
	got := make([]byte, len(text))
	if n, err := syscall.Pread(file, got, 0); err != nil || string(got[:n]) != string(text) {
		s.do("pread of a memfd", fmt.Errorf("%q, %v, want %q", got[:n], err, text))
	}
	const size = 1 << 16
	var st syscall.Stat_t
	if s.do("ftruncate of a memfd", syscall.Ftruncate(file, size)) && s.do("fstat of a memfd", syscall.Fstat(file, &st)) && st.Size != size {
		s.do("fstat of a memfd", fmt.Errorf("the file has %d bytes, want %d", st.Size, size))
	}
	if _, _, errno = syscall.Syscall(xsysMemfdCreate, uintptr(unsafe.Pointer(name)), 0x4000, 0); errno != syscall.EINVAL {
		s.do("memfd_create with a flag no system has", fmt.Errorf("%v, want EINVAL", errno))
	}
}

// xsysOpenHow is Linux's struct open_how.
type xsysOpenHow struct {
	Flags   uint64
	Mode    uint64
	Resolve uint64
}

// xsysPipesAndPaths checks splice, vmsplice and openat2.
func xsysPipesAndPaths(s *softStep) {
	const openat2, nonblock = 437, 0x2
	var pipe [2]int
	if !s.do("pipe2", syscall.Pipe2(pipe[:], syscall.O_CLOEXEC)) {
		return
	}
	defer syscall.Close(pipe[0])
	defer syscall.Close(pipe[1])
	path := filepath.Join(os.TempDir(), fmt.Sprintf("runtimeprobe-splice-%d", os.Getpid()))
	name, _ := syscall.BytePtrFromString(path)
	how := xsysOpenHow{Flags: syscall.O_RDWR | syscall.O_CREAT | syscall.O_TRUNC, Mode: 0o600}
	fd, _, errno := syscall.Syscall6(openat2, ^uintptr(99), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&how)), unsafe.Sizeof(how), 0, 0)
	if errno == syscall.ENOSYS && cosmoHostOS() == "linux" {
		// The kernel of this host is older than the call.
		fd, _, errno = syscall.Syscall6(syscall.SYS_OPENAT, ^uintptr(99), uintptr(unsafe.Pointer(name)), uintptr(how.Flags), uintptr(how.Mode), 0, 0)
	}
	if !s.do("openat2", errnoError(errno)) {
		return
	}
	file := int(fd)
	defer syscall.Close(file)
	defer os.Remove(path)

	parts := [][]byte{[]byte("one "), []byte("two")}
	vectors := make([]syscall.Iovec, len(parts))
	for i, part := range parts {
		vectors[i].Base = &part[0]
		vectors[i].SetLen(len(part))
	}
	wrote, _, errno := syscall.Syscall6(syscall.SYS_VMSPLICE, uintptr(pipe[1]), uintptr(unsafe.Pointer(&vectors[0])), uintptr(len(vectors)), 0, 0, 0)
	if !s.do("vmsplice", errnoError(errno)) || wrote != 7 {
		s.do("vmsplice", fmt.Errorf("it wrote %d bytes, want 7", wrote))
		return
	}
	at := int64(2)
	moved, _, errno := syscall.Syscall6(syscall.SYS_SPLICE, uintptr(pipe[0]), 0, fd, uintptr(unsafe.Pointer(&at)), 64, 0)
	if s.do("splice of a pipe to a file", errnoError(errno)) && (moved != 7 || at != 9) {
		s.do("splice of a pipe to a file", fmt.Errorf("it moved %d bytes and the offset is %d, want 7 and 9", moved, at))
	}
	at = 2
	moved, _, errno = syscall.Syscall6(syscall.SYS_SPLICE, fd, uintptr(unsafe.Pointer(&at)), uintptr(pipe[1]), 0, 3, 0)
	if s.do("splice of a file to a pipe", errnoError(errno)) && moved == 3 {
		got := make([]byte, 8)
		if n, err := syscall.Read(pipe[0], got); err != nil || string(got[:n]) != "one" {
			s.do("splice of a file to a pipe", fmt.Errorf("the pipe then holds %q, %v, want one", got[:n], err))
		}
	}
	if _, _, errno = syscall.Syscall6(syscall.SYS_SPLICE, uintptr(pipe[0]), 0, fd, 0, 8, nonblock); errno != syscall.EAGAIN {
		s.do("splice of an empty pipe that must not wait", fmt.Errorf("%v, want EAGAIN", errno))
	}
}

// xsysSocketTimeLimit checks the time limit of a read of a socket.
func xsysSocketTimeLimit(s *softStep) {
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if !s.do("socketpair", err) {
		return
	}
	defer syscall.Close(pair[0])
	defer syscall.Close(pair[1])
	const limit = 40 * time.Millisecond
	want := syscall.NsecToTimeval(int64(limit))
	if !s.do("setsockopt of SO_RCVTIMEO", syscall.SetsockoptTimeval(pair[0], syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &want)) {
		return
	}
	var got syscall.Timeval
	size := uint32(unsafe.Sizeof(got))
	_, _, errno := syscall.Syscall6(syscall.SYS_GETSOCKOPT, uintptr(pair[0]), syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, uintptr(unsafe.Pointer(&got)), uintptr(unsafe.Pointer(&size)), 0)
	// A host keeps the limit in ticks of its own clock.
	if off := time.Duration(syscall.TimevalToNsec(got)) - limit; s.do("getsockopt of SO_RCVTIMEO", errnoError(errno)) && (off < -10*time.Millisecond || off > 10*time.Millisecond) {
		s.do("getsockopt of SO_RCVTIMEO", fmt.Errorf("the limit is %+v, want %+v", got, want))
	}
	start := time.Now()
	var one [1]byte
	_, err = syscall.Read(pair[0], one[:])
	if waited := time.Since(start); err != syscall.EAGAIN || waited < limit-5*time.Millisecond {
		s.do("read of a socket with a time limit", fmt.Errorf("%v after %v, want EAGAIN after %v", err, waited, limit))
	}
}
