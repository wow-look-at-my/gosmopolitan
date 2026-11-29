// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// _SYSLIB_MIN_VERSION is the oldest Syslib this runtime accepts.

package runtime

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

// Host OS constants (passed in X3 by APE loader)
const (
	_HOSTLINUX   = 0
	_HOSTMETAL   = 1
	_HOSTWINDOWS = 2
	_HOSTXNU     = 8
	_HOSTFREEBSD = 9
	_HOSTOPENBSD = 10
	_HOSTNETBSD  = 11
)

// Syslib magic and version must match ape-m1.c
const (
	_SYSLIB_MAGIC   = 's' | 'l'<<8 | 'i'<<16 | 'b'<<24
	_SYSLIB_VERSION = 10

	// _SYSLIB_MIN_VERSION is the oldest Syslib this runtime accepts.
	_SYSLIB_MIN_VERSION = 8
)

// syslib holds pointers to Apple APIs provided by the APE loader.
// This structure must match the Syslib struct in ape/ape-m1.c.
// Only used on macOS ARM64.
type syslib struct {
	magic   int32
	version int32
	// Function pointers to Apple APIs
	fork                                   uintptr // long (*fork)(void)
	pipe                                   uintptr
	clock_gettime                          uintptr // long (*clock_gettime)(int, struct timespec *)
	nanosleep                              uintptr // long (*nanosleep)(const struct timespec *, struct timespec *)
	mmap                                   uintptr // long (*mmap)(void *, size_t, int, int, int, off_t)
	pthread_jit_write_protect_supported_np uintptr
	pthread_jit_write_protect_np           uintptr
	sys_icache_invalidate                  uintptr
	pthread_create                         uintptr
	pthread_exit                           uintptr
	pthread_kill                           uintptr
	pthread_sigmask                        uintptr
	pthread_setname_np                     uintptr
	dispatch_semaphore_create              uintptr
	dispatch_semaphore_signal              uintptr
	dispatch_semaphore_wait                uintptr
	dispatch_walltime                      uintptr
	// v2
	pthread_self              uintptr
	dispatch_release          uintptr
	raise                     uintptr
	pthread_join              uintptr
	pthread_yield_np          uintptr
	pthread_stack_min         int32
	sizeof_pthread_attr_t     int32
	pthread_attr_init         uintptr
	pthread_attr_destroy      uintptr
	pthread_attr_setstacksize uintptr
	pthread_attr_setguardsize uintptr
	// v4
	exit      uintptr
	close     uintptr
	munmap    uintptr
	openat    uintptr
	write     uintptr
	read      uintptr
	sigaction uintptr
	pselect   uintptr
	mprotect  uintptr
	// v5
	sigaltstack uintptr
	getentropy  uintptr
	sem_open    uintptr
	sem_unlink  uintptr
	sem_close   uintptr
	sem_post    uintptr
	sem_wait    uintptr
	sem_trywait uintptr
	getrlimit   uintptr
	setrlimit   uintptr
	// v6
	dlopen  uintptr
	dlsym   uintptr
	dlclose uintptr
	dlerror uintptr
	// v9
	pthread_cpu_number_np uintptr
	// v10
	sysctl          uintptr
	sysctlbyname    uintptr
	sysctlnametomib uintptr
}

//go:linkname __syslib
var __syslib *syslib

//go:linkname __hostos
var __hostos int32

// isdarwin returns true if running on macOS
//
//go:nosplit
func isdarwin() bool {
	return __hostos == _HOSTXNU
}

//go:nosplit
func cputicks() int64 {
	// nanotime() is a poor approximation of CPU ticks that is enough for the profiler.
	return nanotime()
}

//go:nosplit
//go:noescape
func libcCall(fn, arg unsafe.Pointer) int64

//go:linkname cosmoLibcCall6
//go:nosplit
//go:noescape
func cosmoLibcCall6(fn, a1, a2, a3, a4, a5, a6 uintptr) uintptr

//go:linkname cosmoLibcCallVariadic1
//go:nosplit
//go:noescape
func cosmoLibcCallVariadic1(fn, a1, a2, v1 uintptr) uintptr

//go:linkname cosmoLibcCallVariadic3
//go:nosplit
//go:noescape
func cosmoLibcCallVariadic3(fn, a1, a2, a3, v1 uintptr) uintptr

//go:linkname cosmo_xlat_errno_r0
func cosmo_xlat_errno_r0()

//go:linkname cosmo_xlat_oflags_r2
func cosmo_xlat_oflags_r2()

// cosmoCTP loads libcosmo's thread pointer into R28 before a call into C (rt0_cosmo_arm64.s).
func cosmoCTP()

const _RTLD_DEFAULT = ^uintptr(1)

// cosmoDlsym resolves a symbol from the host's libSystem via the Syslib's
// dlsym (available since Syslib v6,; the loader embedded in our binaries is
// v10).
func cosmoDlsym(name *byte) uintptr {
	lib := __syslib
	if lib == nil || lib.version < 6 || lib.dlsym == 0 {
		return 0
	}
	return cosmoLibcCall6(lib.dlsym, _RTLD_DEFAULT, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0)
}

