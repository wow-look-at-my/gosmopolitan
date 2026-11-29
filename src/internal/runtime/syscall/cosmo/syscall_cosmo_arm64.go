// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// Darwin (macOS ARM64) syscall emulation.

package cosmo

import "unsafe"

// Darwin (macOS ARM64) syscall emulation.
//
// On macOS the APE loader hands the runtime a Syslib table of Apple libc
// functions; raw SVC syscalls are forbidden by XNU. The assembly fast path
// in asm_cosmo_arm64.s dispatches the hot syscalls straight to Syslib
// entries. Everything else lands here (via a framed CALL from the
// dispatcher) and is emulated with libc functions the runtime resolved
// through the Syslib's dlsym at startup (see runtime.osArchInit).
//
// Results follow the Linux syscall convention the callers expect:
// (r1, r2, errno) with a positive LINUX errno number. Apple errnos are
// translated with the shared table in runtime/sys_cosmo_arm64.s.

// DarwinFns holds host libc function pointers resolved by the runtime at
// startup on macOS. A zero field means the symbol was unavailable; the
// emulation then fails with ENOSYS so the gap is visible instead of
// silently misbehaving.
type DarwinFns struct {
	// Resolved via Syslib dlsym(RTLD_DEFAULT, ...).
	Getpid  uintptr
	Getppid uintptr
	Getuid  uintptr
	Geteuid uintptr
	Getgid  uintptr
	Getegid uintptr
	Umask   uintptr
	Fcntl   uintptr
	// Dup backs SYS_DUP for internal/poll's dupCloseOnExecOld - net.FileConn's fallback.
	Dup        uintptr
	Mkdirat    uintptr
	Unlinkat   uintptr
	Renameat   uintptr
	Fstatat    uintptr
	Fstat      uintptr
	Getcwd     uintptr
	Chdir      uintptr
	Faccessat  uintptr
	Readlinkat uintptr
	// Readv/Writev pass through directly: struct iovec is {base *byte, len size_t} on both Linux and Apple.
	Readv  uintptr
	Writev uintptr
	// Getdirentries is Apple's __getdirentries64: the raw directory read behind libc's readdir.
	Getdirentries uintptr
	// Pread/Pwrite/Lseek back SYS_PREAD64/SYS_PWRITE64/SYS_LSEEK (os.File.ReadAt/WriteAt/Seek).
	Pread  uintptr
	Pwrite uintptr
	Lseek  uintptr
	Error  uintptr // int *__error(void): Apple's errno location
	// Listxattr/Getxattr/Setxattr back those path xattr syscalls. Apple takes an options word where Linux has an l-prefixed twin.
	Listxattr uintptr
	Getxattr  uintptr
	Setxattr  uintptr

	// Socket layer (socket_cosmo_arm64.go).
	Socket      uintptr
	Socketpair  uintptr
	Bind        uintptr
	Listen      uintptr
	Accept      uintptr
	Connect     uintptr
	Getsockname uintptr
	Getpeername uintptr
	Sendto      uintptr
	Recvfrom    uintptr
	Sendmsg     uintptr
	Recvmsg     uintptr
	Setsockopt  uintptr
	Getsockopt  uintptr
	Shutdown    uintptr

	// Process layer (exec_cosmo_arm64.go).
	Pipe    uintptr
	Dup2    uintptr
	Setsid  uintptr
	Setpgid uintptr
	Execve  uintptr
	Wait4   uintptr
	Waitid  uintptr
	Kill    uintptr

	// File and metadata layer (file_cosmo_arm64.go).
	Fsync     uintptr
	Ftruncate uintptr
	Truncate  uintptr
	Fchmod    uintptr
	Fchmodat  uintptr
	Fchown    uintptr
	Fchownat  uintptr
	Fchdir    uintptr
	Linkat    uintptr
	Symlinkat uintptr
	Mknod     uintptr
	Utimensat uintptr
	// Flock backs SYS_FLOCK.
	Flock uintptr
	// Madvise backs SYS_MADVISE; see darwinMadvise for the advice values.
	Madvise uintptr
	// Fdatasync may be absent; darwinFdatasync falls back to Fsync.
	Fdatasync uintptr
	Sync      uintptr
	// Ioctl is VARIADIC: it must be called through darwinCallVariadic1, never darwinCall.
	Ioctl uintptr
	// Those libc calls behind TCFLSH, TCSBRK and TCXONC.
	Tcflush     uintptr
	Tcdrain     uintptr
	Tcsendbreak uintptr
	Tcflow      uintptr
	// Tcgetsid backs TIOCGSID.
	Tcgetsid uintptr
	Getsid   uintptr
	Preadv   uintptr
	Pwritev  uintptr
	Mincore  uintptr
	Msync    uintptr
	Mlock    uintptr
	Munlock  uintptr
	Statfs   uintptr
	Fstatfs  uintptr
	Sendfile uintptr

	// SysctlName is sysctlbyname. It backs the uname of a Linux caller.
	SysctlName uintptr

	// The calls of xsys_cosmo_arm64.go. ExitNow is _exit, ClockRes is clock_getres, Rmxattr is removexattr and Frmxattr is fremovexattr.
	ExitNow    uintptr
	ClockRes   uintptr
	Fsetxattr  uintptr
	Fgetxattr  uintptr
	Flistxattr uintptr
	Rmxattr    uintptr
	Frmxattr   uintptr
	Getitimer  uintptr
	Setitimer  uintptr
	Times      uintptr
	Nanosleep  uintptr
	ClockGet   uintptr
	Sigmask    uintptr

	// Shared memory, and the calls that set what names the host and its time. Setdomain is setdomainname and ClockSet is clock_settime.
	Shmget      uintptr
	Shmat       uintptr
	Shmdt       uintptr
	Shmctl      uintptr
	Sethostname uintptr
	Setdomain   uintptr
	Settime     uintptr
	ClockSet    uintptr

	// The calls about a thread and its process (thread_cosmo_arm64.go).
	ProcInfo   uintptr
	ThreadKill uintptr
	Setname    uintptr
	Getname    uintptr
	Yield      uintptr
	Sigpending uintptr

	// The calls. Getsched and Setsched are pthread_getschedparam and pthread_setschedparam.
	PrioMax    uintptr
	PrioMin    uintptr
	Getsched   uintptr
	Setsched   uintptr
	CPUNumber  uintptr
	Seteuid    uintptr
	Setegid    uintptr
	Acct       uintptr
	Unmount    uintptr
	Sigsuspend uintptr
	Msgget     uintptr
	Msgsnd     uintptr
	Msgrcv     uintptr
	Msgctl     uintptr
	Semget     uintptr
	Semop      uintptr
	Semctl     uintptr
	UlockWait  uintptr
	UlockWake  uintptr

	// Credential, priority and resource-limit layer (proc_cosmo_arm64.go).
	Chroot       uintptr
	Setuid       uintptr
	Setgid       uintptr
	Setreuid     uintptr
	Setregid     uintptr
	Getpgid      uintptr
	Getgroups    uintptr
	Setgroups    uintptr
	Getpriority  uintptr
	Setpriority  uintptr
	Getrlimit    uintptr
	Setrlimit    uintptr
	Uname        uintptr
	Getrusage    uintptr
	Gettimeofday uintptr

	// Taken directly from the Syslib table.
	PthreadSelf uintptr
	Getentropy  uintptr // Syslib v5+; sysret-wrapped (-errno on failure)
	Close       uintptr // Syslib v4+; used for error-path fd cleanup
}

