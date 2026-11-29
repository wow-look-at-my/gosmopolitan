// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsyscalls_cosmo.go checks calls a program written for Linux issues by number, each of which a Mac has an equal of.

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

const xsysExitMarker = "xsysexit"

// xsysExitChild is the RUNTIMEPROBE_CHILD=xsysexit mode. It ends itself as
// golang.org/x/sys/unix.Exit does.
func xsysExitChild() {
	syscall.Syscall(xsysExitGroup, 7, 0, 0)
	fmt.Println("exit_group returned")
	os.Exit(3)
}

func errnoError(errno syscall.Errno) error {
	if errno != 0 {
		return errno
	}
	return nil
}

func checkXsysCalls() {
	s := &softStep{name: "xsyscalls", soft: cosmoHostOS() == "windows"}
	xsysExit(s)
	xsysClocks(s)
	xsysFile(s)
	xsysHost(s)
	xsysMore(s)
	xsysShared(s)
	xsysHostSetters(s)
	xsysThreads(s)
	xsysEmulated(s)
	s.finish("exit_group, clock_getres, times, the interval timer, fadvise, preadv2, pwritev2, the descriptor xattr calls, statx, sysinfo, clock_nanosleep, syncfs, rt_sigprocmask, copy_file_range, close_range, shared memory, the calls that set the host, the limits, the saved ids, the name of a thread, faccessat2, sync_file_range, tgkill, rt_sigpending, sched_yield, the scheduling policy, getcpu, setresuid, setfsuid, mlock2, readahead, acct, umount2, rt_sigsuspend, message queues, semaphores, futex, timerfd, memfd_create, splice, vmsplice, openat2 and the time limit of a socket answer")
}

func xsysExit(s *softStep) {
	cmd, _, bad := selfCommand("xsyscalls", xsysExitMarker)
	if bad {
		s.bad = true
		return
	}
	if !s.do("start the exit_group child", cmd.Start()) {
		return
	}
	failure, completed := waitBounded("xsyscalls", cmd)
	if !completed {
		s.bad = true
		return
	}
	var exit *exec.ExitError
	if !errors.As(failure, &exit) || exit.ExitCode() != 7 {
		s.do("exit_group", fmt.Errorf("the child ended with %v, want exit status 7", failure))
	}
}

func xsysClocks(s *softStep) {
	var res syscall.Timespec
	_, _, errno := syscall.Syscall(xsysClockGetres, 1, uintptr(unsafe.Pointer(&res)), 0)
	if s.do("clock_getres", errnoError(errno)) && (res.Sec != 0 || res.Nsec <= 0 || res.Nsec >= 1e9) {
		s.do("clock_getres", fmt.Errorf("the monotonic clock steps by %ds %dns", res.Sec, res.Nsec))
	}

	var tms [4]int64
	_, _, errno = syscall.Syscall(xsysTimes, uintptr(unsafe.Pointer(&tms)), 0, 0)
	if s.do("times", errnoError(errno)) {
		for _, ticks := range tms {
			// A day of processor time is more than a probe uses.
			if ticks < 0 || ticks > 100*86400 {
				s.do("times", fmt.Errorf("the process times are %v", tms))
				break
			}
		}
	}
	_, _, errno = syscall.Syscall(xsysTimes, 0, 0, 0)
	s.do("times with no struct", errnoError(errno))

	// A timer far off, read back and then taken away before it can fire.
	type itimerval struct{ Interval, Value syscall.Timeval }
	const real = 0
	far := itimerval{Value: syscall.Timeval{Sec: 1000}}
	var before, current, far2 itimerval
	_, _, errno = syscall.Syscall(xsysSetitimer, real, uintptr(unsafe.Pointer(&far)), uintptr(unsafe.Pointer(&before)))
	if !s.do("setitimer", errnoError(errno)) {
		return
	}
	_, _, errno = syscall.Syscall(xsysGetitimer, real, uintptr(unsafe.Pointer(&current)), 0)
	var none itimerval
	_, _, off := syscall.Syscall(xsysSetitimer, real, uintptr(unsafe.Pointer(&none)), uintptr(unsafe.Pointer(&far2)))
	s.do("setitimer to stop the timer", errnoError(off))
	if s.do("getitimer", errnoError(errno)) {
		for _, read := range []itimerval{current, far2} {
			if read.Value.Sec < 990 || read.Value.Sec > 1000 || read.Value.Usec < 0 || read.Value.Usec >= 1e6 ||
				read.Interval.Sec != 0 || read.Interval.Usec != 0 {
				s.do("getitimer", fmt.Errorf("the timer reads %+v, want about 1000 seconds and no interval", read))
			}
		}
	}
}