// cosmoDarwinGetpidFn is the address of Apple libc getpid.
var cosmoDarwinGetpidFn uintptr

var (
	dlsymNameGetpid     = []byte("getpid\x00")
	dlsymNameGetppid    = []byte("getppid\x00")
	dlsymNameGetuid     = []byte("getuid\x00")
	dlsymNameGeteuid    = []byte("geteuid\x00")
	dlsymNameGetgid     = []byte("getgid\x00")
	dlsymNameGetegid    = []byte("getegid\x00")
	dlsymNameUmask      = []byte("umask\x00")
	dlsymNameFcntl      = []byte("fcntl\x00")
	dlsymNameDup        = []byte("dup\x00")
	dlsymNameMkdirat    = []byte("mkdirat\x00")
	dlsymNameUnlinkat   = []byte("unlinkat\x00")
	dlsymNameRenameat   = []byte("renameat\x00")
	dlsymNameFstatat    = []byte("fstatat\x00")
	dlsymNameFstat      = []byte("fstat\x00")
	dlsymNameGetcwd     = []byte("getcwd\x00")
	dlsymNameChdir      = []byte("chdir\x00")
	dlsymNameFaccessat  = []byte("faccessat\x00")
	dlsymNameReadlinkat = []byte("readlinkat\x00")
	dlsymNameListxattr  = []byte("listxattr\x00")
	dlsymNameGetxattr   = []byte("getxattr\x00")
	dlsymNameSetxattr   = []byte("setxattr\x00")
	dlsymNameReadv      = []byte("readv\x00")
	dlsymNameWritev     = []byte("writev\x00")
	dlsymNamePread      = []byte("pread\x00")
	dlsymNamePwrite     = []byte("pwrite\x00")
	dlsymNameLseek      = []byte("lseek\x00")
	// Apple's raw directory-read syscall wrapper (what readdir uses internally).
	dlsymNameGetdirentries = []byte("__getdirentries64\x00")
	dlsymNameError         = []byte("__error\x00")
	dlsymNameKqueue        = []byte("kqueue\x00")
	dlsymNameKevent        = []byte("kevent\x00")
	dlsymNameSetitimer     = []byte("setitimer\x00")

	dlsymNameSocket      = []byte("socket\x00")
	dlsymNameSocketpair  = []byte("socketpair\x00")
	dlsymNameBind        = []byte("bind\x00")
	dlsymNameListen      = []byte("listen\x00")
	dlsymNameAccept      = []byte("accept\x00")
	dlsymNameConnect     = []byte("connect\x00")
	dlsymNameGetsockname = []byte("getsockname\x00")
	dlsymNameGetpeername = []byte("getpeername\x00")
	dlsymNameSendto      = []byte("sendto\x00")
	dlsymNameRecvfrom    = []byte("recvfrom\x00")
	dlsymNameSendmsg     = []byte("sendmsg\x00")
	dlsymNameRecvmsg     = []byte("recvmsg\x00")
	dlsymNameSetsockopt  = []byte("setsockopt\x00")
	dlsymNameGetsockopt  = []byte("getsockopt\x00")
	dlsymNameShutdown    = []byte("shutdown\x00")

	dlsymNamePipe    = []byte("pipe\x00")
	dlsymNameDup2    = []byte("dup2\x00")
	dlsymNameSetsid  = []byte("setsid\x00")
	dlsymNameSetpgid = []byte("setpgid\x00")
	dlsymNameExecve  = []byte("execve\x00")
	dlsymNameWait4   = []byte("wait4\x00")
	dlsymNameWaitid  = []byte("waitid\x00")
	dlsymNameKill    = []byte("kill\x00")

	// File and metadata layer. arm64 has only the 64-bit-inode ABI.
	dlsymNameFsync       = []byte("fsync\x00")
	dlsymNameFtruncate   = []byte("ftruncate\x00")
	dlsymNameTruncate    = []byte("truncate\x00")
	dlsymNameFchmod      = []byte("fchmod\x00")
	dlsymNameFchmodat    = []byte("fchmodat\x00")
	dlsymNameFchown      = []byte("fchown\x00")
	dlsymNameFchownat    = []byte("fchownat\x00")
	dlsymNameFchdir      = []byte("fchdir\x00")
	dlsymNameLinkat      = []byte("linkat\x00")
	dlsymNameSymlinkat   = []byte("symlinkat\x00")
	dlsymNameMknod       = []byte("mknod\x00")
	dlsymNameUtimensat   = []byte("utimensat\x00")
	dlsymNameFlock       = []byte("flock\x00")
	dlsymNameFdatasync   = []byte("fdatasync\x00")
	dlsymNameSync        = []byte("sync\x00")
	dlsymNameIoctl       = []byte("ioctl\x00")
	dlsymNameTcflush     = []byte("tcflush\x00")
	dlsymNameTcdrain     = []byte("tcdrain\x00")
	dlsymNameTcsendbreak = []byte("tcsendbreak\x00")
	dlsymNameTcflow      = []byte("tcflow\x00")
	dlsymNameTcgetsid    = []byte("tcgetsid\x00")
	dlsymNameGetsid      = []byte("getsid\x00")
	dlsymNamePreadv      = []byte("preadv\x00")
	dlsymNamePwritev     = []byte("pwritev\x00")
	dlsymNameMsync       = []byte("msync\x00")
	dlsymNameMlock       = []byte("mlock\x00")
	dlsymNameMunlock     = []byte("munlock\x00")
	dlsymNameMincore     = []byte("mincore\x00")
	dlsymNameMadvise     = []byte("madvise\x00")
	dlsymNameSysctl      = []byte("sysctl\x00")
	dlsymNameStatfs      = []byte("statfs\x00")
	dlsymNameSysctlName  = []byte("sysctlbyname\x00")
	dlsymNameExitNow     = []byte("_exit\x00")
	dlsymNameClockRes    = []byte("clock_getres\x00")
	dlsymNameFsetxattr   = []byte("fsetxattr\x00")
	dlsymNameFgetxattr   = []byte("fgetxattr\x00")
	dlsymNameFlistxattr  = []byte("flistxattr\x00")
	dlsymNameRmxattr     = []byte("removexattr\x00")
	dlsymNameFrmxattr    = []byte("fremovexattr\x00")
	dlsymNameGetitimer   = []byte("getitimer\x00")
	dlsymNameTimes       = []byte("times\x00")
	dlsymNameNanosleep   = []byte("nanosleep\x00")
	dlsymNameClockGet    = []byte("clock_gettime\x00")
	dlsymNameSigmask     = []byte("pthread_sigmask\x00")
	dlsymNameShmget      = []byte("shmget\x00")
	dlsymNameShmat       = []byte("shmat\x00")
	dlsymNameShmdt       = []byte("shmdt\x00")
	dlsymNameShmctl      = []byte("shmctl\x00")
	dlsymNameSethostname = []byte("sethostname\x00")
	dlsymNameSetdomain   = []byte("setdomainname\x00")
	dlsymNameSettime     = []byte("settimeofday\x00")
	dlsymNameClockSet    = []byte("clock_settime\x00")
	dlsymNameProcInfo    = []byte("proc_pidinfo\x00")
	dlsymNameThreadKill  = []byte("pthread_kill\x00")
	dlsymNameSetname     = []byte("pthread_setname_np\x00")
	dlsymNameGetname     = []byte("pthread_getname_np\x00")
	dlsymNameYield       = []byte("sched_yield\x00")
	dlsymNameSigpending  = []byte("sigpending\x00")
	dlsymNamePrioMax     = []byte("sched_get_priority_max\x00")
	dlsymNamePrioMin     = []byte("sched_get_priority_min\x00")
	dlsymNameGetsched    = []byte("pthread_getschedparam\x00")
	dlsymNameSetsched    = []byte("pthread_setschedparam\x00")
	dlsymNameCPUNumber   = []byte("pthread_cpu_number_np\x00")
	dlsymNameSeteuid     = []byte("seteuid\x00")
	dlsymNameSetegid     = []byte("setegid\x00")
	dlsymNameAcct        = []byte("acct\x00")
	dlsymNameUnmount     = []byte("unmount\x00")
	dlsymNameSigsuspend  = []byte("sigsuspend\x00")
	dlsymNameMsgget      = []byte("msgget\x00")
	dlsymNameMsgsnd      = []byte("msgsnd\x00")
	dlsymNameMsgrcv      = []byte("msgrcv\x00")
	dlsymNameMsgctl      = []byte("msgctl\x00")
	dlsymNameSemget      = []byte("semget\x00")
	dlsymNameSemop       = []byte("semop\x00")
	dlsymNameSemctl      = []byte("semctl\x00")
	dlsymNameUlockWait   = []byte("__ulock_wait\x00")
	dlsymNameUlockWake   = []byte("__ulock_wake\x00")
	dlsymNameFstatfs     = []byte("fstatfs\x00")
	dlsymNameSendfile    = []byte("sendfile\x00")

	dlsymNameChroot       = []byte("chroot\x00")
	dlsymNameSetuid       = []byte("setuid\x00")
	dlsymNameSetgid       = []byte("setgid\x00")
	dlsymNameSetreuid     = []byte("setreuid\x00")
	dlsymNameSetregid     = []byte("setregid\x00")
	dlsymNameGetpgid      = []byte("getpgid\x00")
	dlsymNameGetgroups    = []byte("getgroups\x00")
	dlsymNameSetgroups    = []byte("setgroups\x00")
	dlsymNameGetpriority  = []byte("getpriority\x00")
	dlsymNameSetpriority  = []byte("setpriority\x00")
	dlsymNameGetrlimit    = []byte("getrlimit\x00")
	dlsymNameSetrlimit    = []byte("setrlimit\x00")
	dlsymNameUname        = []byte("uname\x00")
	dlsymNameClockNsec    = []byte("clock_gettime_nsec_np\x00")
	dlsymNameGetrusage    = []byte("getrusage\x00")
	dlsymNameGettimeofday = []byte("gettimeofday\x00")
)

