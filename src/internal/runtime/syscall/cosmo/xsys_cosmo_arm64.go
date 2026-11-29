// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// Calls a program written for Linux issues through golang.org/x/sys/unix, each with a direct equal in Apple's libc.

package cosmo

import "unsafe"

// Linux arm64 numbers of the calls in this file.
const (
	sysFSETXATTR    = 7
	sysFGETXATTR    = 10
	sysFLISTXATTR   = 13
	sysREMOVEXATTR  = 14
	sysLREMOVEXATTR = 15
	sysFREMOVEXATTR = 16
	sysEXITGROUP    = 94
	sysGETITIMER    = 102
	sysSETITIMER    = 103
	sysCLOCKGETRES  = 114
	sysTIMES        = 153
	sysFADVISE64    = 223
	sysPREADV2      = 286
	sysPWRITEV2     = 287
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