var darwinFns DarwinFns

// darwinErrorFn mirrors darwinFns.Error for the assembly errno trampoline.
var darwinErrorFn uintptr

// SetDarwinFns installs the resolved function table. Called once from
// runtime.osArchInit before any user code runs.
func SetDarwinFns(f *DarwinFns) {
	darwinFns = *f
	darwinErrorFn = f.Error
	darwinHost = true
}

// Linux arm64 syscall numbers emulated only by the slow path. The shared
// fast-path numbers live in defs_cosmo_arm64.go.
const (
	sysGETCWD       = 17
	sysDUP          = 23
	sysIOCTL        = 29
	sysFLOCK        = 32
	sysMKNODAT      = 33
	sysMKDIRAT      = 34
	sysUNLINKAT     = 35
	sysSYMLINKAT    = 36
	sysLINKAT       = 37
	sysRENAMEAT     = 38
	sysSTATFS       = 43
	sysFSTATFS      = 44
	sysTRUNCATE     = 45
	sysFTRUNCATE    = 46
	sysFACCESSAT    = 48
	sysCHDIR        = 49
	sysFCHDIR       = 50
	sysCHROOT       = 51
	sysFCHMOD       = 52
	sysFCHMODAT     = 53
	sysFCHOWNAT     = 54
	sysFCHOWN       = 55
	sysGETDENTS64   = 61
	sysLSEEK        = 62
	sysREADV        = 65
	sysWRITEV       = 66
	sysPWRITE64     = 68
	sysSENDFILE     = 71
	sysSETXATTR     = 5
	sysLSETXATTR    = 6
	sysGETXATTR     = 8
	sysLGETXATTR    = 9
	sysLISTXATTR    = 11
	sysLLISTXATTR   = 12
	sysREADLINKAT   = 78
	sysNEWFSTATAT   = 79
	sysFSTAT        = 80
	sysSYNC         = 81
	sysFSYNC        = 82
	sysFDATASYNC    = 83
	sysUTIMENSAT    = 88
	sysMADVISE      = 233
	sysSETPRIORITY  = 140
	sysGETPRIORITY  = 141
	sysSETREGID     = 143
	sysSETGID       = 144
	sysSETREUID     = 145
	sysSETUID       = 146
	sysGETPGID      = 155
	sysGETSID       = 156
	sysFALLOCATE    = 47
	sysPREADV       = 69
	sysPWRITEV      = 70
	sysMINCORE      = 232
	sysMSYNC        = 227
	sysMLOCK        = 228
	sysMUNLOCK      = 229
	sysGETGROUPS    = 158
	sysSETGROUPS    = 159
	sysUNAME        = 160
	sysGETRUSAGE    = 165
	sysUMASK        = 166
	sysGETTIMEOFDAY = 169
	sysGETPPID      = 173
	sysGETUID       = 174
	sysGETEUID      = 175
	sysGETGID       = 176
	sysGETEGID      = 177
	sysPRLIMIT64    = 261
	sysRENAMEAT2    = 276
	sysGETRANDOM    = 278
)

