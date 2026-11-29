// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// File and metadata syscalls emulated on macOS with dlsym-resolved Apple libc entries.

package cosmo

import "unsafe"

// File and metadata syscalls emulated on macOS with dlsym-resolved Apple libc entries.

// Apple AT_* flags that the file layer translates.
const appleAT_SYMLINK_FOLLOW = 0x40

// Linux AT_SYMLINK_FOLLOW, the linkat flag with an Apple counterpart.
const linuxAT_SYMLINK_FOLLOW = 0x400

// whence values for lseek, identical on both systems.
const (
	seekSET = 0
	seekCUR = 1
)

//go:nosplit
func darwinLinkat(olddirfd, oldpath, newdirfd, newpath, flags uintptr) (r1, r2, errno uintptr) {
	if flags&^uintptr(linuxAT_SYMLINK_FOLLOW) != 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	aflags := uintptr(0)
	if flags&linuxAT_SYMLINK_FOLLOW != 0 {
		aflags = appleAT_SYMLINK_FOLLOW
	}
	return darwinCall(darwinFns.Linkat, darwinXlatDirfd(olddirfd), oldpath,
		darwinXlatDirfd(newdirfd), newpath, aflags, 0)
}

//go:nosplit
func darwinFchownat(dirfd, path, uid, gid, flags uintptr) (r1, r2, errno uintptr) {
	if flags&^uintptr(linuxAT_SYMLINK_NOFOLLOW) != 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	aflags := uintptr(0)
	if flags&linuxAT_SYMLINK_NOFOLLOW != 0 {
		aflags = appleAT_SYMLINK_NOFOLLOW
	}
	return darwinCall(darwinFns.Fchownat, darwinXlatDirfd(dirfd), path, uid, gid, aflags, 0)
}

// darwinMknodat emulates mknodat with Apple's mknod, which has no
// directory-relative form.
//
//go:nosplit
func darwinMknodat(dirfd, path, mode, dev uintptr) (r1, r2, errno uintptr) {
	if int32(dirfd) != linuxAT_FDCWD {
		return ^uintptr(0), 0, darwinENOSYS
	}
	// S_IFMT file-type bits and the permission bits share their values.
	return darwinCall(darwinFns.Mknod, path, mode, dev, 0, 0, 0)
}

//go:nosplit
func darwinUtimensat(dirfd, path, times, flags uintptr) (r1, r2, errno uintptr) {
	if flags&^uintptr(linuxAT_SYMLINK_NOFOLLOW) != 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	aflags := uintptr(0)
	if flags&linuxAT_SYMLINK_NOFOLLOW != 0 {
		aflags = appleAT_SYMLINK_NOFOLLOW
	}
	if times == 0 {
		// A nil times array sets both stamps to now on both systems.
		return darwinCall(darwinFns.Utimensat, darwinXlatDirfd(dirfd), path, 0, aflags, 0, 0)
	}
	src := (*[2]linuxTimespec)(unsafe.Pointer(times))
	var ats [2]appleTimespec
	for i := 0; i < 2; i++ {
		ats[i].Sec = src[i].Sec
		ats[i].Nsec = darwinXlatUtimeNsec(src[i].Nsec)
	}
	return darwinCall(darwinFns.Utimensat, darwinXlatDirfd(dirfd), path,
		uintptr(unsafe.Pointer(&ats[0])), aflags, 0, 0)
}

