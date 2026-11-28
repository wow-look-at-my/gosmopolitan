// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// Paths a program written for Linux reads, on a host that has neither: /dev/pts and /proc.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

const (
	devPtsRoot = "/dev/pts"
	procRoot   = "/proc"

	// hostPathMax bounds the path a trap copies. A longer one is not a path this file serves.
	hostPathMax = 1024
)

// hostPathTrap reports whether a syscall names a path under /dev/pts or
// /proc on a macOS host. An absolute path names one whatever the directory
// descriptor is. A relative path names one when the descriptor is an open
// /proc directory, which is how a reader asks about the entries it listed.
//
//go:nosplit
func hostPathTrap(trap, dirfd, path uintptr) bool {
	if !cosmo.Darwin() || path == 0 {
		return false
	}
	switch trap {
	case SYS_OPENAT, SYS_NEWFSTATAT, SYS_READLINKAT, SYS_FACCESSAT, SYS_FCHMODAT, SYS_FCHOWNAT:
	default:
		return false
	}
	if *(*byte)(unsafe.Pointer(path)) != '/' {
		return procDirFd(dirfd)
	}
	return hostPathUnder(path, procRoot) || hostPathUnder(path, devPtsRoot)
}

// hostPathUnder reports whether the C string at path is root or a path below it.
//
//go:nosplit
func hostPathUnder(path uintptr, root string) bool {
	for idx := 0; idx < len(root); idx++ {
		if *(*byte)(unsafe.Pointer(path + uintptr(idx))) != root[idx] {
			return false
		}
	}
	next := *(*byte)(unsafe.Pointer(path + uintptr(len(root))))
	return next == 0 || next == '/'
}

// hostPathSyscall serves a trapped syscall. A caller's buffer may be on its
// own stack, and the work below can grow that stack. So each address becomes
// a pointer here, in a nosplit function, where the stack cannot move.
//
//go:nosplit
func hostPathSyscall(trap, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err Errno, served bool) {
	path := (*byte)(unsafe.Pointer(a2))
	if trap == SYS_NEWFSTATAT || trap == SYS_READLINKAT {
		return hostPathInto(trap, a1, path, unsafe.Pointer(a3), a4)
	}
	return hostPathPlain(trap, a1, path, a3, a4, a5)
}

// hostSyscall6 is the tail of Syscall6: the host's own answer, with no trap in front of it.
//
//go:uintptrkeepalive
//go:nosplit
func hostSyscall6(trap, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err Errno) {
	runtime_entersyscall()
	r1, r2, err = RawSyscall6(trap, a1, a2, a3, a4, a5, a6)
	runtime_exitsyscall()
	return
}

// hostPathString copies the C string at path and makes it absolute. A
// relative path is below the /proc directory dirfd stands for. It reports
// false for a path too long to be served, and for a relative path whose
// descriptor is no such directory.
func hostPathString(dirfd uintptr, path *byte) (string, bool) {
	buf := make([]byte, 0, 64)
	for idx := 0; idx < hostPathMax; idx++ {
		char := *(*byte)(unsafe.Add(unsafe.Pointer(path), idx))
		if char != 0 {
			buf = append(buf, char)
			continue
		}
		if len(buf) > 0 && buf[0] == '/' {
			return string(buf), true
		}
		state := procDirLive(int(dirfd))
		if state == nil {
			return "", false
		}
		if len(buf) == 0 {
			return state.path, true
		}
		return state.path + "/" + string(buf), true
	}
	return "", false
}

// hostPathInto serves both syscalls that write into a caller's buffer: fstatat and readlinkat.
func hostPathInto(trap, dirfd uintptr, path *byte, out unsafe.Pointer, a4 uintptr) (r1, r2 uintptr, err Errno, served bool) {
	name, ok := hostPathString(dirfd, path)
	if !ok {
		return 0, 0, 0, false
	}
	if host, ok := devPtsHostPath(name); ok {
		r1, r2, err = hostSyscall6(trap, dirfd, uintptr(unsafe.Pointer(&host[0])), uintptr(out), a4, 0, 0)
		return r1, r2, err, true
	}
	if !procPath(name) {
		return 0, 0, 0, false
	}
	node, failure := procLookup(procHostNow(), name)
	if failure != 0 {
		return ^uintptr(0), 0, failure, true
	}
	if trap == SYS_READLINKAT {
		count, failure := procReadlink(node, unsafe.Slice((*byte)(out), int(a4)))
		if failure != 0 {
			return ^uintptr(0), 0, failure, true
		}
		return uintptr(count), 0, 0, true
	}
	if failure := procStat(procHostNow(), node, a4&_AT_SYMLINK_NOFOLLOW == 0, (*Stat_t)(out)); failure != 0 {
		return ^uintptr(0), 0, failure, true
	}
	return 0, 0, 0, true
}

