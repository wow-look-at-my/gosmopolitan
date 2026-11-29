// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package unix

import (
	"syscall"
	"unsafe"
)

// Gettimeofday reads the clock with a system call, as the module does on arm64.
func Gettimeofday(tv *syscall.Timeval) error {
	if _, _, errno := RawSyscall(syscall.SYS_GETTIMEOFDAY, uintptr(unsafe.Pointer(tv)), 0, 0); errno != 0 {
		return errno
	}
	return nil
}
