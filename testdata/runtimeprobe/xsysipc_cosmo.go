// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsysipc_cosmo.go checks shared memory, and the calls that set the name and the time of the host.

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// attached is the memory a shmat returned. The address comes back as a
// number, and it is no Go pointer.
func attached(address uintptr) *[16]byte {
	return *(**[16]byte)(unsafe.Pointer(&address))
}

func xsysShared(s *softStep) {
	const private, create, remove = 0, 0o1000, 0
	id, _, errno := syscall.Syscall(xsysShmget, private, 1<<16, create|0o600)
	if !s.do("shmget", errnoError(errno)) {
		return
	}
	first, _, errno := syscall.Syscall(xsysShmat, id, 0, 0)
	if s.do("shmat", errnoError(errno)) {
		copy(attached(first)[:], "shared-memory")
		second, _, errno := syscall.Syscall(xsysShmat, id, 0, 0)
		if s.do("shmat a second time", errnoError(errno)) {
			if got := string(attached(second)[:13]); got != "shared-memory" {
				s.do("shmat a second time", fmt.Errorf("the memory holds %q", got))
			}
			_, _, errno = syscall.Syscall(xsysShmdt, second, 0, 0)
			s.do("shmdt", errnoError(errno))
		}
		_, _, errno = syscall.Syscall(xsysShmdt, first, 0, 0)
		s.do("shmdt", errnoError(errno))
	}
	_, _, errno = syscall.Syscall(xsysShmctl, id, remove, 0)
	s.do("shmctl to remove", errnoError(errno))
	if _, _, errno = syscall.Syscall(xsysShmat, id, 0, 0); errno == 0 {
		s.do("shmat after the removal", fmt.Errorf("it attached"))
	}
}

// xsysHostSetters issues the calls that only root may make. Each answer
// shows that the host has the call: a refusal for no privilege, or the
// refusal of a value that no host takes. None changes the host.
func xsysHostSetters(s *softStep) {
	servedAs := func(what string, errno syscall.Errno, allowed ...syscall.Errno) {
		for _, one := range allowed {
			if errno == one {
				return
			}
		}
		s.do(what, fmt.Errorf("%v, want one of %v", errno, allowed))
	}

	// The name the host has already.
	if name, err := os.Hostname(); s.do("os.Hostname", err) && name != "" {
		text := []byte(name)
		_, _, errno := syscall.Syscall(xsysSethostname, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), 0)
		servedAs("sethostname", errno, 0, syscall.EPERM)
	}

	// A time no clock holds: more nanoseconds than a second has.
	bad := syscall.Timespec{Sec: 1, Nsec: 2e9}
	_, _, errno := syscall.Syscall(xsysClockSettime, 0, uintptr(unsafe.Pointer(&bad)), 0)
	servedAs("clock_settime", errno, syscall.EINVAL, syscall.EPERM)
	wrong := syscall.Timeval{Sec: 1, Usec: 2e6}
	_, _, errno = syscall.Syscall(xsysSettimeofday, uintptr(unsafe.Pointer(&wrong)), 0, 0)
	servedAs("settimeofday", errno, syscall.EINVAL, syscall.EPERM)
	_, _, errno = syscall.Syscall(xsysSettimeofday, 0, 0, 0)
	// A system checks who may set the time before it reads what to set.
	servedAs("settimeofday of nothing", errno, 0, syscall.EPERM)
}