// cosmoDarwinKqueueFn and cosmoDarwinKeventFn are Apple libc kqueue(2) and
// kevent(2), resolved at startup.
var (
	cosmoDarwinKqueueFn uintptr
	cosmoDarwinKeventFn uintptr
)

// cosmoDarwinSetitimerFn is Apple libc setitimer(2), resolved at startup.
var cosmoDarwinSetitimerFn uintptr

// cosmoDarwinErrorFn is Apple's __error(), the address-of-errno function.
var cosmoDarwinErrorFn uintptr

// cosmoDarwinFcntlFn is Apple libc fcntl, resolved at startup; used by the runtime's own fcntl on darwin.
var cosmoDarwinFcntlFn uintptr

// cosmoDarwinClockNsecFn is Apple's clock_gettime_nsec_np, resolved at startup and read by nanotime1's darwin branch.
var cosmoDarwinClockNsecFn uintptr

// cosmoDarwinMincoreFn is Apple libc mincore.
var cosmoDarwinMincoreFn uintptr

// cosmoDarwinMadviseFn is Apple libc madvise.
var cosmoDarwinMadviseFn uintptr

// cosmoDarwinKillFn is Apple libc kill, resolved at startup and read by darwinRaiseproc.
var cosmoDarwinKillFn uintptr