// darwinSendfile emulates the Linux sendfile syscall.
//
// Things differ. Apple takes the FILE first and the SOCKET second, the
// reverse of Linux. Apple reports the transferred count through a
// value-result pointer instead of the return value. It fills that count
// in even when the call fails - a short transfer that stopped on EAGAIN
// still moved bytes. And Apple never moves the file offset, so a Linux
// caller that passed no offset (meaning "start where the file is and
// advance it") needs the offset read and written back here.
//
//go:nosplit
func darwinSendfile(outfd, infd, offptr, count uintptr) (r1, r2, errno uintptr) {
	if darwinFns.Sendfile == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	// Apple reads a zero count as "send to EOF". Linux sends nothing.
	if count == 0 {
		return 0, 0, 0
	}
	var off int64
	if offptr != 0 {
		off = *(*int64)(unsafe.Pointer(offptr))
	} else {
		r, _, e := darwinCall(darwinFns.Lseek, infd, 0, seekCUR, 0, 0, 0)
		if e != 0 {
			// A pipe or a socket has no offset to read, so it is a file type sendfile cannot serve.
			return ^uintptr(0), 0, darwinEINVAL
		}
		off = int64(r)
	}
	n := int64(count)
	r := darwinLibcCall6(darwinFns.Sendfile, infd, outfd, uintptr(off),
		uintptr(unsafe.Pointer(&n)), 0, 0)
	// errno belongs to the call that failed, so read it before the offset fixup below issues an lseek.
	var e uintptr
	if int64(r) == -1 {
		e = darwinErrno()
	}
	if n < 0 || n > int64(count) {
		return ^uintptr(0), 0, darwinEIO
	}
	if n > 0 {
		if offptr != 0 {
			*(*int64)(unsafe.Pointer(offptr)) = off + n
		} else if _, _, se := darwinCall(darwinFns.Lseek, infd, uintptr(off+n), seekSET, 0, 0, 0); se != 0 {
			return ^uintptr(0), 0, se
		}
	}
	if e != 0 && n == 0 {
		return ^uintptr(0), 0, e
	}
	// Bytes moved: report them as Linux does and let the caller meet the error on its next call.
	return uintptr(n), 0, 0
}

// The Apple structs themselves are in darwinabi_cosmo.go.
const (
	darwinStatfsSize  = unsafe.Sizeof(DarwinStatfs{})
	darwinUtsnameSize = unsafe.Sizeof(DarwinUtsname{})
)

// darwinStatfs emulates statfs/fstatfs, whose out-parameter is far too
// large to build on the nosplit dispatch spine.
//
//go:nosplit
func darwinStatfs(fn, pathOrFd, buf, size uintptr) (r1, r2, errno uintptr) {
	if buf == 0 || size < darwinStatfsSize {
		return ^uintptr(0), 0, darwinEINVAL
	}
	return darwinCall(fn, pathOrFd, buf, 0, 0, 0, 0)
}

// darwinFdatasync emulates fdatasync.
//
//go:nosplit
func darwinFdatasync(fd uintptr) (r1, r2, errno uintptr) {
	fn := darwinFns.Fdatasync
	if fn == 0 {
		fn = darwinFns.Fsync
	}
	return darwinCall(fn, fd, 0, 0, 0, 0, 0)
}

// darwinSync emulates sync.
//
//go:nosplit
func darwinSync() (r1, r2, errno uintptr) {
	if darwinFns.Sync == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	darwinLibcCall6(darwinFns.Sync, 0, 0, 0, 0, 0, 0)
	return 0, 0, 0
}

