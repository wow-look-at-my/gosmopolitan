// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// Scheduling, id, memory, message queue, semaphore and futex calls that darwinXsysCall serves on a macOS host.

package cosmo

import "unsafe"

// Linux arm64 numbers of the calls in this file.
const (
	sysUMOUNT2           = 39
	sysACCT              = 89
	sysFUTEX             = 98
	sysSCHEDSETPARAM     = 118
	sysSCHEDSETSCHEDULER = 119
	sysSCHEDGETSCHEDULER = 120
	sysSCHEDGETPARAM     = 121
	sysSCHEDPRIOMAX      = 125
	sysSCHEDPRIOMIN      = 126
	sysRTSIGSUSPEND      = 133
	sysSETRESUID         = 147
	sysSETRESGID         = 149
	sysSETFSUID          = 151
	sysSETFSGID          = 152
	sysGETCPU            = 168
	sysMSGGET            = 186
	sysMSGCTL            = 187
	sysMSGRCV            = 188
	sysMSGSND            = 189
	sysSEMGET            = 190
	sysSEMCTL            = 191
	sysSEMTIMEDOP        = 192
	sysSEMOP             = 193
	sysREADAHEAD         = 213
	sysMLOCK2            = 284
)

const (
	darwinENOENT    = 2
	darwinESRCH     = 3
	darwinEAGAIN    = 11
	darwinETIMEDOUT = 110

	// appleDefaultPriority is the priority Apple gives a thread it starts.
	appleDefaultPriority = 31
	// mlockOnFault is the flag of mlock2. A lock of every page now is no less than it asks.
	mlockOnFault = 1
	// fcntlReadAdvise is Apple's F_RDADVISE.
	fcntlReadAdvise = 44
	// readAdviseMax is the most bytes one read advice names.
	readAdviseMax = 1<<31 - 1

	// What the message calls take. Both systems give these value.
	ipcNoWait  = 0o4000
	msgNoError = 0o10000
)

// appleSchedParam is Apple's struct sched_param.
type appleSchedParam struct {
	Priority int32
	_        [4]byte
}

// appleReadAdvice is Apple's struct radvisory.
type appleReadAdvice struct {
	Offset int64
	Count  int32
	_      int32
}

// darwinCallInt5 calls a libc function that returns a C int.
//
//go:nosplit
func darwinCallInt5(fn, a1, a2, a3, a4, a5 uintptr) (r1, r2, errno uintptr) {
	if fn == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	result := int32(darwinLibcCall6(fn, a1, a2, a3, a4, a5, 0))
	if result == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	return uintptr(result), 0, 0
}

// darwinSchedThread returns the calling thread when id names it. Apple
// gives no way to check the id of another thread before a call reads it.
//
//go:nosplit
func darwinSchedThread(id uintptr) (thread uintptr, ok bool) {
	if darwinFns.PthreadSelf == 0 {
		return 0, false
	}
	self := darwinLibcCall6(darwinFns.PthreadSelf, 0, 0, 0, 0, 0, 0)
	return self, int32(id) == 0 || id == self
}

// darwinSchedRead reads the policy and the priority of a thread.
//
//go:nosplit
func darwinSchedRead(thread uintptr) (policy, priority int32, errno uintptr) {
	if darwinFns.Getsched == 0 {
		return 0, 0, darwinENOSYS
	}
	var param appleSchedParam
	if failure := int32(darwinLibcCall6(darwinFns.Getsched, thread, uintptr(unsafe.Pointer(&policy)), uintptr(unsafe.Pointer(&param)), 0, 0, 0)); failure != 0 {
		return 0, 0, xlatErrnoDarwin(uintptr(failure))
	}
	return policy, param.Priority, 0
}

// darwinSchedWrite sets the policy and the priority of a thread.
//
//go:nosplit
func darwinSchedWrite(thread uintptr, policy, priority int32) (r1, r2, errno uintptr) {
	if darwinFns.Setsched == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	param := appleSchedParam{Priority: priority}
	if failure := int32(darwinLibcCall6(darwinFns.Setsched, thread, uintptr(policy), uintptr(unsafe.Pointer(&param)), 0, 0, 0)); failure != 0 {
		return ^uintptr(0), 0, xlatErrnoDarwin(uintptr(failure))
	}
	return 0, 0, 0
}

