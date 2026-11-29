// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// emulate_cosmo.go holds what scheduling, id, unmount, semaphore and futex calls mean on Linux and on Apple.

package cosmo

// Scheduling policies. SCHED_RR has one number on both systems.
const (
	linuxSchedOther = 0
	linuxSchedFIFO  = 1
	linuxSchedRR    = 2
	appleSchedOther = 1
	appleSchedFIFO  = 4
	appleSchedRR    = 2
)

// DarwinSchedPolicy maps a Linux scheduling policy to Apple's. The second
// result is false for a policy Apple has no equal of.
//
//go:nosplit
func DarwinSchedPolicy(linux uintptr) (apple uintptr, ok bool) {
	switch linux {
	case linuxSchedOther:
		return appleSchedOther, true
	case linuxSchedFIFO:
		return appleSchedFIFO, true
	case linuxSchedRR:
		return appleSchedRR, true
	}
	return 0, false
}

// LinuxSchedPolicy is the inverse of DarwinSchedPolicy.
//
//go:nosplit
func LinuxSchedPolicy(apple uintptr) (linux uintptr, ok bool) {
	switch apple {
	case appleSchedOther:
		return linuxSchedOther, true
	case appleSchedFIFO:
		return linuxSchedFIFO, true
	case appleSchedRR:
		return linuxSchedRR, true
	}
	return 0, false
}

// IDPlan is the Apple call that makes the ids a setresuid or a setresgid asks for.
type IDPlan uint8

const (
	// IDNoEqual is a request no Apple call makes.
	IDNoEqual IDPlan = iota
	// IDNothing is a request that changes no id.
	IDNothing
	// IDEffective is seteuid or setegid.
	IDEffective
	// IDAll is setuid or setgid by the superuser, which sets the real, the effective and the saved id.
	IDAll
)

// idUnchanged is the id that leaves an id as it is.
const idUnchanged = ^uint32(0)

// SetresPlan returns the Apple call for a setresuid or a setresgid. Apple
// has no call that sets the saved id alone, or the real id and not the saved one.
//
//go:nosplit
func SetresPlan(realID, effective, saved uint32, superuser bool) IDPlan {
	switch {
	case realID == idUnchanged && effective == idUnchanged && saved == idUnchanged:
		return IDNothing
	case realID == idUnchanged && saved == idUnchanged:
		return IDEffective
	case superuser && realID != idUnchanged && realID == effective && effective == saved:
		return IDAll
	}
	return IDNoEqual
}

// Flags of an unmount. Apple has no lazy unmount and no expiry.
const (
	linuxUnmountForce = 0x1
	appleUnmountForce = 0x80000
)

// DarwinUnmountFlags maps the flags of a Linux umount2 to Apple's.
//
//go:nosplit
func DarwinUnmountFlags(linux uintptr) (apple uintptr, ok bool) {
	switch linux {
	case 0:
		return 0, true
	case linuxUnmountForce:
		return appleUnmountForce, true
	}
	return 0, false
}

// DarwinSemctlCommand maps a command of a Linux semctl to Apple's. A stat
// or a set moves a struct that differs between the systems, so neither is here.
//
//go:nosplit
func DarwinSemctlCommand(linux uintptr) (apple uintptr, ok bool) {
	switch linux {
	case 0: // IPC_RMID
		return 0, true
	case 11: // GETPID
		return 4, true
	case 12: // GETVAL
		return 5, true
	case 13: // GETALL
		return 6, true
	case 14: // GETNCNT
		return 3, true
	case 15: // GETZCNT
		return 7, true
	case 16: // SETVAL
		return 8, true
	case 17: // SETALL
		return 9, true
	}
	return 0, false
}

// SemctlTakesArgument reports whether a Linux semctl command reads its last argument.
//
//go:nosplit
func SemctlTakesArgument(linux uintptr) bool {
	return linux == 13 || linux == 16 || linux == 17
}

const (
	microsPerSecond = 1000000
	nanosPerMicro   = 1000
	// futexWaitMax is the longest wait one Apple call takes, in microseconds.
	futexWaitMax = 1<<32 - 1
)

// FutexWaitMicros returns the microseconds one Apple wait takes for the time
// left. A wait of zero microseconds waits forever there, so time that is
// left is never zero. The second result is the time left after that wait.
//
//go:nosplit
func FutexWaitMicros(nanos int64) (micros uint32, rest int64) {
	if nanos <= 0 {
		return 0, 0
	}
	whole := (nanos + nanosPerMicro - 1) / nanosPerMicro
	if whole > futexWaitMax {
		return futexWaitMax, nanos - futexWaitMax*nanosPerMicro
	}
	return uint32(whole), 0
}