// cosmoDarwinSysctlFn is Apple libc sysctl, the MIB-ARRAY form, resolved at startup.
var cosmoDarwinSysctlFn uintptr

// cosmoDarwinSysctlCall calls Apple's sysctl(3) with a numeric MIB. Plain
// integer arguments, so the ordinary call works: sysctl is not variadic.
func cosmoDarwinSysctlCall(mib *uint32, miblen uint32, old unsafe.Pointer, oldlen *uintptr, newp unsafe.Pointer, newlen uintptr) int32 {
	if cosmoDarwinSysctlFn == 0 {
		return -1
	}
	return int32(cosmoLibcCall6(cosmoDarwinSysctlFn,
		uintptr(unsafe.Pointer(mib)), uintptr(miblen),
		uintptr(old), uintptr(unsafe.Pointer(oldlen)),
		uintptr(newp), newlen))
}

// osArchInit resolves darwin host functions at startup and hands them to
// the cosmo syscall package's darwin emulation. It runs from osinit, on
// the system stack, before any user code and before the first fork, so
// dlsym (which may take dyld locks) is safe here.
func osArchInit() {
	if !isdarwin() {
		return
	}
	cosmoCheckSyslib()
	// On XNU, Ms park on pthread primitives exactly like GOOS=darwin, so sigsend must use the pipe-based sigNote instead of notewakeup.
	sigNoteUsed = true
	cosmoSemaInit()
	cosmoDarwinGetpidFn = cosmoDlsym(&dlsymNameGetpid[0])
	cosmoDarwinFcntlFn = cosmoDlsym(&dlsymNameFcntl[0])
	cosmoDarwinErrorFn = cosmoDlsym(&dlsymNameError[0])
	cosmoDarwinKqueueFn = cosmoDlsym(&dlsymNameKqueue[0])
	cosmoDarwinKeventFn = cosmoDlsym(&dlsymNameKevent[0])
	cosmoDarwinSetitimerFn = cosmoDlsym(&dlsymNameSetitimer[0])
	cosmoDarwinMincoreFn = cosmoDlsym(&dlsymNameMincore[0])
	cosmoDarwinMadviseFn = cosmoDlsym(&dlsymNameMadvise[0])
	cosmoDarwinSysctlFn = cosmoDlsym(&dlsymNameSysctl[0])
	cosmoDarwinKillFn = cosmoDlsym(&dlsymNameKill[0])
	cosmoDarwinClockNsecFn = cosmoDlsym(&dlsymNameClockNsec[0])
	cosmoProcHostInit()
	cosmo.SetDarwinFns(&cosmo.DarwinFns{
		Getpid:        cosmoDarwinGetpidFn,
		Getppid:       cosmoDlsym(&dlsymNameGetppid[0]),
		Getuid:        cosmoDlsym(&dlsymNameGetuid[0]),
		Geteuid:       cosmoDlsym(&dlsymNameGeteuid[0]),
		Getgid:        cosmoDlsym(&dlsymNameGetgid[0]),
		Getegid:       cosmoDlsym(&dlsymNameGetegid[0]),
		Umask:         cosmoDlsym(&dlsymNameUmask[0]),
		Fcntl:         cosmoDarwinFcntlFn,
		Dup:           cosmoDlsym(&dlsymNameDup[0]),
		Mkdirat:       cosmoDlsym(&dlsymNameMkdirat[0]),
		Unlinkat:      cosmoDlsym(&dlsymNameUnlinkat[0]),
		Renameat:      cosmoDlsym(&dlsymNameRenameat[0]),
		Fstatat:       cosmoDlsym(&dlsymNameFstatat[0]),
		Fstat:         cosmoDlsym(&dlsymNameFstat[0]),
		Getcwd:        cosmoDlsym(&dlsymNameGetcwd[0]),
		Chdir:         cosmoDlsym(&dlsymNameChdir[0]),
		Faccessat:     cosmoDlsym(&dlsymNameFaccessat[0]),
		Readlinkat:    cosmoDlsym(&dlsymNameReadlinkat[0]),
		Listxattr:     cosmoDlsym(&dlsymNameListxattr[0]),
		Getxattr:      cosmoDlsym(&dlsymNameGetxattr[0]),
		Setxattr:      cosmoDlsym(&dlsymNameSetxattr[0]),
		Readv:         cosmoDlsym(&dlsymNameReadv[0]),
		Writev:        cosmoDlsym(&dlsymNameWritev[0]),
		Pread:         cosmoDlsym(&dlsymNamePread[0]),
		Pwrite:        cosmoDlsym(&dlsymNamePwrite[0]),
		Lseek:         cosmoDlsym(&dlsymNameLseek[0]),
		Getdirentries: cosmoDlsym(&dlsymNameGetdirentries[0]),
		Error:         cosmoDarwinErrorFn,
		Socket:        cosmoDlsym(&dlsymNameSocket[0]),
		Socketpair:    cosmoDlsym(&dlsymNameSocketpair[0]),
		Bind:          cosmoDlsym(&dlsymNameBind[0]),
		Listen:        cosmoDlsym(&dlsymNameListen[0]),
		Accept:        cosmoDlsym(&dlsymNameAccept[0]),
		Connect:       cosmoDlsym(&dlsymNameConnect[0]),
		Getsockname:   cosmoDlsym(&dlsymNameGetsockname[0]),
		Getpeername:   cosmoDlsym(&dlsymNameGetpeername[0]),
		Sendto:        cosmoDlsym(&dlsymNameSendto[0]),
		Recvfrom:      cosmoDlsym(&dlsymNameRecvfrom[0]),
		Sendmsg:       cosmoDlsym(&dlsymNameSendmsg[0]),
		Recvmsg:       cosmoDlsym(&dlsymNameRecvmsg[0]),
		Setsockopt:    cosmoDlsym(&dlsymNameSetsockopt[0]),
		Getsockopt:    cosmoDlsym(&dlsymNameGetsockopt[0]),
		Shutdown:      cosmoDlsym(&dlsymNameShutdown[0]),
		Pipe:          cosmoDlsym(&dlsymNamePipe[0]),
		Dup2:          cosmoDlsym(&dlsymNameDup2[0]),
		Setsid:        cosmoDlsym(&dlsymNameSetsid[0]),
		Setpgid:       cosmoDlsym(&dlsymNameSetpgid[0]),
		Execve:        cosmoDlsym(&dlsymNameExecve[0]),
		Wait4:         cosmoDlsym(&dlsymNameWait4[0]),
		Waitid:        cosmoDlsym(&dlsymNameWaitid[0]),
		Kill:          cosmoDlsym(&dlsymNameKill[0]),

		Fsync:       cosmoDlsym(&dlsymNameFsync[0]),
		Ftruncate:   cosmoDlsym(&dlsymNameFtruncate[0]),
		Truncate:    cosmoDlsym(&dlsymNameTruncate[0]),
		Fchmod:      cosmoDlsym(&dlsymNameFchmod[0]),
		Fchmodat:    cosmoDlsym(&dlsymNameFchmodat[0]),
		Fchown:      cosmoDlsym(&dlsymNameFchown[0]),
		Fchownat:    cosmoDlsym(&dlsymNameFchownat[0]),
		Fchdir:      cosmoDlsym(&dlsymNameFchdir[0]),
		Linkat:      cosmoDlsym(&dlsymNameLinkat[0]),
		Symlinkat:   cosmoDlsym(&dlsymNameSymlinkat[0]),
		Mknod:       cosmoDlsym(&dlsymNameMknod[0]),
		Utimensat:   cosmoDlsym(&dlsymNameUtimensat[0]),
		Flock:       cosmoDlsym(&dlsymNameFlock[0]),
		Madvise:     cosmoDlsym(&dlsymNameMadvise[0]),
		Fdatasync:   cosmoDlsym(&dlsymNameFdatasync[0]),
		Sync:        cosmoDlsym(&dlsymNameSync[0]),
		Ioctl:       cosmoDlsym(&dlsymNameIoctl[0]),
		Tcflush:     cosmoDlsym(&dlsymNameTcflush[0]),
		Tcdrain:     cosmoDlsym(&dlsymNameTcdrain[0]),
		Tcsendbreak: cosmoDlsym(&dlsymNameTcsendbreak[0]),
		Tcflow:      cosmoDlsym(&dlsymNameTcflow[0]),
		Tcgetsid:    cosmoDlsym(&dlsymNameTcgetsid[0]),
		Getsid:      cosmoDlsym(&dlsymNameGetsid[0]),
		Preadv:      cosmoDlsym(&dlsymNamePreadv[0]),
		Pwritev:     cosmoDlsym(&dlsymNamePwritev[0]),
		Mincore:     cosmoDlsym(&dlsymNameMincore[0]),
		Msync:       cosmoDlsym(&dlsymNameMsync[0]),
		Mlock:       cosmoDlsym(&dlsymNameMlock[0]),
		Munlock:     cosmoDlsym(&dlsymNameMunlock[0]),
		Statfs:      cosmoDlsym(&dlsymNameStatfs[0]),
		SysctlName:  cosmoDlsym(&dlsymNameSysctlName[0]),
		ExitNow:     cosmoDlsym(&dlsymNameExitNow[0]),
		ClockRes:    cosmoDlsym(&dlsymNameClockRes[0]),
		Fsetxattr:   cosmoDlsym(&dlsymNameFsetxattr[0]),
		Fgetxattr:   cosmoDlsym(&dlsymNameFgetxattr[0]),
		Flistxattr:  cosmoDlsym(&dlsymNameFlistxattr[0]),
		Rmxattr:     cosmoDlsym(&dlsymNameRmxattr[0]),
		Frmxattr:    cosmoDlsym(&dlsymNameFrmxattr[0]),
		Getitimer:   cosmoDlsym(&dlsymNameGetitimer[0]),
		Setitimer:   cosmoDlsym(&dlsymNameSetitimer[0]),
		Times:       cosmoDlsym(&dlsymNameTimes[0]),
		Nanosleep:   cosmoDlsym(&dlsymNameNanosleep[0]),
		ClockGet:    cosmoDlsym(&dlsymNameClockGet[0]),
		Sigmask:     cosmoDlsym(&dlsymNameSigmask[0]),
		Shmget:      cosmoDlsym(&dlsymNameShmget[0]),
		Shmat:       cosmoDlsym(&dlsymNameShmat[0]),
		Shmdt:       cosmoDlsym(&dlsymNameShmdt[0]),
		Shmctl:      cosmoDlsym(&dlsymNameShmctl[0]),
		Sethostname: cosmoDlsym(&dlsymNameSethostname[0]),
		Setdomain:   cosmoDlsym(&dlsymNameSetdomain[0]),
		Settime:     cosmoDlsym(&dlsymNameSettime[0]),
		ClockSet:    cosmoDlsym(&dlsymNameClockSet[0]),
		ProcInfo:    cosmoDlsym(&dlsymNameProcInfo[0]),
		ThreadKill:  cosmoDlsym(&dlsymNameThreadKill[0]),
		Setname:     cosmoDlsym(&dlsymNameSetname[0]),
		Getname:     cosmoDlsym(&dlsymNameGetname[0]),
		Yield:       cosmoDlsym(&dlsymNameYield[0]),
		Sigpending:  cosmoDlsym(&dlsymNameSigpending[0]),
		PrioMax:     cosmoDlsym(&dlsymNamePrioMax[0]),
		PrioMin:     cosmoDlsym(&dlsymNamePrioMin[0]),
		Getsched:    cosmoDlsym(&dlsymNameGetsched[0]),
		Setsched:    cosmoDlsym(&dlsymNameSetsched[0]),
		CPUNumber:   cosmoDlsym(&dlsymNameCPUNumber[0]),
		Seteuid:     cosmoDlsym(&dlsymNameSeteuid[0]),
		Setegid:     cosmoDlsym(&dlsymNameSetegid[0]),
		Acct:        cosmoDlsym(&dlsymNameAcct[0]),
		Unmount:     cosmoDlsym(&dlsymNameUnmount[0]),
		Sigsuspend:  cosmoDlsym(&dlsymNameSigsuspend[0]),
		Msgget:      cosmoDlsym(&dlsymNameMsgget[0]),
		Msgsnd:      cosmoDlsym(&dlsymNameMsgsnd[0]),
		Msgrcv:      cosmoDlsym(&dlsymNameMsgrcv[0]),
		Msgctl:      cosmoDlsym(&dlsymNameMsgctl[0]),
		Semget:      cosmoDlsym(&dlsymNameSemget[0]),
		Semop:       cosmoDlsym(&dlsymNameSemop[0]),
		Semctl:      cosmoDlsym(&dlsymNameSemctl[0]),
		UlockWait:   cosmoDlsym(&dlsymNameUlockWait[0]),
		UlockWake:   cosmoDlsym(&dlsymNameUlockWake[0]),
		Fstatfs:     cosmoDlsym(&dlsymNameFstatfs[0]),
		Sendfile:    cosmoDlsym(&dlsymNameSendfile[0]),

		Chroot:       cosmoDlsym(&dlsymNameChroot[0]),
		Setuid:       cosmoDlsym(&dlsymNameSetuid[0]),
		Setgid:       cosmoDlsym(&dlsymNameSetgid[0]),
		Setreuid:     cosmoDlsym(&dlsymNameSetreuid[0]),
		Setregid:     cosmoDlsym(&dlsymNameSetregid[0]),
		Getpgid:      cosmoDlsym(&dlsymNameGetpgid[0]),
		Getgroups:    cosmoDlsym(&dlsymNameGetgroups[0]),
		Setgroups:    cosmoDlsym(&dlsymNameSetgroups[0]),
		Getpriority:  cosmoDlsym(&dlsymNameGetpriority[0]),
		Setpriority:  cosmoDlsym(&dlsymNameSetpriority[0]),
		Getrlimit:    cosmoDlsym(&dlsymNameGetrlimit[0]),
		Setrlimit:    cosmoDlsym(&dlsymNameSetrlimit[0]),
		Uname:        cosmoDlsym(&dlsymNameUname[0]),
		Getrusage:    cosmoDlsym(&dlsymNameGetrusage[0]),
		Gettimeofday: cosmoDlsym(&dlsymNameGettimeofday[0]),
		PthreadSelf:  __syslib.pthread_self,
		Getentropy:   cosmoSyslibGetentropy(),
		Close:        __syslib.close,
	})
}

