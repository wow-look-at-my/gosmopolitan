// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// memfd_create on a macOS host, which has no such call.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"internal/strconv"
	"sync/atomic"
	"unsafe"
)

// Apple's shared memory object takes no read and no write, so the file here
// is a file of the temporary directory with no name.

const (
	linuxMFD_CLOEXEC       = 0x1
	linuxMFD_ALLOW_SEALING = 0x2
	linuxMFD_NOEXEC_SEAL   = 0x8
	linuxMFD_EXEC          = 0x10

	// memfdNameMax is the longest name Linux takes, with no zero byte.
	memfdNameMax = 249
	// memfdTries bounds the names one call tries.
	memfdTries = 64
)

// memfdSerial makes the names of one process differ.
var memfdSerial atomic.Uint64

// memfdTrap reports whether trap is memfd_create on a host with none.
//
//go:nosplit
func memfdTrap(trap uintptr) bool {
	return trap == sysMemfdCreate && cosmo.Darwin()
}

// memfdSyscall serves the trapped call.
//
//go:nosplit
func memfdSyscall(a1, a2 uintptr) (r1, r2 uintptr, err Errno) {
	return epollResult(memfdCreate((*byte)(unsafe.Pointer(a1)), a2))
}

// memfdDir is where the files go: the temporary directory of the user.
func memfdDir() string {
	if dir, found := Getenv("TMPDIR"); found && dir != "" {
		return dir
	}
	return "/tmp"
}

// memfdCreate makes a file with no name and returns its descriptor.
func memfdCreate(name *byte, flags uintptr) (uintptr, Errno) {
	if flags&^uintptr(linuxMFD_CLOEXEC|linuxMFD_ALLOW_SEALING|linuxMFD_NOEXEC_SEAL|linuxMFD_EXEC) != 0 {
		return 0, EINVAL
	}
	if flags&linuxMFD_NOEXEC_SEAL != 0 && flags&linuxMFD_EXEC != 0 {
		return 0, EINVAL
	}
	if name == nil {
		return 0, EFAULT
	}
	for length := 0; *(*byte)(unsafe.Add(unsafe.Pointer(name), length)) != 0; length++ {
		if length == memfdNameMax {
			return 0, EINVAL
		}
	}
	mode := O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW
	if flags&linuxMFD_CLOEXEC != 0 {
		mode |= O_CLOEXEC
	}
	dir := memfdDir()
	pid := Getpid()
	for try := 0; try < memfdTries; try++ {
		path := dir + "/.memfd-" + strconv.Itoa(pid) + "-" + strconv.Itoa(int(memfdSerial.Add(1))) + "-" + strconv.Itoa(int(runtime_nanotime()))
		fd, failure := Open(path, mode, 0o600)
		if failure == EEXIST {
			continue
		}
		if failure != nil {
			return 0, failure.(Errno)
		}
		if failure = Unlink(path); failure != nil {
			Close(fd)
			return 0, failure.(Errno)
		}
		return uintptr(fd), 0
	}
	return 0, EEXIST
}
