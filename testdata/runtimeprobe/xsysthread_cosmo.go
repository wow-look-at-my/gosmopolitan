// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsysthread_cosmo.go checks the calls about a thread and its process: limits, ids, names, signals and CPUs.

package main

import (
	"bytes"
	"fmt"
	"math/bits"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func xsysThreads(s *softStep) {
	xsysLimits(s)
	xsysIds(s)
	xsysThreadName(s)
	xsysAccess(s)
	xsysThreadSignal(s)
	xsysCPUs(s)
}

func xsysLimits(s *softStep) {
	const openFiles = 7
	var raw, viaGo syscall.Rlimit
	_, _, errno := syscall.RawSyscall(xsysGetrlimit, openFiles, uintptr(unsafe.Pointer(&raw)), 0)
	if !s.do("getrlimit", errnoError(errno)) {
		return
	}
	if s.do("syscall.Getrlimit", syscall.Getrlimit(openFiles, &viaGo)) && raw != viaGo {
		s.do("getrlimit", fmt.Errorf("the limit is %+v, and syscall.Getrlimit reads %+v", raw, viaGo))
	}
	_, _, errno = syscall.RawSyscall(xsysSetrlimit, openFiles, uintptr(unsafe.Pointer(&raw)), 0)
	s.do("setrlimit to the limit it has", errnoError(errno))
}

// xsysIds reads the real, the effective and the saved id. A program that
// changed none has its effective id as its saved one.
func xsysIds(s *softStep) {
	check := func(what string, call uintptr, wantReal, wantEffective int) {
		var ids [3]uint32
		_, _, errno := syscall.RawSyscall(call, uintptr(unsafe.Pointer(&ids[0])), uintptr(unsafe.Pointer(&ids[1])), uintptr(unsafe.Pointer(&ids[2])))
		if s.do(what, errnoError(errno)) && (int(ids[0]) != wantReal || int(ids[1]) != wantEffective || ids[2] != ids[1]) {
			s.do(what, fmt.Errorf("the ids are %v, want %d, %d and the second again", ids, wantReal, wantEffective))
		}
	}
	check("getresuid", xsysGetresuid, os.Getuid(), os.Geteuid())
	check("getresgid", xsysGetresgid, os.Getgid(), os.Getegid())
}

func xsysThreadName(s *softStep) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const setName, getName, unknown = 15, 16, 0x7fff
	var before, got [16]byte
	_, _, errno := syscall.RawSyscall(xsysPrctl, getName, uintptr(unsafe.Pointer(&before[0])), 0)
	if !s.do("prctl to read the name of the thread", errnoError(errno)) {
		return
	}
	long := append([]byte("probe-thread-name-too-long"), 0)
	_, _, errno = syscall.RawSyscall(xsysPrctl, setName, uintptr(unsafe.Pointer(&long[0])), 0)
	if s.do("prctl to name the thread", errnoError(errno)) {
		_, _, errno = syscall.RawSyscall(xsysPrctl, getName, uintptr(unsafe.Pointer(&got[0])), 0)
		name, _, _ := bytes.Cut(got[:], []byte{0})
		// Linux keeps the first bytes of a name that is too long.
		if s.do("prctl to read the name back", errnoError(errno)) && string(name) != "probe-thread-na" {
			s.do("prctl to name the thread", fmt.Errorf("the name is %q", name))
		}
		_, _, errno = syscall.RawSyscall(xsysPrctl, setName, uintptr(unsafe.Pointer(&before[0])), 0)
		s.do("prctl to put the name back", errnoError(errno))
	}
	if _, _, errno = syscall.RawSyscall(xsysPrctl, unknown, 0, 0); errno != syscall.EINVAL {
		s.do("prctl with an option no system has", fmt.Errorf("%v, want EINVAL", errno))
	}
}