// darwinIoctl emulates ioctl for the requests whose argument means the same
// on both systems. Both window-size calls, where struct winsize is uint16s
// either way, and those job-control calls, whose argument is an int or
// nothing.
//
//go:nosplit
func darwinIoctl(fd, req, arg uintptr) (r1, r2, errno uintptr) {
	if areq, ok := DarwinXlatIoctl(req); ok {
		return darwinCallVariadic1(darwinFns.Ioctl, fd, areq, arg)
	}
	if _, ok := darwinXlatTermiosIoctl(req); ok {
		return darwinTermiosIoctl(fd, req, arg)
	}
	switch uint32(req) {
	case linuxTIOCSPTLCK:
		return darwinPtyLock(fd, arg)
	case linuxTIOCGPTN:
		return darwinPtyNumber(fd, arg)
	case linuxTCFLSH:
		queue, ok := DarwinQueueSelector(arg)
		if !ok {
			return ^uintptr(0), 0, darwinEINVAL
		}
		return darwinCallInt(darwinFns.Tcflush, fd, queue)
	case linuxTCXONC:
		action, ok := DarwinFlowAction(arg)
		if !ok {
			return ^uintptr(0), 0, darwinEINVAL
		}
		return darwinCallInt(darwinFns.Tcflow, fd, action)
	case linuxTCSBRK:
		// Linux sends a break for a zero and only drains for any other value.
		if arg == 0 {
			return darwinCallInt(darwinFns.Tcsendbreak, fd, 0)
		}
		return darwinCallInt(darwinFns.Tcdrain, fd, 0)
	case linuxTIOCGSID:
		return darwinTtySession(fd, arg)
	case linuxTIOCGETD:
		return darwinGetDiscipline(fd, arg)
	case linuxTIOCSETD:
		// A discipline other than the terminal's has no Apple number here.
		if arg == 0 {
			return ^uintptr(0), 0, darwinEFAULT
		}
		if *(*int32)(unsafe.Pointer(arg)) != 0 {
			return ^uintptr(0), 0, darwinEINVAL
		}
		return darwinCallVariadic1(darwinFns.Ioctl, fd, appleTIOCSETD, arg)
	case linuxTIOCSIG:
		signal, ok := DarwinPtySignal(arg)
		if !ok {
			return ^uintptr(0), 0, darwinEINVAL
		}
		return darwinCallVariadic1(darwinFns.Ioctl, fd, appleTIOCSIG, signal)
	case linuxFIOCLEX:
		return darwinCallVariadic1(darwinFns.Fcntl, fd, fcntlF_SETFD, fdCLOEXEC)
	case linuxFIONCLEX:
		return darwinCallVariadic1(darwinFns.Fcntl, fd, fcntlF_SETFD, 0)
	case linuxFIONBIO:
		return darwinSetNonblock(fd, arg)
	}
	return ^uintptr(0), 0, darwinENOSYS
}

// darwinFallocate serves Linux's fallocate over Apple's F_PREALLOCATE and
// ftruncate. DarwinFallocatePlan says what the host can do for the request.
//
//go:nosplit
func darwinFallocate(fd, mode, offset, length uintptr) (r1, r2, errno uintptr) {
	var stat linuxStat
	if _, _, failure := darwinFstat(fd, uintptr(unsafe.Pointer(&stat))); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	grow, resize, failure := DarwinFallocatePlan(int64(mode), int64(offset), int64(length), stat.Size, stat.Blocks)
	if failure != 0 {
		return ^uintptr(0), 0, failure
	}
	if grow == 0 {
		return 0, 0, 0
	}
	store := appleFstore{Flags: appleF_ALLOCATECONTIG | appleF_ALLOCATEALL, Posmode: appleF_PEOFPOSMODE, Length: grow}
	if _, _, failure := darwinCallVariadic1(darwinFns.Fcntl, fd, appleF_PREALLOCATE, uintptr(unsafe.Pointer(&store))); failure != 0 {
		// The volume has no run of that length in one piece. Ask for the same space in pieces.
		store = appleFstore{Flags: appleF_ALLOCATEALL, Posmode: appleF_PEOFPOSMODE, Length: grow}
		if _, _, failure := darwinCallVariadic1(darwinFns.Fcntl, fd, appleF_PREALLOCATE, uintptr(unsafe.Pointer(&store))); failure != 0 {
			return ^uintptr(0), 0, failure
		}
	}
	if !resize {
		return 0, 0, 0
	}
	if _, _, failure := darwinCall(darwinFns.Ftruncate, fd, offset+length, 0, 0, 0, 0); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	return 0, 0, 0
}

// darwinCallInt calls a libc function that returns a C int.
//
//go:nosplit
func darwinCallInt(fn, a1, a2 uintptr) (r1, r2, errno uintptr) {
	if fn == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	result := int32(darwinLibcCall6(fn, a1, a2, 0, 0, 0, 0))
	if result == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	return uintptr(result), 0, 0
}

