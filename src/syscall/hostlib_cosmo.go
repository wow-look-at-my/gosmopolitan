// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// hostlib_cosmo.go reaches the libraries of macOS through Syscall6.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"runtime"
	"unsafe"
)

// SYS_COSMO_HOSTLIB gets ENOSYS from an older toolchain and from any host but macOS on arm64.
const SYS_COSMO_HOSTLIB = 0x636f736d

// The first argument of SYS_COSMO_HOSTLIB. A path and a name end in a zero
// byte. One that macOS does not have is ENOENT.
const (
	// COSMO_HOSTLIB_OPEN takes the path of a library and returns its handle.
	COSMO_HOSTLIB_OPEN = 1
	// COSMO_HOSTLIB_SYMBOL takes a handle and a name, and returns an address.
	COSMO_HOSTLIB_SYMBOL = 2
	// COSMO_HOSTLIB_CALL takes the address of a C function, a pointer to its arguments and their number.
	COSMO_HOSTLIB_CALL = 3
)

// hostlibArgs is the most arguments that runtime.CosmoDarwinCall takes.
const hostlibArgs = 16

//go:nosplit
func hostlibTrap(trap uintptr) bool {
	return trap == SYS_COSMO_HOSTLIB && cosmo.Darwin()
}

//go:nosplit
func hostlibSyscall(operation, a, b, c uintptr) (r1, r2 uintptr, err Errno) {
	r1, err = hostlib(operation, a, b, c)
	return r1, 0, err
}

func hostlib(operation, a, b, c uintptr) (uintptr, Errno) {
	if runtime.GOARCH != "arm64" {
		return 0, ENOSYS
	}
	found := uintptr(0)
	switch operation {
	case COSMO_HOSTLIB_OPEN:
		if a == 0 {
			return 0, EFAULT
		}
		found = runtime.CosmoDarwinLibrary(inotifyPath((*byte)(unsafe.Pointer(a))))
	case COSMO_HOSTLIB_SYMBOL:
		if b == 0 {
			return 0, EFAULT
		}
		found = runtime.CosmoDarwinSymbol(a, inotifyPath((*byte)(unsafe.Pointer(b))))
	case COSMO_HOSTLIB_CALL:
		if a == 0 || c > hostlibArgs || b == 0 && c != 0 {
			return 0, EINVAL
		}
		return runtime.CosmoDarwinCall(a, unsafe.Slice((*uintptr)(unsafe.Pointer(b)), c)...), 0
	default:
		return 0, EINVAL
	}
	if found == 0 {
		return 0, ENOENT
	}
	return found, 0
}