func xsysAccess(s *softStep) {
	dir, err := os.MkdirTemp("", "rp-xsys-access")
	if !s.do("mkdtemp", err) {
		return
	}
	defer os.RemoveAll(dir)
	there, dangling := filepath.Join(dir, "there"), filepath.Join(dir, "dangling")
	file, err := os.OpenFile(there, os.O_RDWR|os.O_CREATE, 0o600)
	if !s.do("create", err) {
		return
	}
	defer file.Close()
	if !s.do("symlink", os.Symlink(filepath.Join(dir, "missing"), dangling)) {
		return
	}

	const effective, noFollow, noSuchFlag = 0x200, 0x100, 0x8000
	const exists, readable = 0, 4
	workingDirectory := ^uintptr(99)
	access := func(what, path string, mode, flags uintptr, want syscall.Errno) {
		pointer, err := syscall.BytePtrFromString(path)
		if !s.do(what, err) {
			return
		}
		if _, _, errno := syscall.Syscall6(xsysFaccessat2, workingDirectory, uintptr(unsafe.Pointer(pointer)), mode, flags, 0, 0); errno != want {
			s.do(what, fmt.Errorf("%v, want %v", errnoError(errno), errnoError(want)))
		}
	}
	access("faccessat2 with the effective ids", there, readable, effective, 0)
	access("faccessat2 of no file", filepath.Join(dir, "missing"), exists, effective, syscall.ENOENT)
	access("faccessat2 of a link itself", dangling, exists, noFollow, 0)
	access("faccessat2 through a link to no file", dangling, exists, effective, syscall.ENOENT)
	access("faccessat2 with a flag no system has", there, exists, noSuchFlag, syscall.EINVAL)

	const writeAndWait, noSuchRangeFlag = 7, 8
	if _, err := file.WriteString("0123456789abcdef"); !s.do("write", err) {
		return
	}
	_, _, errno := syscall.Syscall6(xsysSyncFileRange, file.Fd(), 0, 0, writeAndWait, 0, 0)
	s.do("sync_file_range", errnoError(errno))
	if _, _, errno = syscall.Syscall6(xsysSyncFileRange, file.Fd(), 0, 0, noSuchRangeFlag, 0, 0); errno != syscall.EINVAL {
		s.do("sync_file_range with a flag no system has", fmt.Errorf("%v, want EINVAL", errno))
	}
}

// xsysThreadSignal sends a signal to this thread while the thread blocks
// it. The signal is then pending, and it arrives when the mask goes back.
func xsysThreadSignal(s *softStep) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	arrived := make(chan os.Signal, 1)
	signal.Notify(arrived, syscall.SIGUSR1)
	defer signal.Stop(arrived)

	const block, setmask, size, noSuchSignal = 0, 2, 8, 65
	bit := uint64(1) << (uint(syscall.SIGUSR1) - 1)
	var before, pending uint64
	_, _, errno := syscall.RawSyscall6(xsysSigprocmask, block, uintptr(unsafe.Pointer(&bit)), uintptr(unsafe.Pointer(&before)), size, 0, 0)
	if !s.do("rt_sigprocmask to block", errnoError(errno)) {
		return
	}
	process := uintptr(syscall.Getpid())
	thread, _, _ := syscall.RawSyscall(syscall.SYS_GETTID, 0, 0, 0)
	_, _, errno = syscall.RawSyscall(xsysTgkill, process, thread, uintptr(syscall.SIGUSR1))
	sent := s.do("tgkill", errnoError(errno))
	_, _, errno = syscall.RawSyscall(xsysSigpending, uintptr(unsafe.Pointer(&pending)), size, 0)
	if s.do("rt_sigpending", errnoError(errno)) && sent && pending&bit == 0 {
		s.do("rt_sigpending", fmt.Errorf("the set is %#x, and it does not hold the signal that tgkill sent", pending))
	}
	_, _, errno = syscall.RawSyscall(xsysTkill, thread, 0, 0)
	s.do("tkill of no signal", errnoError(errno))
	if _, _, errno = syscall.RawSyscall(xsysTgkill, process, thread, noSuchSignal); errno != syscall.EINVAL {
		s.do("tgkill of a signal no system has", fmt.Errorf("%v, want EINVAL", errno))
	}
	_, _, errno = syscall.RawSyscall6(xsysSigprocmask, setmask, uintptr(unsafe.Pointer(&before)), 0, size, 0, 0)
	if s.do("rt_sigprocmask to restore", errnoError(errno)) && sent {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			s.do("tgkill", fmt.Errorf("the signal did not arrive after the thread took its block away"))
		}
	}
	_, _, errno = syscall.RawSyscall(xsysSchedYield, 0, 0, 0)
	s.do("sched_yield", errnoError(errno))
}

// xsysCPUs reads the CPUs this process can run on. The runtime counts the
// same ones.
func xsysCPUs(s *softStep) {
	var mask [128]byte
	size, _, errno := syscall.RawSyscall(xsysGetaffinity, 0, uintptr(len(mask)), uintptr(unsafe.Pointer(&mask[0])))
	if !s.do("sched_getaffinity", errnoError(errno)) {
		return
	}
	if size == 0 || size > uintptr(len(mask)) || size%8 != 0 {
		s.do("sched_getaffinity", fmt.Errorf("it wrote a mask of %d bytes", size))
		return
	}
	count := 0
	for _, part := range mask[:size] {
		count += bits.OnesCount8(part)
	}
	if count != runtime.NumCPU() {
		s.do("sched_getaffinity", fmt.Errorf("the mask names %d CPUs, and the runtime counts %d", count, runtime.NumCPU()))
	}
	var short [4]byte
	if _, _, errno = syscall.RawSyscall(xsysGetaffinity, 0, uintptr(len(short)), uintptr(unsafe.Pointer(&short[0]))); errno != syscall.EINVAL {
		s.do("sched_getaffinity into no whole word", fmt.Errorf("%v, want EINVAL", errno))
	}
}
