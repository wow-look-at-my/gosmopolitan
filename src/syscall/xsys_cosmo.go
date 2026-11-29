// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsys_cosmo.go holds xsysSyscallNoError.

package syscall

import _ "unsafe" // for go:linkname

// The functions here stand in for assembly of golang.org/x/sys/unix that
// issues a system call instruction itself.

// xsysSyscallNoError stands in for unix.SyscallNoError.
//
//go:linkname xsysSyscallNoError
func xsysSyscallNoError(trap, a1, a2, a3 uintptr) (r1, r2 uintptr) {
	r1, r2, _ = Syscall(trap, a1, a2, a3)
	return r1, r2
}

// xsysRawSyscallNoError stands in for unix.RawSyscallNoError.
//
//go:linkname xsysRawSyscallNoError
func xsysRawSyscallNoError(trap, a1, a2, a3 uintptr) (r1, r2 uintptr) {
	return rawSyscallNoError(trap, a1, a2, a3)
}

// xsysGettimeofday stands in for unix.gettimeofday on amd64, which calls a
// fixed address that only a Linux kernel maps.
//
//go:linkname xsysGettimeofday
func xsysGettimeofday(tv *Timeval) Errno {
	err := Gettimeofday(tv)
	if err == nil {
		return 0
	}
	if errno, ok := err.(Errno); ok {
		return errno
	}
	return EINVAL
}