// Errno values (Linux numbering) produced by the emulation itself.
const (
	darwinEIO    = 5
	darwinENOMEM = 12
	darwinEFAULT = 14
	darwinEINVAL = 22
	darwinENOSYS = 38
)

// Linux AT_* values as passed by the syscall package.
const (
	linuxAT_FDCWD            = -100
	linuxAT_SYMLINK_NOFOLLOW = 0x100
	linuxAT_REMOVEDIR        = 0x200
	linuxAT_EMPTY_PATH       = 0x1000
)

// Apple equivalents.
const (
	appleAT_FDCWD            = -2
	appleAT_SYMLINK_NOFOLLOW = 0x20
	appleAT_REMOVEDIR        = 0x80
)

// appleTimespec matches Apple's struct timespec on arm64.
type appleTimespec struct {
	Sec  int64
	Nsec int64
}

// appleStat matches Apple's struct stat (__DARWIN_STRUCT_STAT64) on
// arm64: many bytes.
type appleStat struct {
	Dev      int32
	Mode     uint16
	Nlink    uint16
	Ino      uint64
	Uid      uint32
	Gid      uint32
	Rdev     int32
	_        int32
	Atim     appleTimespec
	Mtim     appleTimespec
	Ctim     appleTimespec
	Birthtim appleTimespec
	Size     int64
	Blocks   int64
	Blksize  int32
	Flags    uint32
	Gen      uint32
	Lspare   int32
	Qspare   [2]int64
}

// linuxTimespec matches syscall.Timespec for GOOS=cosmo.
type linuxTimespec struct {
	Sec  int64
	Nsec int64
}

// linuxStat must match syscall.Stat_t in syscall/ztypes_cosmo_arm64.go.
type linuxStat struct {
	Dev     uint64
	Ino     uint64
	Mode    uint32
	Nlink   uint32
	Uid     uint32
	Gid     uint32
	Rdev    uint64
	_       uint64
	Size    int64
	Blksize int32
	_       int32
	Blocks  int64
	Atim    linuxTimespec
	Mtim    linuxTimespec
	Ctim    linuxTimespec
	_       [2]int32
}

//go:noescape
func darwinLibcCall6(fn, a1, a2, a3, a4, a5, a6 uintptr) uintptr

//go:noescape
func xlatErrnoDarwin(errno uintptr) uintptr

//go:noescape
func darwinErrno() uintptr

// Other descriptors pass through unchanged.
//
//go:nosplit
func darwinXlatDirfd(fd uintptr) uintptr {
	if int32(fd) == linuxAT_FDCWD {
		return ^uintptr(1)
	}
	return fd
}

// darwinXattrNofollow is Apple's XATTR_NOFOLLOW for an l-prefixed Linux call.
//
//go:nosplit
func darwinXattrNofollow(nofollow bool) uintptr {
	if nofollow {
		return 0x1
	}
	return 0
}

// darwinXattrBuf passes a NULL buffer for a size of zero. Linux reads the
// first size as a query for the size.
//
//go:nosplit
func darwinXattrBuf(buf, size uintptr) uintptr {
	if size == 0 {
		return 0
	}
	return buf
}

// darwinXattrFlags maps Linux XATTR_CREATE and XATTR_REPLACE to Apple's values.
//
//go:nosplit
func darwinXattrFlags(flags uintptr) uintptr {
	var opts uintptr
	if flags&1 != 0 {
		opts |= 0x2
	}
	if flags&2 != 0 {
		opts |= 0x4
	}
	return opts
}

//
//go:nosplit
func darwinCall(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2, errno uintptr) {
	if fn == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	r := darwinLibcCall6(fn, a1, a2, a3, a4, a5, a6)
	if int64(r) == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	return r, 0, 0
}

func darwinLibcCallVariadic1(fn, a1, a2, v1 uintptr) uintptr

// darwinLibcCallVariadic3 calls a variadic libc function of multiple fixed arguments.
func darwinLibcCallVariadic3(fn, a1, a2, a3, v1 uintptr) uintptr

//
//go:nosplit
func darwinCallVariadic1(fn, a1, a2, v1 uintptr) (r1, r2, errno uintptr) {
	if fn == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	r := darwinLibcCallVariadic1(fn, a1, a2, v1)
	if int64(r) == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	return r, 0, 0
}

// darwinCallNoError invokes a libc function that cannot fail (getpid and
// friends) and shapes the result for Syscall6.
//
//go:nosplit
func darwinCallNoError(fn uintptr) (r1, r2, errno uintptr) {
	if fn == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	return darwinLibcCall6(fn, 0, 0, 0, 0, 0, 0), 0, 0
}