// cosmoSyslibGetentropy returns the Syslib getentropy pointer, present since
// Syslib v5.
func cosmoSyslibGetentropy() uintptr {
	lib := __syslib
	if lib == nil || lib.version < 5 {
		return 0
	}
	return lib.getentropy
}

// cosmoCheckSyslib dies with a clear message. This happens if the APE loader's Syslib is older than what this runtime needs, instead of reading past the end of a shorter struct (undefined behavior with confusing crashes). Runs from osinit, before
// anything else touches version-dependent fields.
func cosmoCheckSyslib() {
	lib := __syslib
	if lib != nil && lib.magic == _SYSLIB_MAGIC && lib.version >= _SYSLIB_MIN_VERSION {
		return
	}
	writeErrStr("runtime: APE loader Syslib is missing or too old (need v8+); delete the cached loader (${TMPDIR:-$HOME}/.ape-*) so it is recompiled\n")
	exit(127)
}

// mstart_stub_cosmo is the pthread_create entry point for macOS threads.
func mstart_stub_cosmo()

// pipe2 creates a pipe with the given Linux O_NONBLOCK/O_CLOEXEC flags. On
// Linux hosts it is the pipe2 syscall. macOS has no pipe2 and the Syslib's
// pipe takes no flags, so the flags are applied with fcntl afterwards (the
// darwin dispatcher translates cmd/arg encodings). Fail with ENOSYS instead
// of silently returning descriptors without the requested semantics - runtime
// users (nonblockingPipe for the netpoller) depend on the flags being set. Do
// this if fcntl is unavailable and flags were requested.
func pipe2(flags int32) (r, w int32, errno int32) {
	if !isdarwin() {
		return pipe2Linux(flags)
	}
	var fds [2]int32
	if e := cosmo_pipe_trampoline(&fds[0]); e != 0 {
		return -1, -1, e
	}
	if flags != 0 {
		const (
			_F_GETFL    = 3
			_F_SETFL    = 4
			_F_SETFD    = 2
			_FD_CLOEXEC = 1
		)
		for _, fd := range fds {
			if flags&_O_CLOEXEC != 0 {
				if _, e := fcntl(fd, _F_SETFD, _FD_CLOEXEC); e != 0 {
					goto fail
				}
			}
			if flags&_O_NONBLOCK != 0 {
				fl, e := fcntl(fd, _F_GETFL, 0)
				if e != 0 {
					goto fail
				}
				if _, e := fcntl(fd, _F_SETFL, fl|_O_NONBLOCK); e != 0 {
					goto fail
				}
			}
		}
	}
	return fds[0], fds[1], 0
fail:
	closefd(fds[0])
	closefd(fds[1])
	return -1, -1, -38 // -ENOSYS
}