// hostPathPlain serves the syscalls whose other arguments are plain numbers: openat, faccessat, fchmodat, fchownat.
func hostPathPlain(trap, dirfd uintptr, path *byte, a3, a4, a5 uintptr) (r1, r2 uintptr, err Errno, served bool) {
	name, ok := hostPathString(dirfd, path)
	if !ok {
		return 0, 0, 0, false
	}
	if host, ok := devPtsHostPath(name); ok {
		r1, r2, err = hostSyscall6(trap, dirfd, uintptr(unsafe.Pointer(&host[0])), a3, a4, a5, 0)
		return r1, r2, err, true
	}
	if !procPath(name) {
		return 0, 0, 0, false
	}
	node, failure := procLookup(procHostNow(), name)
	if failure != 0 {
		return ^uintptr(0), 0, failure, true
	}
	switch trap {
	case SYS_OPENAT:
		fd, failure := procOpen(node, name, int(a3))
		if failure != 0 {
			return ^uintptr(0), 0, failure, true
		}
		return uintptr(fd), 0, 0, true
	case SYS_FACCESSAT:
		// Nothing under /proc takes a write here.
		if a3&2 != 0 {
			return ^uintptr(0), 0, EACCES, true
		}
		return 0, 0, 0, true
	}
	// A mode or an owner of a /proc file is not this process's to change.
	return ^uintptr(0), 0, EPERM, true
}

// devPtsHostPath turns Linux's name for a pty slave into the macOS name, as a
// C string. A later pty is /dev/ttys003 there, and the ptmx entry is
// /dev/ptmx. Every other path reports false, /dev/pts itself included. The
// reason is that macOS has no directory of only the pty slaves.
func devPtsHostPath(name string) ([]byte, bool) {
	if len(name) <= len(devPtsRoot)+1 || name[:len(devPtsRoot)+1] != devPtsRoot+"/" {
		return nil, false
	}
	leaf := name[len(devPtsRoot)+1:]
	if leaf == "ptmx" {
		return []byte("/dev/ptmx\x00"), true
	}
	number, ok := procAtoi(leaf)
	if !ok {
		return nil, false
	}
	host := make([]byte, 32)
	length := cosmo.DarwinPtyPath(host, uint32(number))
	if length == 0 {
		return nil, false
	}
	host[length] = 0
	return host[:length+1], true
}

const (
	linuxTIOCGPTN    = 0x80045430
	linuxTIOCGPTPEER = 0x5441
)

// ptyPeerTrap reports whether a syscall is Linux's TIOCGPTPEER on a macOS host.
//
//go:nosplit
func ptyPeerTrap(trap, request uintptr) bool {
	return trap == SYS_IOCTL && uint32(request) == linuxTIOCGPTPEER && cosmo.Darwin()
}

// ptyPeer serves TIOCGPTPEER: it opens the slave of the pty behind master
// with the caller's open flags. Apple has no such request. This asks for the
// number of the pty and opens the name that the number stands for.
func ptyPeer(master, flags uintptr) (r1, r2 uintptr, err Errno) {
	var number uint32
	if _, _, failure := hostSyscall6(SYS_IOCTL, master, linuxTIOCGPTN, uintptr(unsafe.Pointer(&number)), 0, 0, 0); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	var name [32]byte
	if cosmo.DarwinPtyPath(name[:len(name)-1], number) == 0 {
		return ^uintptr(0), 0, EIO
	}
	dirfd := _AT_FDCWD
	return hostSyscall6(SYS_OPENAT, uintptr(dirfd), uintptr(unsafe.Pointer(&name[0])), flags, 0, 0, 0)
}

// procAtoi reads a decimal number with no sign and no leading zero, the way
// a pid or a pty number is written in a path.
func procAtoi(text string) (int, bool) {
	if text == "" || len(text) > 9 || (text[0] == '0' && len(text) > 1) {
		return 0, false
	}
	number := 0
	for idx := 0; idx < len(text); idx++ {
		if text[idx] < '0' || text[idx] > '9' {
			return 0, false
		}
		number = number*10 + int(text[idx]-'0')
	}
	return number, true
}
