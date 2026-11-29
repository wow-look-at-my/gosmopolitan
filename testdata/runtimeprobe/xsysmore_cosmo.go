// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsysmore_cosmo.go checks calls that a Mac has no one equal of.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func xsysMore(s *softStep) {
	xsysSleep(s)
	xsysMask(s)
	xsysRanges(s)
}

func xsysSleep(s *softStep) {
	const monotonic, absolute = 1, 1
	const nap = 20 * time.Millisecond
	request := syscall.NsecToTimespec(int64(nap))
	start := time.Now()
	_, _, errno := syscall.Syscall6(xsysClockNanosleep, monotonic, 0, uintptr(unsafe.Pointer(&request)), 0, 0, 0)
	if errno != syscall.EINTR && s.do("clock_nanosleep", errnoError(errno)) && time.Since(start) < nap*3/4 {
		s.do("clock_nanosleep", fmt.Errorf("it came back after %v of %v", time.Since(start), nap))
	}

	var now syscall.Timespec
	_, _, errno = syscall.Syscall(syscall.SYS_CLOCK_GETTIME, monotonic, uintptr(unsafe.Pointer(&now)), 0)
	if !s.do("clock_gettime", errnoError(errno)) {
		return
	}
	until := syscall.NsecToTimespec(syscall.TimespecToNsec(now) + int64(nap))
	start = time.Now()
	_, _, errno = syscall.Syscall6(xsysClockNanosleep, monotonic, absolute, uintptr(unsafe.Pointer(&until)), 0, 0, 0)
	if errno != syscall.EINTR && s.do("clock_nanosleep to a point in time", errnoError(errno)) && time.Since(start) < nap/2 {
		s.do("clock_nanosleep to a point in time", fmt.Errorf("it came back after %v of %v", time.Since(start), nap))
	}
	// A point in the past is no sleep.
	start = time.Now()
	_, _, errno = syscall.Syscall6(xsysClockNanosleep, monotonic, absolute, uintptr(unsafe.Pointer(&now)), 0, 0, 0)
	if s.do("clock_nanosleep to a point in the past", errnoError(errno)) && time.Since(start) > time.Second {
		s.do("clock_nanosleep to a point in the past", fmt.Errorf("it slept %v", time.Since(start)))
	}
}

// xsysMask blocks a signal on this thread and reads the mask back. A mask
// holds Linux signal numbers on every host.
func xsysMask(s *softStep) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const block, setmask, size = 0, 2, 8
	bit := uint64(1) << (uint(syscall.SIGUSR2) - 1)
	var before, during uint64
	_, _, errno := syscall.RawSyscall6(xsysSigprocmask, block, uintptr(unsafe.Pointer(&bit)), uintptr(unsafe.Pointer(&before)), size, 0, 0)
	if !s.do("rt_sigprocmask to block", errnoError(errno)) {
		return
	}
	_, _, errno = syscall.RawSyscall6(xsysSigprocmask, block, 0, uintptr(unsafe.Pointer(&during)), size, 0, 0)
	_, _, restored := syscall.RawSyscall6(xsysSigprocmask, setmask, uintptr(unsafe.Pointer(&before)), 0, size, 0, 0)
	s.do("rt_sigprocmask to restore", errnoError(restored))
	if s.do("rt_sigprocmask to read", errnoError(errno)) && (before&bit != 0 || during != before|bit) {
		s.do("rt_sigprocmask", fmt.Errorf("the mask was %#x and is %#x with SIGUSR2 blocked, want %#x", before, during, before|bit))
	}
}

func xsysRanges(s *softStep) {
	dir, err := os.MkdirTemp("", "rp-xsys-range")
	if !s.do("mkdtemp", err) {
		return
	}
	defer os.RemoveAll(dir)
	from, err := os.OpenFile(filepath.Join(dir, "from"), os.O_RDWR|os.O_CREATE, 0o600)
	if !s.do("create", err) {
		return
	}
	defer from.Close()
	to, err := os.OpenFile(filepath.Join(dir, "to"), os.O_RDWR|os.O_CREATE, 0o600)
	if !s.do("create", err) {
		return
	}
	defer to.Close()
	if _, err := from.WriteString("0123456789abcdef"); !s.do("write", err) {
		return
	}

	_, _, errno := syscall.Syscall(xsysSyncfs, from.Fd(), 0, 0)
	s.do("syncfs", errnoError(errno))
	if _, _, errno = syscall.Syscall(xsysSyncfs, ^uintptr(0), 0, 0); errno != syscall.EBADF {
		s.do("syncfs on no descriptor", fmt.Errorf("%v, want EBADF", errno))
	}

	fromAt, toAt := int64(4), int64(0)
	copied, _, errno := syscall.Syscall6(xsysCopyFileRange, from.Fd(), uintptr(unsafe.Pointer(&fromAt)), to.Fd(), uintptr(unsafe.Pointer(&toAt)), 8, 0)
	if s.do("copy_file_range", errnoError(errno)) {
		text, err := os.ReadFile(to.Name())
		if s.do("read the copy", err) && (copied != 8 || string(text) != "456789ab" || fromAt != 12 || toAt != 8) {
			s.do("copy_file_range", fmt.Errorf("copied %d bytes, the file holds %q, the offsets are %d and %d", copied, text, fromAt, toAt))
		}
	}

	spare, err := syscall.Open(os.DevNull, syscall.O_RDONLY, 0)
	if !s.do("open the null device", err) {
		return
	}
	const closeOnExec = 0x4
	_, _, errno = syscall.Syscall(xsysCloseRange, uintptr(spare), uintptr(spare), closeOnExec)
	flags, _, getErrno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(spare), syscall.F_GETFD, 0)
	if s.do("close_range to set close-on-exec", errnoError(errno)) && s.do("F_GETFD", errnoError(getErrno)) && flags&syscall.FD_CLOEXEC == 0 {
		s.do("close_range to set close-on-exec", fmt.Errorf("the flag is not set"))
	}
	_, _, errno = syscall.Syscall(xsysCloseRange, uintptr(spare), uintptr(spare), 0)
	var st syscall.Stat_t
	if s.do("close_range", errnoError(errno)) && syscall.Fstat(spare, &st) != syscall.EBADF {
		s.do("close_range", fmt.Errorf("the descriptor is still open"))
		syscall.Close(spare)
	}
}