// syscall6SlowDarwin emulates Linux syscalls that the assembly fast path does
// not handle, using dlsym-resolved Apple libc functions. It is called from
// Syscall6's darwin path, so it must keep exactly Syscall6's signature.
//
// The dispatch spine and every syscall a forked child can reach are nosplit.
// That path never grows the stack, and the linker verifies the bound. The
// stat family, getcwd and getrandom are deliberately NOT nosplit: nothing
// invokes them between fork and exec. Their Apple stat buffers would blow the
// budget.
//
//go:nosplit
func syscall6SlowDarwin(num, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2, errno uintptr) {
	switch num {
	case SYS_GETPID:
		return darwinCallNoError(darwinFns.Getpid)
	case sysGETPPID:
		return darwinCallNoError(darwinFns.Getppid)
	case sysGETUID:
		return darwinCallNoError(darwinFns.Getuid)
	case sysGETEUID:
		return darwinCallNoError(darwinFns.Geteuid)
	case sysGETGID:
		return darwinCallNoError(darwinFns.Getgid)
	case sysGETEGID:
		return darwinCallNoError(darwinFns.Getegid)
	case SYS_GETTID:
		// No Linux-style tid exists; use pthread_self like the runtime's gettid does, so both agree.
		return darwinCallNoError(darwinFns.PthreadSelf)
	case sysUMASK:
		if darwinFns.Umask == 0 {
			return ^uintptr(0), 0, darwinENOSYS
		}
		// umask cannot fail; mode bits have identical values on Linux and Apple.
		return darwinLibcCall6(darwinFns.Umask, a1, 0, 0, 0, 0, 0), 0, 0

	case sysGETCWD:
		return darwinGetcwd(a1, a2)
	case sysMKDIRAT:
		// Argument layouts agree; mode bits are identical.
		return darwinCall(darwinFns.Mkdirat, darwinXlatDirfd(a1), a2, a3, 0, 0, 0)
	case sysUNLINKAT:
		flags := a3
		if flags&^uintptr(linuxAT_REMOVEDIR) != 0 {
			return ^uintptr(0), 0, darwinEINVAL
		}
		if flags&linuxAT_REMOVEDIR != 0 {
			flags = appleAT_REMOVEDIR
		}
		return darwinCall(darwinFns.Unlinkat, darwinXlatDirfd(a1), a2, flags, 0, 0, 0)
	case sysRENAMEAT:
		return darwinCall(darwinFns.Renameat, darwinXlatDirfd(a1), a2, darwinXlatDirfd(a3), a4, 0, 0)
	case sysRENAMEAT2:
		// Plain renames map to renameat.
		if a5 != 0 {
			return ^uintptr(0), 0, darwinEINVAL
		}
		return darwinCall(darwinFns.Renameat, darwinXlatDirfd(a1), a2, darwinXlatDirfd(a3), a4, 0, 0)
	case sysFACCESSAT:
		return darwinCall(darwinFns.Faccessat, darwinXlatDirfd(a1), a2, a3, 0, 0, 0)
	case sysCHDIR:
		return darwinCall(darwinFns.Chdir, a1, 0, 0, 0, 0, 0)
	case sysREADV:
		// struct iovec layouts are identical (base, len); fd/iov/iovcnt argument order matches. Straight passthrough.
		return darwinCall(darwinFns.Readv, a1, a2, a3, 0, 0, 0)
	case sysWRITEV:
		return darwinCall(darwinFns.Writev, a1, a2, a3, 0, 0, 0)
	case sysLSEEK:
		// Returns the new offset.
		return darwinCall(darwinFns.Lseek, a1, a2, a3, 0, 0, 0)
	case SYS_PREAD64:
		// pread(fd, buf, count, offset): fixed arity, identical layout.
		return darwinCall(darwinFns.Pread, a1, a2, a3, a4, 0, 0)
	case sysPWRITE64:
		return darwinCall(darwinFns.Pwrite, a1, a2, a3, a4, 0, 0)
	case sysREADLINKAT:
		return darwinCall(darwinFns.Readlinkat, darwinXlatDirfd(a1), a2, a3, a4, 0, 0)
	case sysLISTXATTR, sysLLISTXATTR:
		// listxattr(path, namebuf, size, options)
		return darwinCall(darwinFns.Listxattr, a1, darwinXattrBuf(a2, a3), a3, darwinXattrNofollow(num == sysLLISTXATTR), 0, 0)
	case sysGETXATTR, sysLGETXATTR:
		// getxattr(path, name, value, size, position, options)
		return darwinCall(darwinFns.Getxattr, a1, a2, darwinXattrBuf(a3, a4), a4, 0, darwinXattrNofollow(num == sysLGETXATTR))
	case sysSETXATTR, sysLSETXATTR:
		// setxattr(path, name, value, size, position, options)
		return darwinCall(darwinFns.Setxattr, a1, a2, a3, a4, 0, darwinXattrFlags(a5)|darwinXattrNofollow(num == sysLSETXATTR))
	case sysNEWFSTATAT:
		return darwinFstatat(a1, a2, a3, a4)
	case sysFSTAT:
		return darwinFstat(a1, a2)
	case sysGETDENTS64:
		return darwinGetdents64(a1, a2, a3)
	case SYS_FCNTL:
		return darwinFcntl(a1, a2, a3)
	case sysGETRANDOM:
		return darwinGetrandom(a1, a2)

	// File and metadata syscalls whose Apple entries take the same
	// arguments and give the same meaning to every value.
	case sysFSYNC:
		return darwinCall(darwinFns.Fsync, a1, 0, 0, 0, 0, 0)
	case sysFTRUNCATE:
		return darwinCall(darwinFns.Ftruncate, a1, a2, 0, 0, 0, 0)
	case sysTRUNCATE:
		return darwinCall(darwinFns.Truncate, a1, a2, 0, 0, 0, 0)
	case sysFCHMOD:
		return darwinCall(darwinFns.Fchmod, a1, a2, 0, 0, 0, 0)
	case sysFCHMODAT:
		// The Linux syscall takes no flags, so a4 is this port's own argument and only os.Root's chmod sends one.
		aflags := uintptr(0)
		if a4&^uintptr(linuxAT_SYMLINK_NOFOLLOW) != 0 {
			return ^uintptr(0), 0, darwinEINVAL
		}
		if a4&linuxAT_SYMLINK_NOFOLLOW != 0 {
			aflags = appleAT_SYMLINK_NOFOLLOW
		}
		return darwinCall(darwinFns.Fchmodat, darwinXlatDirfd(a1), a2, a3, aflags, 0, 0)
	case sysFCHOWN:
		return darwinCall(darwinFns.Fchown, a1, a2, a3, 0, 0, 0)
	case sysFCHOWNAT:
		return darwinFchownat(a1, a2, a3, a4, a5)
	case sysFCHDIR:
		return darwinCall(darwinFns.Fchdir, a1, 0, 0, 0, 0, 0)
	case sysIOCTL:
		return darwinIoctl(a1, a2, a3)
	case sysSYNC:
		return darwinSync()
	case sysFDATASYNC:
		return darwinFdatasync(a1)
	case sysGETRUSAGE:
		return darwinGetrusage(a1, a2)
	case sysGETTIMEOFDAY:
		return darwinGettimeofday(a1, a2)
	case sysFLOCK:
		return darwinCall(darwinFns.Flock, a1, a2, 0, 0, 0, 0)
	case sysMADVISE:
		return darwinMadvise(a1, a2, a3)
	case sysLINKAT:
		return darwinLinkat(a1, a2, a3, a4, a5)
	case sysSYMLINKAT:
		// symlinkat(target, newdirfd, linkpath): the target is a plain string, so only the second argument is a descriptor.
		return darwinCall(darwinFns.Symlinkat, a1, darwinXlatDirfd(a2), a3, 0, 0, 0)
	case sysMKNODAT:
		return darwinMknodat(a1, a2, a3, a4)
	case sysUTIMENSAT:
		return darwinUtimensat(a1, a2, a3, a4)
	case sysSENDFILE:
		return darwinSendfile(a1, a2, a3, a4)
	case sysSTATFS:
		return darwinStatfs(darwinFns.Statfs, a1, a2, a3)
	case sysFSTATFS:
		return darwinStatfs(darwinFns.Fstatfs, a1, a2, a3)
	case sysUNAME:
		return darwinUname(a1, a2)

	// Credentials, priority and resource limits.
	case sysCHROOT:
		return darwinCall(darwinFns.Chroot, a1, 0, 0, 0, 0, 0)
	case sysSETUID:
		return darwinCall(darwinFns.Setuid, a1, 0, 0, 0, 0, 0)
	case sysSETGID:
		return darwinCall(darwinFns.Setgid, a1, 0, 0, 0, 0, 0)
	case sysSETREUID:
		return darwinCall(darwinFns.Setreuid, a1, a2, 0, 0, 0, 0)
	case sysSETREGID:
		return darwinCall(darwinFns.Setregid, a1, a2, 0, 0, 0, 0)
	case sysGETPGID:
		return darwinCall(darwinFns.Getpgid, a1, 0, 0, 0, 0, 0)
	case sysGETSID:
		return darwinCall(darwinFns.Getsid, a1, 0, 0, 0, 0, 0)
	case sysFALLOCATE:
		return darwinFallocate(a1, a2, a3, a4)
	case sysPREADV:
		// The fourth argument is the whole offset on a 64-bit Linux.
		return darwinCall(darwinFns.Preadv, a1, a2, a3, a4, 0, 0)
	case sysPWRITEV:
		return darwinCall(darwinFns.Pwritev, a1, a2, a3, a4, 0, 0)
	case sysMINCORE:
		return darwinCall(darwinFns.Mincore, a1, a2, a3, 0, 0, 0)
	case sysMLOCK:
		return darwinCall(darwinFns.Mlock, a1, a2, 0, 0, 0, 0)
	case sysMUNLOCK:
		return darwinCall(darwinFns.Munlock, a1, a2, 0, 0, 0, 0)
	case sysMSYNC:
		flags, ok := DarwinMsyncFlags(a3)
		if !ok {
			return ^uintptr(0), 0, darwinEINVAL
		}
		return darwinCall(darwinFns.Msync, a1, a2, flags, 0, 0, 0)
	case sysGETGROUPS:
		// gid_t is a 32-bit unsigned integer on both systems.
		return darwinCall(darwinFns.Getgroups, a1, a2, 0, 0, 0, 0)
	case sysSETGROUPS:
		return darwinCall(darwinFns.Setgroups, a1, a2, 0, 0, 0, 0)
	case sysGETPRIORITY:
		return darwinGetpriority(a1, a2)
	case sysSETPRIORITY:
		return darwinCall(darwinFns.Setpriority, a1, a2, a3, 0, 0, 0)
	case sysPRLIMIT64:
		return darwinPrlimit(a1, a2, a3, a4)

	case sysSOCKET:
		return darwinSocket(a1, a2, a3)
	case sysSOCKETPAIR:
		return darwinSocketpair(a1, a2, a3, a4)
	case sysBIND:
		return darwinBindConnect(darwinFns.Bind, a1, a2, a3)
	case sysCONNECT:
		return darwinBindConnect(darwinFns.Connect, a1, a2, a3)
	case sysLISTEN:
		return darwinCall(darwinFns.Listen, a1, a2, 0, 0, 0, 0)
	case sysACCEPT:
		return darwinAccept4(a1, a2, a3, 0)
	case sysACCEPT4:
		return darwinAccept4(a1, a2, a3, a4)
	case sysGETSOCKNAME:
		return darwinSockname(darwinFns.Getsockname, a1, a2, a3)
	case sysGETPEERNAME:
		return darwinSockname(darwinFns.Getpeername, a1, a2, a3)
	case sysSENDTO:
		return darwinSendto(a1, a2, a3, a4, a5, a6)
	case sysRECVFROM:
		return darwinRecvfrom(a1, a2, a3, a4, a5, a6)
	case sysSENDMSG:
		return darwinSendmsg(a1, a2, a3)
	case sysRECVMSG:
		return darwinRecvmsg(a1, a2, a3)
	case sysSETSOCKOPT:
		return darwinSetsockopt(a1, a2, a3, a4, a5)
	case sysGETSOCKOPT:
		return darwinGetsockopt(a1, a2, a3, a4, a5)
	case sysSHUTDOWN:
		return darwinCall(darwinFns.Shutdown, a1, a2, 0, 0, 0, 0)

	case sysPIPE2:
		return darwinPipe2(a1, a2)
	case sysDUP:
		// dup(2) proper: Apple's dup is a plain fixed-arg libc entry with identical semantics (lowest free fd, CLOEXEC clear). Who needs it.
		return darwinCall(darwinFns.Dup, a1, 0, 0, 0, 0, 0)
	case sysDUP3:
		return darwinDup3(a1, a2, a3)
	case sysSETSID:
		return darwinCall(darwinFns.Setsid, 0, 0, 0, 0, 0, 0)
	case sysSETPGID:
		return darwinCall(darwinFns.Setpgid, a1, a2, 0, 0, 0, 0)
	case sysEXECVE:
		// argv/envp are NULL-terminated pointer arrays on both systems. Success does not return.
		return darwinCall(darwinFns.Execve, a1, a2, a3, 0, 0, 0)
	case sysWAIT4:
		return darwinWait4(a1, a2, a3, a4)
	case sysWAITID:
		return darwinWaitid(a1, a2, a3, a4, a5)
	case sysKILL:
		return darwinKill(a1, a2)
	}
	if r1, r2, errno, served := darwinXsysCall(num, a1, a2, a3, a4, a5, a6); served {
		return r1, r2, errno
	}
	if r1, r2, errno, served := darwinEmulatedCall(num, a1, a2, a3, a4, a5); served {
		return r1, r2, errno
	}
	// Not emulated. Return ENOSYS so the failure is visible rather than pretending the call succeeded.
	return ^uintptr(0), 0, darwinENOSYS
}

