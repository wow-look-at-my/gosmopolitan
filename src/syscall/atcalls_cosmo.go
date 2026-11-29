// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// openat2 and execveat on a macOS host, which has neither.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"internal/strconv"
	"unsafe"
)

// openHow is Linux's struct open_how.
type openHow struct {
	Flags   uint64
	Mode    uint64
	Resolve uint64
}

const (
	// linuxRESOLVE_NO_MAGICLINKS refuses the links of /proc that name no path. This host has none.
	linuxRESOLVE_NO_MAGICLINKS = 0x02

	linuxAT_SYMLINK_NOFOLLOW = 0x100
	linuxAT_EMPTY_PATH       = 0x1000

	// openModeBits is every bit a mode has.
	openModeBits = 0o7777
	// atPathMax is the longest path of a descriptor.
	atPathMax = 4096
)

// atCallTrap reports whether trap is one of the calls of this file on a host with none.
//
//go:nosplit
func atCallTrap(trap uintptr) bool {
	return (trap == sysOpenat2 || trap == sysExecveat) && cosmo.Darwin()
}

// atCallSyscall serves a trapped call.
//
//go:nosplit
func atCallSyscall(trap, a1, a2, a3, a4, a5 uintptr) (r1, r2 uintptr, err Errno) {
	if trap == sysExecveat {
		return epollResult(0, execveAt(int(a1), (*byte)(unsafe.Pointer(a2)), a3, a4, a5))
	}
	return epollResult(openAt2(a1, a2, (*openHow)(unsafe.Pointer(a3)), a4))
}

// openAt2 serves openat2 for a request with no rule about how the path
// resolves. The host follows no such rule, so a request with one is ENOSYS.
// This is what a caller with a fallback of its own looks for.
func openAt2(dirfd, path uintptr, how *openHow, size uintptr) (uintptr, Errno) {
	if how == nil {
		return 0, EFAULT
	}
	if size < unsafe.Sizeof(*how) {
		return 0, EINVAL
	}
	// Linux takes a longer struct of a later version when the part it does not know is zero.
	for at := unsafe.Sizeof(*how); at < size; at++ {
		if at >= atPathMax || *(*byte)(unsafe.Add(unsafe.Pointer(how), at)) != 0 {
			return 0, E2BIG
		}
	}
	if how.Resolve&^linuxRESOLVE_NO_MAGICLINKS != 0 {
		return 0, ENOSYS
	}
	creates := how.Flags&O_CREAT != 0
	if how.Mode&^openModeBits != 0 || (how.Mode != 0 && !creates) {
		return 0, EINVAL
	}
	fd, _, failure := Syscall6(SYS_OPENAT, dirfd, path, uintptr(how.Flags), uintptr(how.Mode), 0, 0)
	return fd, failure
}

// descriptorPath returns the path of an open descriptor.
func descriptorPath(fd int) (string, Errno) {
	var buf [atPathMax]byte
	n, failure := Readlink("/proc/self/fd/"+strconv.Itoa(fd), buf[:])
	if failure != nil {
		return "", failure.(Errno)
	}
	return string(buf[:n]), 0
}

// execveAt serves execveat with an execve of the path the arguments name.
func execveAt(dirfd int, path *byte, argv, envp, flags uintptr) Errno {
	if flags&^uintptr(linuxAT_SYMLINK_NOFOLLOW|linuxAT_EMPTY_PATH) != 0 {
		return EINVAL
	}
	if path == nil {
		return EFAULT
	}
	length := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(path), length)) != 0 {
		if length++; length >= atPathMax {
			return ENAMETOOLONG
		}
	}
	name := string(unsafe.Slice(path, length))
	switch {
	case name == "":
		if flags&linuxAT_EMPTY_PATH == 0 {
			return ENOENT
		}
		file, failure := descriptorPath(dirfd)
		if failure != 0 {
			return failure
		}
		name = file
	case name[0] != '/' && dirfd != _AT_FDCWD:
		dir, failure := descriptorPath(dirfd)
		if failure != 0 {
			return failure
		}
		name = dir + "/" + name
	}
	if flags&linuxAT_SYMLINK_NOFOLLOW != 0 {
		var st Stat_t
		if failure := Lstat(name, &st); failure != nil {
			return failure.(Errno)
		}
		if st.Mode&S_IFMT == S_IFLNK {
			return ELOOP
		}
	}
	program, failure := BytePtrFromString(name)
	if failure != nil {
		return EINVAL
	}
	_, _, errno := RawSyscall(SYS_EXECVE, uintptr(unsafe.Pointer(program)), argv, envp)
	return errno
}