//go:noescape
func pipe2Linux(flags int32) (r, w int32, errno int32)

//go:noescape
func cosmo_pipe_trampoline(fds *int32) int32

// setitimer arms the profiling interval timer (the only runtime caller is
// setProcessCPUProfilerTimer).
func setitimer(mode int32, new, old *itimerval) {
	if isdarwin() {
		darwinSetitimer(mode, new, old)
		return
	}
	setitimerLinux(mode, new, old)
}

//go:noescape
func setitimerLinux(mode int32, new, old *itimerval)

// minitProcid returns the value minit stores in m.procid.
//
//go:nosplit
func minitProcid() uint64 {
	if isdarwin() {
		return uint64(cosmoLibcCall6(__syslib.pthread_self, 0, 0, 0, 0, 0, 0))
	}
	return uint64(gettid())
}

// darwinSignalM sends sig (a LINUX signal number) to mp's thread with
// pthread_kill. Signals without an Apple equivalent (the realtime range, e.g.
// sigPerThreadSyscall) are dropped: they cannot be delivered on an XNU host.
func darwinSignalM(mp *m, sig int) {
	asig := cosmoSigL2A(uint32(sig))
	if asig == 0 {
		return
	}
	lib := __syslib
	if lib == nil || lib.pthread_kill == 0 {
		return
	}
	cosmoLibcCall6(lib.pthread_kill, uintptr(mp.procid), uintptr(asig), 0, 0, 0, 0)
}