// Linux madvise advice values that differ from Apple's.
const (
	linuxMADV_FREE = 8
	appleMADV_FREE = 5
)

// darwinMadvise runs madvise with the advice in Apple's numbering. Advice
// Apple has no counterpart for is refused with EINVAL, which is what Linux
// answers for advice it does not know.
//
//go:nosplit
func darwinMadvise(addr, length, advice uintptr) (r1, r2, errno uintptr) {
	switch {
	case advice <= 4:
	case advice == linuxMADV_FREE:
		advice = appleMADV_FREE
	default:
		return ^uintptr(0), 0, darwinEINVAL
	}
	return darwinCall(darwinFns.Madvise, addr, length, advice, 0, 0, 0)
}

// darwinGetcwd emulates the Linux getcwd syscall, which returns the
// number of bytes written including the trailing NUL, on top of Apple's
// libc getcwd. This returns the buffer pointer or NULL.
//
//go:nosplit
func darwinGetcwd(buf, size uintptr) (r1, r2, errno uintptr) {
	if darwinFns.Getcwd == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	if buf == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	r := darwinLibcCall6(darwinFns.Getcwd, buf, size, 0, 0, 0, 0)
	if r == 0 {
		return ^uintptr(0), 0, darwinErrno()
	}
	n := uintptr(0)
	for n < size && *(*byte)(unsafe.Pointer(buf + n)) != 0 {
		n++
	}
	if n >= size {
		return ^uintptr(0), 0, darwinEINVAL // no NUL: shouldn't happen
	}
	return n + 1, 0, 0
}