// darwinSchedGet serves sched_getscheduler and sched_getparam for the
// calling thread. The priority of the default policy is zero on Linux.
//
//go:nosplit
func darwinSchedGet(id, param uintptr, wantParam bool) (r1, r2, errno uintptr) {
	thread, ok := darwinSchedThread(id)
	if !ok {
		return ^uintptr(0), 0, darwinESRCH
	}
	policy, priority, failure := darwinSchedRead(thread)
	if failure != 0 {
		return ^uintptr(0), 0, failure
	}
	linux, known := LinuxSchedPolicy(uintptr(policy))
	if !known {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if !wantParam {
		return linux, 0, 0
	}
	if param == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if linux == linuxSchedOther {
		priority = 0
	}
	*(*int32)(unsafe.Pointer(param)) = priority
	return 0, 0, 0
}

// darwinSchedSet serves sched_setscheduler and sched_setparam for the
// calling thread. The default policy takes priority zero, as on Linux, and
// the thread then keeps the priority Apple gave it.
//
//go:nosplit
func darwinSchedSet(id, linuxPolicy, param uintptr, setPolicy bool) (r1, r2, errno uintptr) {
	thread, ok := darwinSchedThread(id)
	if !ok {
		return ^uintptr(0), 0, darwinESRCH
	}
	if param == 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	policy, priority, failure := darwinSchedRead(thread)
	if failure != 0 {
		return ^uintptr(0), 0, failure
	}
	was := policy
	if setPolicy {
		apple, known := DarwinSchedPolicy(linuxPolicy)
		if !known {
			return ^uintptr(0), 0, darwinEINVAL
		}
		policy = int32(apple)
	}
	want := *(*int32)(unsafe.Pointer(param))
	if policy != appleSchedOther {
		return darwinSchedWrite(thread, policy, want)
	}
	if want != 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if was == appleSchedOther {
		return 0, 0, 0
	}
	return darwinSchedWrite(thread, policy, appleDefaultPriority)
}

// darwinSchedPriority serves sched_get_priority_max and sched_get_priority_min.
//
//go:nosplit
func darwinSchedPriority(fn, linuxPolicy uintptr) (r1, r2, errno uintptr) {
	apple, known := DarwinSchedPolicy(linuxPolicy)
	if !known {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if apple == appleSchedOther {
		return 0, 0, 0
	}
	return darwinCallInt3(fn, apple, 0, 0)
}

// darwinGetcpu serves getcpu. A Mac has one memory node.
//
//go:nosplit
func darwinGetcpu(cpu, node uintptr) (r1, r2, errno uintptr) {
	if darwinFns.CPUNumber == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	var number uintptr
	if failure := int32(darwinLibcCall6(darwinFns.CPUNumber, uintptr(unsafe.Pointer(&number)), 0, 0, 0, 0, 0)); failure != 0 {
		return ^uintptr(0), 0, xlatErrnoDarwin(uintptr(failure))
	}
	if cpu != 0 {
		*(*uint32)(unsafe.Pointer(cpu)) = uint32(number)
	}
	if node != 0 {
		*(*uint32)(unsafe.Pointer(node)) = 0
	}
	return 0, 0, 0
}

// darwinSetres serves setresuid and setresgid for the requests Apple has a
// call for. It answers ENOSYS for the others.
//
//go:nosplit
func darwinSetres(group bool, realID, effective, saved uintptr) (r1, r2, errno uintptr) {
	user, _, _ := darwinCallNoError(darwinFns.Geteuid)
	all, one := darwinFns.Setuid, darwinFns.Seteuid
	if group {
		all, one = darwinFns.Setgid, darwinFns.Setegid
	}
	switch SetresPlan(uint32(realID), uint32(effective), uint32(saved), uint32(user) == 0) {
	case IDNothing:
		return 0, 0, 0
	case IDEffective:
		return darwinCallInt3(one, uintptr(uint32(effective)), 0, 0)
	case IDAll:
		return darwinCallInt3(all, uintptr(uint32(realID)), 0, 0)
	}
	return ^uintptr(0), 0, darwinENOSYS
}

// darwinSetfsid serves setfsuid and setfsgid. Apple reads a file as the
// effective id, so that id is the answer and the call changes nothing.
//
//go:nosplit
func darwinSetfsid(group bool) (r1, r2, errno uintptr) {
	if group {
		return darwinCallNoError(darwinFns.Getegid)
	}
	return darwinCallNoError(darwinFns.Geteuid)
}

// darwinSigsuspend serves rt_sigsuspend. The set takes Linux signal numbers.
//
//go:nosplit
func darwinSigsuspend(set, size uintptr) (r1, r2, errno uintptr) {
	if size != linuxSigsetSize {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if set == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	appleSet := sigmaskL2A(*(*uint64)(unsafe.Pointer(set)))
	return darwinCallInt3(darwinFns.Sigsuspend, uintptr(unsafe.Pointer(&appleSet)), 0, 0)
}

// darwinReadahead serves readahead with Apple's read advice.
//
//go:nosplit
func darwinReadahead(fd, offset, count uintptr) (r1, r2, errno uintptr) {
	if int64(offset) < 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	advice := appleReadAdvice{Offset: int64(offset), Count: int32(min(count, readAdviseMax))}
	if _, _, failure := darwinCallVariadic1(darwinFns.Fcntl, fd, fcntlReadAdvise, uintptr(unsafe.Pointer(&advice))); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	return 0, 0, 0
}

// darwinSemctl serves semctl. Its last argument is variadic for Apple.
//
//go:nosplit
func darwinSemctl(id, number, command, argument uintptr) (r1, r2, errno uintptr) {
	apple, known := DarwinSemctlCommand(command)
	if !known {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if darwinFns.Semctl == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	if !SemctlTakesArgument(command) {
		argument = 0
	}
	result := int32(darwinLibcCallVariadic3(darwinFns.Semctl, id, number, apple, argument))
	if result == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	return uintptr(result), 0, 0
}

// Futex operations, and the Apple wait that compares a word and sleeps.
const (
	futexWait    = 0
	futexWake    = 1
	futexPrivate = 128

	ulockCompareAndWait       = 1
	ulockCompareAndWaitShared = 3
	ulockWakeAll              = 0x100

	// futexForever is the time left of a wait with no end.
	futexForever = -1
	// futexLongest is the seconds past which a wait has no end here.
	futexLongest = 1 << 32
)

// darwinFutex serves the wait and the wake of a futex. Apple reports no
// count of the threads a wake woke, so a wake answers one when any woke.
//
//go:nosplit
func darwinFutex(address, operation, value, timeout uintptr) (r1, r2, errno uintptr) {
	if darwinFns.UlockWait == 0 || darwinFns.UlockWake == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	if address == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	kind := uintptr(ulockCompareAndWaitShared)
	if operation&futexPrivate != 0 {
		kind = ulockCompareAndWait
	}
	switch operation &^ futexPrivate {
	case futexWait:
		if *(*uint32)(unsafe.Pointer(address)) != uint32(value) {
			return ^uintptr(0), 0, darwinEAGAIN
		}
		left := int64(futexForever)
		if timeout != 0 {
			limit := (*darwinTimespec)(unsafe.Pointer(timeout))
			if limit.Sec < 0 || limit.Nsec < 0 || limit.Nsec >= nanosPerSecond {
				return ^uintptr(0), 0, darwinEINVAL
			}
			if limit.Sec < futexLongest {
				left = limit.Sec*nanosPerSecond + limit.Nsec
				if left == 0 {
					return ^uintptr(0), 0, darwinETIMEDOUT
				}
			}
		}
		for {
			var micros uint32
			var rest int64
			if left != futexForever {
				micros, rest = FutexWaitMicros(left)
			}
			if int32(darwinLibcCall6(darwinFns.UlockWait, kind, address, uintptr(uint32(value)), uintptr(micros), 0, 0)) >= 0 {
				return 0, 0, 0
			}
			failure := darwinErrno()
			if failure != darwinETIMEDOUT || rest == 0 {
				return ^uintptr(0), 0, failure
			}
			left = rest
		}
	case futexWake:
		if int32(value) <= 0 {
			return 0, 0, 0
		}
		if int32(value) > 1 {
			kind |= ulockWakeAll
		}
		if int32(darwinLibcCall6(darwinFns.UlockWake, kind, address, 0, 0, 0, 0)) >= 0 {
			return 1, 0, 0
		}
		// No thread waits on the word.
		if failure := darwinErrno(); failure != darwinENOENT {
			return ^uintptr(0), 0, failure
		}
		return 0, 0, 0
	}
	return ^uintptr(0), 0, darwinENOSYS
}

// darwinEmulatedCall serves the calls of this file. The last result is
// false for a number that is not one of them.
//
//go:nosplit
func darwinEmulatedCall(num, a1, a2, a3, a4, a5 uintptr) (r1, r2, errno uintptr, served bool) {
	switch num {
	case sysSCHEDGETSCHEDULER:
		r1, r2, errno = darwinSchedGet(a1, 0, false)
	case sysSCHEDGETPARAM:
		r1, r2, errno = darwinSchedGet(a1, a2, true)
	case sysSCHEDSETSCHEDULER:
		r1, r2, errno = darwinSchedSet(a1, a2, a3, true)
	case sysSCHEDSETPARAM:
		r1, r2, errno = darwinSchedSet(a1, 0, a2, false)
	case sysSCHEDPRIOMAX:
		r1, r2, errno = darwinSchedPriority(darwinFns.PrioMax, a1)
	case sysSCHEDPRIOMIN:
		r1, r2, errno = darwinSchedPriority(darwinFns.PrioMin, a1)
	case sysGETCPU:
		r1, r2, errno = darwinGetcpu(a1, a2)
	case sysSETRESUID:
		r1, r2, errno = darwinSetres(false, a1, a2, a3)
	case sysSETRESGID:
		r1, r2, errno = darwinSetres(true, a1, a2, a3)
	case sysSETFSUID:
		r1, r2, errno = darwinSetfsid(false)
	case sysSETFSGID:
		r1, r2, errno = darwinSetfsid(true)
	case sysRTSIGSUSPEND:
		r1, r2, errno = darwinSigsuspend(a1, a2)
	case sysMLOCK2:
		if a3&^uintptr(mlockOnFault) != 0 {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCall(darwinFns.Mlock, a1, a2, 0, 0, 0, 0)
	case sysREADAHEAD:
		r1, r2, errno = darwinReadahead(a1, a2, a3)
	case sysACCT:
		r1, r2, errno = darwinCallInt3(darwinFns.Acct, a1, 0, 0)
	case sysUMOUNT2:
		flags, ok := DarwinUnmountFlags(a2)
		if !ok {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.Unmount, a1, flags, 0)
	case sysMSGGET:
		if a2&^uintptr(shmModeAndCreate) != 0 {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.Msgget, a1, a2, 0)
	case sysMSGSND:
		if a4&^uintptr(ipcNoWait) != 0 {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt5(darwinFns.Msgsnd, a1, a2, a3, a4, 0)
	case sysMSGRCV:
		if a5&^uintptr(ipcNoWait|msgNoError) != 0 {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCall(darwinFns.Msgrcv, a1, a2, a3, a4, a5, 0)
	case sysMSGCTL:
		// A stat or a set moves a struct that differs between the systems.
		if a2 != ipcRemove {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.Msgctl, a1, a2, 0)
	case sysSEMGET:
		if a3&^uintptr(shmModeAndCreate) != 0 {
			return ^uintptr(0), 0, darwinEINVAL, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.Semget, a1, a2, a3)
	case sysSEMOP:
		r1, r2, errno = darwinCallInt3(darwinFns.Semop, a1, a2, a3)
	case sysSEMTIMEDOP:
		// Apple has no semaphore operation with a time limit.
		if a4 != 0 {
			return ^uintptr(0), 0, darwinENOSYS, true
		}
		r1, r2, errno = darwinCallInt3(darwinFns.Semop, a1, a2, a3)
	case sysSEMCTL:
		r1, r2, errno = darwinSemctl(a1, a2, a3, a4)
	case sysFUTEX:
		r1, r2, errno = darwinFutex(a1, a2, a3, a4)
	default:
		return 0, 0, 0, false
	}
	return r1, r2, errno, true
}