//go:nosplit
func darwinRaiseproc(sig uint32) {
	asig := cosmoSigL2A(sig)
	if asig == 0 || cosmoDarwinKillFn == 0 || cosmoDarwinGetpidFn == 0 {
		return
	}
	pid := cosmoLibcCall6(cosmoDarwinGetpidFn, 0, 0, 0, 0, 0, 0)
	cosmoLibcCall6(cosmoDarwinKillFn, uintptr(pid), uintptr(asig), 0, 0, 0, 0)
}

// cosmoDarwinKqueueSupported reports whether the darwin netpoller can
// reach Apple libc's kqueue/kevent on this host.
func cosmoDarwinKqueueSupported() bool {
	return cosmoDarwinKqueueFn != 0 && cosmoDarwinKeventFn != 0
}

// cosmoDarwinKqueue calls Apple libc kqueue(2).
//
//go:linkname cosmoDarwinKqueue
func cosmoDarwinKqueue() (int32, int32) {
	if cosmoDarwinKqueueFn == 0 {
		return -1, 38 // ENOSYS
	}
	r := int32(cosmoLibcCall6(cosmoDarwinKqueueFn, 0, 0, 0, 0, 0, 0))
	if r < 0 {
		return -1, cosmoDarwinErrno()
	}
	return r, 0
}