// darwinStatConvert fills a Go (Linux-layout) Stat_t from an Apple stat.
// File type and permission bits share the same encoding on both systems,
// so Mode passes through. Dev/Rdev keep Apple's device encoding; nothing
// in the standard library depends on the major/minor split.
//
//go:nosplit
func darwinStatConvert(dst *linuxStat, src *appleStat) {
	*dst = linuxStat{}
	dst.Dev = uint64(uint32(src.Dev))
	dst.Ino = src.Ino
	dst.Nlink = uint32(src.Nlink)
	dst.Mode = uint32(src.Mode)
	dst.Uid = src.Uid
	dst.Gid = src.Gid
	dst.Rdev = uint64(uint32(src.Rdev))
	dst.Size = src.Size
	dst.Blksize = src.Blksize
	dst.Blocks = src.Blocks
	dst.Atim = linuxTimespec(src.Atim)
	dst.Mtim = linuxTimespec(src.Mtim)
	dst.Ctim = linuxTimespec(src.Ctim)
}

//go:nosplit
func darwinFstatat(dirfd, path, statbuf, flags uintptr) (r1, r2, errno uintptr) {
	if statbuf == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	var ast appleStat
	if flags&linuxAT_EMPTY_PATH != 0 && (path == 0 || *(*byte)(unsafe.Pointer(path)) == 0) {
		// fstatat(fd, "", AT_EMPTY_PATH) means fstat(fd) on Linux;
		// Apple has no AT_EMPTY_PATH, so call fstat directly.
		if darwinFns.Fstat == 0 {
			return ^uintptr(0), 0, darwinENOSYS
		}
		r := darwinLibcCall6(darwinFns.Fstat, dirfd, uintptr(unsafe.Pointer(&ast)), 0, 0, 0, 0)
		if int64(r) == -1 {
			return ^uintptr(0), 0, darwinErrno()
		}
		darwinStatConvert((*linuxStat)(unsafe.Pointer(statbuf)), &ast)
		return 0, 0, 0
	}
	if flags&^uintptr(linuxAT_SYMLINK_NOFOLLOW|linuxAT_EMPTY_PATH) != 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	aflags := uintptr(0)
	if flags&linuxAT_SYMLINK_NOFOLLOW != 0 {
		aflags |= appleAT_SYMLINK_NOFOLLOW
	}
	if darwinFns.Fstatat == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	r := darwinLibcCall6(darwinFns.Fstatat, darwinXlatDirfd(dirfd), path, uintptr(unsafe.Pointer(&ast)), aflags, 0, 0)
	if int64(r) == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	darwinStatConvert((*linuxStat)(unsafe.Pointer(statbuf)), &ast)
	return 0, 0, 0
}

