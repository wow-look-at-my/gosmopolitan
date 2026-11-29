// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// Calls a program written for Linux issues through golang.org/x/sys/unix, each with a direct equal in Apple's libc.

package cosmo

import "unsafe"

// Linux arm64 numbers of the calls in this file.
const (
	sysFSETXATTR      = 7
	sysFGETXATTR      = 10
	sysFLISTXATTR     = 13
	sysREMOVEXATTR    = 14
	sysLREMOVEXATTR   = 15
	sysFREMOVEXATTR   = 16
	sysEXITGROUP      = 94
	sysGETITIMER      = 102
	sysSETITIMER      = 103
	sysCLOCKGETRES    = 114
	sysTIMES          = 153
	sysFADVISE64      = 223
	sysPREADV2        = 286
	sysPWRITEV2       = 287
	sysCLOCKNANOSLEEP = 115
	sysRTSIGPROCMASK  = 135
	sysSYNCFS         = 267
	sysCLOCKSETTIME   = 112
	sysSETHOSTNAME    = 161
	sysSETDOMAINNAME  = 162
	sysSETTIMEOFDAY   = 170
	sysSHMGET         = 194
	sysSHMCTL         = 195
	sysSHMAT          = 196
	sysSHMDT          = 197
)

// Linux arm64 numbers of the calls thread_cosmo_arm64.go serves.
const (
	sysSYNCRANGE    = 84
	sysSCHEDYIELD   = 124
	sysGETAFFINITY  = 123
	sysTKILL        = 130
	sysTGKILL       = 131
	sysRTSIGPENDING = 136
	sysGETRESUID    = 148
	sysGETRESGID    = 150
	sysGETRLIMIT    = 163
	sysSETRLIMIT    = 164
	sysPRCTL        = 167
	sysFACCESSAT2   = 439
)

const (
	darwinEBADF      = 9
	darwinEOPNOTSUPP = 95

	// linuxFadviseMax is POSIX_FADV_NOREUSE, the last advice Linux takes.
	linuxFadviseMax = 5
	// rwNoOffset is the offset that makes preadv2 and pwritev2 use the file's own.
	rwNoOffset = ^uintptr(0)
)