func xsysFile(s *softStep) {
	dir, err := os.MkdirTemp("", "rp-xsys")
	if !s.do("mkdtemp", err) {
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "f")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if !s.do("create", err) {
		return
	}
	defer file.Close()
	fd := file.Fd()

	const sequential = 2
	_, _, errno := syscall.Syscall6(xsysFadvise, fd, 0, 0, sequential, 0, 0)
	s.do("fadvise", errnoError(errno))
	if _, _, errno = syscall.Syscall6(xsysFadvise, ^uintptr(0), 0, 0, sequential, 0, 0); errno != syscall.EBADF {
		s.do("fadvise on no descriptor", fmt.Errorf("%v, want EBADF", errno))
	}

	// pwritev2 at an offset, then preadv2 at that offset and at the file's own.
	text := []byte("vector-io")
	out := syscall.Iovec{Base: &text[0]}
	out.SetLen(len(text))
	wrote, _, errno := syscall.Syscall6(xsysPwritev2, fd, uintptr(unsafe.Pointer(&out)), 1, 3, 0, 0)
	if s.do("pwritev2", errnoError(errno)) && int(wrote) != len(text) {
		s.do("pwritev2", fmt.Errorf("wrote %d bytes, want %d", wrote, len(text)))
	}
	buf := make([]byte, 32)
	in := syscall.Iovec{Base: &buf[0]}
	in.SetLen(len(buf))
	got, _, errno := syscall.Syscall6(xsysPreadv2, fd, uintptr(unsafe.Pointer(&in)), 1, 3, 0, 0)
	if s.do("preadv2", errnoError(errno)) && string(buf[:got]) != string(text) {
		s.do("preadv2", fmt.Errorf("read %q at the offset, want %q", buf[:got], text))
	}
	if _, err := file.Seek(9, 0); s.do("seek", err) {
		got, _, errno = syscall.Syscall6(xsysPreadv2, fd, uintptr(unsafe.Pointer(&in)), 1, ^uintptr(0), 0, 0)
		if s.do("preadv2 at the file's offset", errnoError(errno)) && string(buf[:got]) != "-io" {
			s.do("preadv2 at the file's offset", fmt.Errorf("read %q, want %q", buf[:got], "-io"))
		}
	}

	name, _ := syscall.BytePtrFromString("user.runtimeprobe.fd")
	value := []byte("fd-value")
	_, _, errno = syscall.Syscall6(xsysFsetxattr, fd, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)), 0, 0)
	if !s.do("fsetxattr", errnoError(errno)) {
		return
	}
	got, _, errno = syscall.Syscall6(xsysFgetxattr, fd, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if s.do("fgetxattr", errnoError(errno)) && string(buf[:got]) != string(value) {
		s.do("fgetxattr", fmt.Errorf("read %q, want %q", buf[:got], value))
	}
	names := make([]byte, 256)
	got, _, errno = syscall.Syscall(xsysFlistxattr, fd, uintptr(unsafe.Pointer(&names[0])), uintptr(len(names)))
	if s.do("flistxattr", errnoError(errno)) && !bytes.Contains(names[:got], []byte("user.runtimeprobe.fd\x00")) {
		s.do("flistxattr", fmt.Errorf("the names are %q", names[:got]))
	}
	_, _, errno = syscall.Syscall(xsysFremovexattr, fd, uintptr(unsafe.Pointer(name)), 0)
	s.do("fremovexattr", errnoError(errno))
	if _, _, errno = syscall.Syscall6(xsysFgetxattr, fd, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0); errno != syscall.ENODATA {
		s.do("fgetxattr after fremovexattr", fmt.Errorf("%v, want ENODATA", errno))
	}

	_, _, errno = syscall.Syscall6(xsysFsetxattr, fd, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)), 0, 0)
	pathPtr, _ := syscall.BytePtrFromString(path)
	if s.do("fsetxattr again", errnoError(errno)) {
		_, _, errno = syscall.Syscall(xsysRemovexattr, uintptr(unsafe.Pointer(pathPtr)), uintptr(unsafe.Pointer(name)), 0)
		s.do("removexattr", errnoError(errno))
		if _, _, errno = syscall.Syscall(xsysRemovexattr, uintptr(unsafe.Pointer(pathPtr)), uintptr(unsafe.Pointer(name)), 0); errno != syscall.ENODATA {
			s.do("removexattr of no attribute", fmt.Errorf("%v, want ENODATA", errno))
		}
	}
}