//go:nosplit
func darwinFstat(fd, statbuf uintptr) (r1, r2, errno uintptr) {
	if darwinFns.Fstat == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	if statbuf == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	var ast appleStat
	r := darwinLibcCall6(darwinFns.Fstat, fd, uintptr(unsafe.Pointer(&ast)), 0, 0, 0, 0)
	if int64(r) == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	darwinStatConvert((*linuxStat)(unsafe.Pointer(statbuf)), &ast)
	return 0, 0, 0
}

// Dirent header sizes for the getdents64 emulation, the fixed fields before
// d_name: Apple multiple d_ino u64, d_seekoff u64.
const (
	appleDirentHdrLen = 21
	linuxDirentHdrLen = 19
)

// darwinGetdents64 emulates the Linux getdents64 syscall with Apple's
// __getdirentries64, the raw fd-offset directory read behind libc
// readdir. Apple fills the caller's buffer with Apple-layout records,
// which are rewritten IN PLACE into Linux dirent64 records. That is
// safe front to back: for any name length the Linux record is never
// longer than the Apple one. The write cursor never passes the read
// cursor and no record can be truncated. Quirk: at bufsize >= 1024 the
// kernel reserves the FINAL a few bytes for a flags word and fills at
// most bufsize-4. Returning slightly fewer bytes per call than Linux
// is fine, since that word lands beyond the returned length.
//
//go:nosplit
func darwinGetdents64(fd, buf, count uintptr) (r1, r2, errno uintptr) {
	if darwinFns.Getdirentries == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	if buf == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	// The kernel writes the resulting directory offset here.
	var basep int64
	r := darwinLibcCall6(darwinFns.Getdirentries, fd, buf, count,
		uintptr(unsafe.Pointer(&basep)), 0, 0)
	if int64(r) < 0 {
		return ^uintptr(0), 0, darwinErrno()
	}
	n := r
	if n > count {
		return ^uintptr(0), 0, darwinEIO
	}
	var src, dst uintptr
	for src+appleDirentHdrLen <= n {
		ino := *(*uint64)(unsafe.Pointer(buf + src))
		seekoff := *(*uint64)(unsafe.Pointer(buf + src + 8))
		areclen := uintptr(*(*uint16)(unsafe.Pointer(buf + src + 16)))
		namlen := uintptr(*(*uint16)(unsafe.Pointer(buf + src + 18)))
		typ := *(*byte)(unsafe.Pointer(buf + src + 20))
		if areclen < appleDirentHdrLen || src+areclen > n ||
			namlen > areclen-appleDirentHdrLen {
			// Malformed record: refuse to guess at the rest.
			return ^uintptr(0), 0, darwinEIO
		}
		lreclen := (linuxDirentHdrLen + namlen + 1 + 7) &^ 7
		if dst+lreclen > src+areclen {
			// Unreachable with kernel-packed (8-aligned) records; kept so a pathological record cannot overrun unread input.
			return ^uintptr(0), 0, darwinEIO
		}
		*(*uint64)(unsafe.Pointer(buf + dst)) = ino
		*(*uint64)(unsafe.Pointer(buf + dst + 8)) = seekoff
		*(*uint16)(unsafe.Pointer(buf + dst + 16)) = uint16(lreclen)
		*(*byte)(unsafe.Pointer(buf + dst + 18)) = typ
		for i := uintptr(0); i < namlen; i++ {
			*(*byte)(unsafe.Pointer(buf + dst + linuxDirentHdrLen + i)) =
				*(*byte)(unsafe.Pointer(buf + src + appleDirentHdrLen + i))
		}
		// Callers find the name end by NUL scan (Linux d_namlen does not exist); the +1 in lreclen guarantees room.
		*(*byte)(unsafe.Pointer(buf + dst + linuxDirentHdrLen + namlen)) = 0
		src += areclen
		dst += lreclen
	}
	return dst, 0, 0
}