// cosmoDarwinKevent calls Apple libc kevent(2). It is nosplit because the
// syscall package blocks in it between entersyscall and exitsyscall.
//
//go:linkname cosmoDarwinKevent
//go:nosplit
func cosmoDarwinKevent(kq int32, ch *keventt, nch int32, ev *keventt, nev int32, ts *timespec) (int32, int32) {
	if cosmoDarwinKeventFn == 0 {
		return -1, 38 // ENOSYS
	}
	r := int32(cosmoLibcCall6(cosmoDarwinKeventFn,
		uintptr(uint32(kq)),
		uintptr(unsafe.Pointer(ch)),
		uintptr(uint32(nch)),
		uintptr(unsafe.Pointer(ev)),
		uintptr(uint32(nev)),
		uintptr(unsafe.Pointer(ts))))
	if r < 0 {
		return -1, cosmoDarwinErrno()
	}
	return r, 0
}

// cosmoDarwinErrno fetches the calling thread's errno via Apple's __error()
// and translates it to Linux numbering.
//
//go:nosplit
func cosmoDarwinErrno() int32 {
	if cosmoDarwinErrorFn == 0 {
		return 5 // EIO
	}
	p := cosmoLibcCall6(cosmoDarwinErrorFn, 0, 0, 0, 0, 0, 0)
	if p == 0 {
		return 5 // EIO
	}
	apple := *(*int32)(unsafe.Pointer(p))
	return int32(cosmoXlatErrno(uintptr(uint32(apple))))
}

//go:nosplit
func cosmoXlatErrno(errno uintptr) uintptr

var sysctlHwNcpu = []byte("hw.ncpu\x00")

// cosmoDarwinNumCPU returns the host's CPU count on macOS via the Syslib's
// sysctlbyname("hw.ncpu"), available since Syslib v10 (the loader embedded in
// our binaries is v10).
func cosmoDarwinNumCPU() int32 {
	lib := __syslib
	if lib == nil || lib.version < 10 || lib.sysctlbyname == 0 {
		return 0
	}
	var n uint32
	sz := uintptr(unsafe.Sizeof(n))
	r := cosmoLibcCall6(lib.sysctlbyname,
		uintptr(unsafe.Pointer(&sysctlHwNcpu[0])),
		uintptr(unsafe.Pointer(&n)),
		uintptr(unsafe.Pointer(&sz)),
		0, 0, 0)
	if r != 0 {
		return 0
	}
	return int32(n)
}

var sysctlKernHostname = []byte("kern.hostname\x00")

// cosmoDarwinHostname reads kern.hostname, which is where macOS keeps
// the machine's name and where a native darwin build's os.Hostname reads
// it. Answers "" when the key cannot be read, which the caller reports
// rather than papers over.
func cosmoDarwinHostname() string {
	lib := __syslib
	if lib == nil || lib.version < 10 || lib.sysctlbyname == 0 {
		return ""
	}
	var buf [512]byte
	sz := uintptr(len(buf))
	r := cosmoLibcCall6(lib.sysctlbyname,
		uintptr(unsafe.Pointer(&sysctlKernHostname[0])),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&sz)),
		0, 0, 0)
	if r != 0 || sz == 0 {
		return ""
	}
	n := int(sz)
	if n > len(buf) {
		return ""
	}
	// sysctl counts the NUL it wrote; the string must not.
	for n > 0 && buf[n-1] == 0 {
		n--
	}
	return string(buf[:n])
}

// cosmoDarwinSysctlEnabled reads a boolean hw.optional sysctl. name must
// be NUL-terminated. An absent key, an older Syslib, or any other failure
// answers false, which reports the feature as absent.
func cosmoDarwinSysctlEnabled(name *byte) bool {
	lib := __syslib
	if lib == nil || lib.version < 10 || lib.sysctlbyname == 0 {
		return false
	}
	var v int32
	sz := uintptr(unsafe.Sizeof(v))
	r := cosmoLibcCall6(lib.sysctlbyname,
		uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&v)),
		uintptr(unsafe.Pointer(&sz)),
		0, 0, 0)
	return r == 0 && v != 0
}