// darwinTtySession serves Linux's TIOCGSID: the session whose controlling
// terminal fd is. Apple's libc answers it as tcgetsid.
//
//go:nosplit
func darwinTtySession(fd, arg uintptr) (r1, r2, errno uintptr) {
	if arg == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	session, _, failure := darwinCallInt(darwinFns.Tcgetsid, fd, 0)
	if failure != 0 {
		return ^uintptr(0), 0, failure
	}
	*(*int32)(unsafe.Pointer(arg)) = int32(session)
	return 0, 0, 0
}

// darwinGetDiscipline serves Linux's TIOCGETD. It answers for the terminal
// discipline alone, which is zero on both systems.
//
//go:nosplit
func darwinGetDiscipline(fd, arg uintptr) (r1, r2, errno uintptr) {
	if arg == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	var discipline int32
	if _, _, failure := darwinCallVariadic1(darwinFns.Ioctl, fd, appleTIOCGETD,
		uintptr(unsafe.Pointer(&discipline))); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	if discipline != 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	*(*int32)(unsafe.Pointer(arg)) = 0
	return 0, 0, 0
}

// darwinSetNonblock serves Linux's FIONBIO: a nonzero int at arg makes the
// descriptor non-blocking and a zero makes it block.
//
//go:nosplit
func darwinSetNonblock(fd, arg uintptr) (r1, r2, errno uintptr) {
	if arg == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	flags, _, failure := darwinCallVariadic1(darwinFns.Fcntl, fd, fcntlF_GETFL, 0)
	if failure != 0 {
		return ^uintptr(0), 0, failure
	}
	if *(*int32)(unsafe.Pointer(arg)) != 0 {
		flags |= appleO_NONBLOCK
	} else {
		flags &^= appleO_NONBLOCK
	}
	if _, _, failure := darwinCallVariadic1(darwinFns.Fcntl, fd, fcntlF_SETFL, flags); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	return 0, 0, 0
}

// darwinPtyLock serves Linux's TIOCSPTLCK on a pty master. Linux unlocks a
// pty with a zero and that is the whole of grantpt and unlockpt there. Apple
// wants a grant and then an unlock. Apple has no request that locks a pty
// again, so a nonzero argument is refused.
//
//go:nosplit
func darwinPtyLock(fd, arg uintptr) (r1, r2, errno uintptr) {
	if arg == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	if *(*int32)(unsafe.Pointer(arg)) != 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if _, _, failure := darwinCallVariadic1(darwinFns.Ioctl, fd, appleTIOCPTYGRANT, 0); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	return darwinCallVariadic1(darwinFns.Ioctl, fd, appleTIOCPTYUNLK, 0)
}

// darwinPtyNumber serves Linux's TIOCGPTN on a pty master: the number of the
// pty, which the caller puts after /dev/pts/. Apple answers with a name, and
// the number is the one in that name. The syscall package turns
// /dev/pts/<number> back into the name (syscall/devpts_cosmo.go).
//
//go:nosplit
func darwinPtyNumber(fd, arg uintptr) (r1, r2, errno uintptr) {
	if arg == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	var name [DarwinPtyNameSize]byte
	if _, _, failure := darwinCallVariadic1(darwinFns.Ioctl, fd, appleTIOCPTYGNAME,
		uintptr(unsafe.Pointer(&name))); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	number, ok := DarwinPtyNumber(&name)
	if !ok {
		return ^uintptr(0), 0, darwinEIO
	}
	*(*uint32)(unsafe.Pointer(arg)) = number
	return 0, 0, 0
}