// darwinXsysCall serves the calls of this file. The last result is false
// for a number that is not one of them.
//
//go:nosplit
func darwinXsysCall(num, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2, errno uintptr, served bool) {
	switch num {
	case sysEXITGROUP:
		// _exit ends every thread, as exit_group does.
		r1, r2, errno = darwinCall(darwinFns.ExitNow, a1, 0, 0, 0, 0, 0)
	case sysCLOCKGETRES:
		r1, r2, errno = darwinClockGetres(a1, a2)
	case sysFADVISE64:
		r1, r2, errno = darwinFadvise(a1, a4)
	case sysPREADV2:
		r1, r2, errno = darwinVectorIO(darwinFns.Readv, darwinFns.Preadv, a1, a2, a3, a4, a6)
	case sysPWRITEV2:
		r1, r2, errno = darwinVectorIO(darwinFns.Writev, darwinFns.Pwritev, a1, a2, a3, a4, a6)
	case sysFSETXATTR:
		// fsetxattr(fd, name, value, size, position, options)
		r1, r2, errno = darwinCall(darwinFns.Fsetxattr, a1, a2, a3, a4, 0, darwinXattrFlags(a5))
	case sysFGETXATTR:
		// fgetxattr(fd, name, value, size, position, options)
		r1, r2, errno = darwinCall(darwinFns.Fgetxattr, a1, a2, darwinXattrBuf(a3, a4), a4, 0, 0)
	case sysFLISTXATTR:
		// flistxattr(fd, namebuf, size, options)
		r1, r2, errno = darwinCall(darwinFns.Flistxattr, a1, darwinXattrBuf(a2, a3), a3, 0, 0, 0)
	case sysREMOVEXATTR, sysLREMOVEXATTR:
		// removexattr(path, name, options)
		r1, r2, errno = darwinCall(darwinFns.Rmxattr, a1, a2, darwinXattrNofollow(num == sysLREMOVEXATTR), 0, 0, 0)
	case sysFREMOVEXATTR:
		// fremovexattr(fd, name, options)
		r1, r2, errno = darwinCall(darwinFns.Frmxattr, a1, a2, 0, 0, 0, 0)
	case sysGETITIMER:
		r1, r2, errno = darwinCall(darwinFns.Getitimer, a1, a2, 0, 0, 0, 0)
		if errno == 0 {
			darwinWidenItimer(a2)
		}
	case sysSETITIMER:
		// The new value needs no change: Apple reads the low half of each microsecond field, which holds all of it.
		r1, r2, errno = darwinCall(darwinFns.Setitimer, a1, a2, a3, 0, 0, 0)
		if errno == 0 {
			darwinWidenItimer(a3)
		}
	case sysTIMES:
		r1, r2, errno = darwinTimes(a1)
	case sysCLOCKNANOSLEEP:
		r1, r2, errno = darwinClockNanosleep(a1, a2, a3, a4)
	case sysSYNCFS:
		r1, r2, errno = darwinSyncfs(a1)
	case sysRTSIGPROCMASK:
		r1, r2, errno = darwinSigprocmask(a1, a2, a3, a4)
	case sysSHMGET:
		// The low bits are the mode, and IPC_CREAT and IPC_EXCL have one value on both systems.
		if a3&^uintptr(shmModeAndCreate) != 0 {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.Shmget, a1, a2, a3)
	case sysSHMAT:
		if a3&^uintptr(shmReadOnly|shmRound) != 0 {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCall(darwinFns.Shmat, a1, a2, a3, 0, 0, 0)
	case sysSHMDT:
		r1, r2, errno = darwinCallInt3(darwinFns.Shmdt, a1, 0, 0)
	case sysSHMCTL:
		// A stat or a set moves a struct that differs between the systems.
		if a2 != ipcRemove {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.Shmctl, a1, a2, 0)
	case sysSETHOSTNAME:
		r1, r2, errno = darwinCallInt3(darwinFns.Sethostname, a1, a2, 0)
	case sysSETDOMAINNAME:
		r1, r2, errno = darwinCallInt3(darwinFns.Setdomain, a1, a2, 0)
	case sysSETTIMEOFDAY:
		// Linux alone still takes a time zone here. A call with a zone and no time has no equal, and one with neither sets nothing.
		switch {
		case a1 != 0:
			r1, r2, errno = darwinCallInt3(darwinFns.Settime, a1, 0, 0)
		case a2 != 0:
			return ^uintptr(0), 0, darwinEINVAL, true
		}
	case sysCLOCKSETTIME:
		// The realtime clock is the one a program can set.
		if a1 != linuxClockRealtime {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.ClockSet, a1, a2, 0)
	case sysGETRLIMIT:
		r1, r2, errno = darwinPrlimit(0, a1, 0, a2)
	case sysSETRLIMIT:
		r1, r2, errno = darwinPrlimit(0, a1, a2, 0)
	case sysGETRESUID:
		r1, r2, errno = darwinSavedIds(false, a1, a2, a3)
	case sysGETRESGID:
		r1, r2, errno = darwinSavedIds(true, a1, a2, a3)
	case sysPRCTL:
		r1, r2, errno = darwinPrctl(a1, a2)
	case sysFACCESSAT2:
		r1, r2, errno = darwinFaccessat2(a1, a2, a3, a4)
	case sysSYNCRANGE:
		r1, r2, errno = darwinSyncFileRange(a1, a2, a3, a4)
	case sysTKILL:
		r1, r2, errno = darwinThreadKill(a1, a2)
	case sysTGKILL:
		r1, r2, errno = darwinTgkill(a1, a2, a3)
	case sysSCHEDYIELD:
		r1, r2, errno = darwinCallInt3(darwinFns.Yield, 0, 0, 0)
	case sysGETAFFINITY:
		r1, r2, errno = darwinGetaffinity(a1, a2, a3)
	case sysRTSIGPENDING:
		r1, r2, errno = darwinSigpending(a1, a2)
	default:
		return 0, 0, 0, false
	}
	return r1, r2, errno, true
}

// darwinClockGetres maps the clock as clock_gettime does: Linux's
// CLOCK_MONOTONIC is Apple's, and every other number goes as it is.
//
//go:nosplit
func darwinClockGetres(clock, res uintptr) (r1, r2, errno uintptr) {
	if clock == 1 {
		clock = 6
	}
	return darwinCallInt(darwinFns.ClockRes, clock, res)
}

// darwinFadvise serves posix_fadvise. The advice changes nothing a program
// can see, and Apple has no call that takes it. A good descriptor and a
// known advice are all there is to check.
//
//go:nosplit
func darwinFadvise(fd, advice uintptr) (r1, r2, errno uintptr) {
	if advice > linuxFadviseMax {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if _, _, failure := darwinCallVariadic1(darwinFns.Fcntl, fd, fcntlF_GETFD, 0); failure != 0 {
		return ^uintptr(0), 0, darwinEBADF
	}
	return 0, 0, 0
}

// Apple has no call that takes one of the flags, and Linux answers
// EOPNOTSUPP for a flag it does not know.
//
//go:nosplit
func darwinVectorIO(plain, positioned, fd, iov, count, offset, flags uintptr) (r1, r2, errno uintptr) {
	if flags != 0 {
		return ^uintptr(0), 0, darwinEOPNOTSUPP
	}
	if offset == rwNoOffset {
		return darwinCall(plain, fd, iov, count, 0, 0, 0)
	}
	return darwinCall(positioned, fd, iov, count, offset, 0, 0)
}

// darwinWidenItimer makes the microseconds of an itimerval Apple wrote the
// 64-bit fields Linux has. Apple writes 32 bits and leaves the rest.
//
//go:nosplit
func darwinWidenItimer(value uintptr) {
	if value == 0 {
		return
	}
	for _, offset := range [...]uintptr{8, 24} {
		field := (*int64)(unsafe.Pointer(value + offset))
		*field = int64(*(*int32)(unsafe.Pointer(value + offset)))
	}
}

// darwinTimes serves times. Both systems count in hundredths of a second and
// lay the struct out alike. Linux takes a nil struct and Apple does not.
//
//go:nosplit
func darwinTimes(tms uintptr) (r1, r2, errno uintptr) {
	var unused [4]int64
	if tms == 0 {
		tms = uintptr(unsafe.Pointer(&unused))
	}
	return darwinCall(darwinFns.Times, tms, 0, 0, 0, 0, 0)
}

// Linux values of what clock_nanosleep and rt_sigprocmask take.
const (
	linuxTimerAbstime   = 1
	linuxClockRealtime  = 0
	linuxClockMonotonic = 1
	appleClockMonotonic = 6
	linuxSigSetmask     = 2
	nanosPerSecond      = 1000000000
)

// darwinTimespec is a timespec. Both systems lay it out alike.
type darwinTimespec struct {
	Sec  int64
	Nsec int64
}

// darwinClockNanosleep serves clock_nanosleep on the realtime and the
// monotonic clock. Apple has no such call. A sleep to a point in time
// reads the clock and sleeps for what is left, and like Linux it writes
// no remainder.
//
//go:nosplit
func darwinClockNanosleep(clock, flags, request, remain uintptr) (r1, r2, errno uintptr) {
	if flags&^uintptr(linuxTimerAbstime) != 0 || clock > linuxClockMonotonic || request == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if flags == 0 {
		return darwinCallInt(darwinFns.Nanosleep, request, remain)
	}
	if clock == linuxClockMonotonic {
		clock = appleClockMonotonic
	}
	var now darwinTimespec
	if _, _, failure := darwinCallInt(darwinFns.ClockGet, clock, uintptr(unsafe.Pointer(&now))); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	until := (*darwinTimespec)(unsafe.Pointer(request))
	left := darwinTimespec{Sec: until.Sec - now.Sec, Nsec: until.Nsec - now.Nsec}
	if left.Nsec < 0 {
		left.Sec--
		left.Nsec += nanosPerSecond
	}
	if left.Sec < 0 {
		return 0, 0, 0
	}
	return darwinCallInt(darwinFns.Nanosleep, uintptr(unsafe.Pointer(&left)), 0)
}

// darwinSyncfs serves syncfs with sync: Apple has no call for one file
// system, and a sync of every one writes this too.
//
//go:nosplit
func darwinSyncfs(fd uintptr) (r1, r2, errno uintptr) {
	if _, _, failure := darwinCallVariadic1(darwinFns.Fcntl, fd, fcntlF_GETFD, 0); failure != 0 {
		return ^uintptr(0), 0, darwinEBADF
	}
	return darwinSync()
}

// darwinSigprocmask serves rt_sigprocmask for the calling thread, over
// pthread_sigmask. The sets take Linux signal numbers. Apple counts the
// ways to change a mask from one, and returns the error itself.
//
//go:nosplit
func darwinSigprocmask(how, set, old, size uintptr) (r1, r2, errno uintptr) {
	if size != linuxSigsetSize || (set != 0 && how > linuxSigSetmask) {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if darwinFns.Sigmask == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	var appleSet, appleOld uint32
	var setPointer uintptr
	if set != 0 {
		appleSet = sigmaskL2A(*(*uint64)(unsafe.Pointer(set)))
		setPointer = uintptr(unsafe.Pointer(&appleSet))
	}
	// With no set the way to change is not read, and Apple still checks it.
	appleHow := uintptr(1)
	if set != 0 {
		appleHow = how + 1
	}
	if failure := darwinLibcCall6(darwinFns.Sigmask, appleHow, setPointer, uintptr(unsafe.Pointer(&appleOld)), 0, 0, 0); int32(failure) != 0 {
		return ^uintptr(0), 0, xlatErrnoDarwin(uintptr(int32(failure)))
	}
	if old != 0 {
		*(*uint64)(unsafe.Pointer(old)) = sigmaskA2L(appleOld)
	}
	return 0, 0, 0
}

// What the shared memory calls take. Both systems give these value.
const (
	shmModeAndCreate = 0o3777
	shmReadOnly      = 0o10000
	shmRound         = 0o20000
	ipcRemove        = 0
)

// darwinCallInt3 calls a libc function of a bounded number of arguments that returns a C int.
//
//go:nosplit
func darwinCallInt3(fn, a1, a2, a3 uintptr) (r1, r2, errno uintptr) {
	if fn == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	result := int32(darwinLibcCall6(fn, a1, a2, a3, 0, 0, 0))
	if result == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	return uintptr(result), 0, 0
}