const (
	fcntlF_DUPFD = 0
	fcntlF_GETFD = 1
	fcntlF_SETFD = 2
	fcntlF_GETFL = 3
	fcntlF_SETFL = 4

	linuxF_DUPFD_CLOEXEC = 1030
	appleF_DUPFD_CLOEXEC = 67

	// Record locks.
	linuxF_GETLK  = 5
	linuxF_SETLK  = 6
	linuxF_SETLKW = 7
	appleF_GETLK  = 7
	appleF_SETLK  = 8
	appleF_SETLKW = 9

	// F_GETPATH resolves an fd to its path.
	appleF_GETPATH  = 50
	appleMAXPATHLEN = 1024

	linuxO_NONBLOCK = 0x800
	appleO_NONBLOCK = 0x4
	linuxO_APPEND   = 0x400
	appleO_APPEND   = 0x8
)

//go:nosplit
func darwinFcntl(fd, cmd, arg uintptr) (r1, r2, errno uintptr) {
	if darwinFns.Fcntl == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	switch cmd {
	case fcntlF_DUPFD, fcntlF_GETFD, fcntlF_SETFD:
	case fcntlF_GETFL:
		r1, r2, errno = darwinCallVariadic1(darwinFns.Fcntl, fd, cmd, 0)
		if errno == 0 {
			// Translate returned status flags Apple -> Linux.
			out := r1 & 3 // access mode bits agree
			if r1&appleO_NONBLOCK != 0 {
				out |= linuxO_NONBLOCK
			}
			if r1&appleO_APPEND != 0 {
				out |= linuxO_APPEND
			}
			r1 = out
		}
		return r1, r2, errno
	case fcntlF_SETFL:
		aarg := arg & 3
		if arg&linuxO_NONBLOCK != 0 {
			aarg |= appleO_NONBLOCK
		}
		if arg&linuxO_APPEND != 0 {
			aarg |= appleO_APPEND
		}
		arg = aarg
	case linuxF_DUPFD_CLOEXEC:
		cmd = appleF_DUPFD_CLOEXEC
	case appleF_GETPATH:
		// Passed through as-is: arg is the caller's MAXPATHLEN buffer,
		// which Apple fills with a NUL-terminated path.
		if arg == 0 {
			return ^uintptr(0), 0, darwinEFAULT
		}
	case linuxF_GETLK, linuxF_SETLK, linuxF_SETLKW:
		return darwinFcntlLock(fd, cmd+appleF_GETLK-linuxF_GETLK, arg)
	default:
		// Locking, owner and lease commands have incompatible argument structures; refuse rather than corrupt.
		return ^uintptr(0), 0, darwinENOSYS
	}
	// fcntl is variadic: arg MUST travel on the stack on arm64-apple.
	return darwinCallVariadic1(darwinFns.Fcntl, fd, cmd, arg)
}

// darwinFcntlLock runs a record-lock command, cmd already in Apple's
// numbering. arg is the caller's LinuxFlock; Apple is handed a DarwinFlock
// built from it, and F_GETLK's answer is written back in Linux's shape.
//
//go:nosplit
func darwinFcntlLock(fd, cmd, arg uintptr) (r1, r2, errno uintptr) {
	if arg == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	lk := (*LinuxFlock)(unsafe.Pointer(arg))
	t, ok := DarwinLockType(lk.Type)
	if !ok {
		return ^uintptr(0), 0, darwinEINVAL
	}
	af := DarwinFlock{Start: lk.Start, Len: lk.Len, Pid: lk.Pid, Type: t, Whence: lk.Whence}
	r1, r2, errno = darwinCallVariadic1(darwinFns.Fcntl, fd, cmd, uintptr(unsafe.Pointer(&af)))
	if errno != 0 || cmd != appleF_GETLK {
		return r1, r2, errno
	}
	t, ok = LinuxLockType(af.Type)
	if !ok {
		return ^uintptr(0), 0, darwinEINVAL
	}
	lk.Type = t
	lk.Whence = af.Whence
	lk.Start = af.Start
	lk.Len = af.Len
	lk.Pid = af.Pid
	return r1, r2, errno
}

// darwinGetrandom emulates getrandom(2) with the Syslib's getentropy,
// which is limited to many bytes per call and never blocks (the flags
// argument is therefore ignored). getentropy is sysret-wrapped by the
// loader: it returns -errno (Apple numbering) on failure.
//
//go:nosplit
func darwinGetrandom(buf, n uintptr) (r1, r2, errno uintptr) {
	if darwinFns.Getentropy == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	var off uintptr
	for off < n {
		chunk := n - off
		if chunk > 256 {
			chunk = 256
		}
		r := int64(darwinLibcCall6(darwinFns.Getentropy, buf+off, chunk, 0, 0, 0, 0))
		if r < 0 {
			return ^uintptr(0), 0, xlatErrnoDarwin(uintptr(-r))
		}
		off += chunk
	}
	return n, 0, 0
}