// darwinTermiosIoctl serves TCGETS and the TCSETS forms over
// Apple's TIOCGETA/TIOCSETA family, converting the struct in both
// directions (termios_cosmo.go).
//
// A set is a read-modify-write, never a plain write. Apple's termios
// carries settings a Linux caller cannot name, and writing only what the
// caller passed would clear them. The read also fails first, with the
// right errno, when the descriptor is not a terminal.
//
// Nosplit, and so is everything it calls: the spine reaches this after
// entersyscall, where a stack growth is fatal.
//
//go:nosplit
func darwinTermiosIoctl(fd, req, arg uintptr) (r1, r2, errno uintptr) {
	if darwinFns.Ioctl == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	if arg == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	areq, ok := darwinXlatTermiosIoctl(req)
	if !ok {
		return ^uintptr(0), 0, darwinENOSYS
	}

	var at DarwinTermios
	if _, _, e := darwinCallVariadic1(darwinFns.Ioctl, fd, appleTIOCGETA,
		uintptr(unsafe.Pointer(&at))); e != 0 {
		return ^uintptr(0), 0, e
	}
	if req == linuxTCGETS {
		if !DarwinTermiosToLinux(&at, (*LinuxTermios)(unsafe.Pointer(arg))) {
			// The terminal reports a line speed with no Linux code. A wrong speed would be worse than a refused call.
			return ^uintptr(0), 0, darwinEINVAL
		}
		return 0, 0, 0
	}
	if !DarwinTermiosFromLinux((*LinuxTermios)(unsafe.Pointer(arg)), &at) {
		return ^uintptr(0), 0, darwinEINVAL
	}
	return darwinCallVariadic1(darwinFns.Ioctl, fd, areq, uintptr(unsafe.Pointer(&at)))
}

// darwinUname emulates uname. Same caller-owned-buffer contract as
// darwinStatfs, with the buffer as the only libc argument.
//
//go:nosplit
func darwinUname(buf, size uintptr) (r1, r2, errno uintptr) {
	if buf == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if size == 0 {
		return darwinUnameLinux(buf)
	}
	if size < darwinUtsnameSize {
		return ^uintptr(0), 0, darwinEINVAL
	}
	return darwinCall(darwinFns.Uname, buf, 0, 0, 0, 0, 0)
}

// darwinUnameSysctls names the value of each field of a utsname, in the
// order of the fields. Apple's uname reads the same values.
var darwinUnameSysctls = [...][]byte{
	[]byte("kern.ostype\x00"),
	[]byte("kern.hostname\x00"),
	[]byte("kern.osrelease\x00"),
	[]byte("kern.version\x00"),
	[]byte("hw.machine\x00"),
}

// darwinUnameVersion is the index of the version field.
const darwinUnameVersion = 3

// appleUtsnameField is the size of each field of Apple's utsname.
const appleUtsnameField = 256

// darwinUnameLinux serves the uname a Linux caller makes: no size, and a
// Linux utsname at buf. Each value is read into one buffer the size of a
// field of Apple's utsname, then cut to the Linux field. The host copies
// nothing of a value that does not fit, so the Linux field is too small to
// read into. A forked child can run this: it keeps nothing on the heap.
// The domain name stays empty.
//
//go:nosplit
func darwinUnameLinux(buf uintptr) (r1, r2, errno uintptr) {
	if darwinFns.SysctlName == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	*(*[LinuxUtsnameSize]byte)(unsafe.Pointer(buf)) = [LinuxUtsnameSize]byte{}
	var value [appleUtsnameField]byte
	for field := range darwinUnameSysctls {
		value[0] = 0
		length := uintptr(len(value))
		result := int32(darwinLibcCall6(darwinFns.SysctlName,
			uintptr(unsafe.Pointer(&darwinUnameSysctls[field][0])), uintptr(unsafe.Pointer(&value[0])),
			uintptr(unsafe.Pointer(&length)), 0, 0, 0))
		if result == -1 {
			// Apple's uname takes ENOMEM as an answer too: the value is longer than its field.
			if failure := darwinErrno(); failure != darwinENOMEM {
				return ^uintptr(0), 0, failure
			}
		}
		out := (*[LinuxUtsnameField]byte)(unsafe.Pointer(buf + uintptr(field)*LinuxUtsnameField))
		for at := 0; at < LinuxUtsnameField-1 && value[at] != 0; at++ {
			out[at] = value[at]
		}
	}
	DarwinTidyVersion((*[LinuxUtsnameField]byte)(unsafe.Pointer(buf + darwinUnameVersion*LinuxUtsnameField)))
	return 0, 0, 0
}
