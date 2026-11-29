// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// The calls about a thread and its process that darwinXsysCall serves on a macOS host.

package cosmo

import "unsafe"

const (
	darwinEPERM = 1
	darwinESRCH = 3

	// syncRangeFlags is every flag sync_file_range takes.
	syncRangeFlags = 7
	// cpuMaskMax is the size of the largest CPU mask this file writes.
	cpuMaskMax = 128
)

var darwinCPUCountSysctl = [...]byte{'h', 'w', '.', 'n', 'c', 'p', 'u', 0}

// darwinSavedIds serves getresuid and getresgid. Apple has neither call,
// and proc_pidinfo is the one that reads the saved id of a process.
//
//go:nosplit
func darwinSavedIds(group bool, realp, effectivep, savedp uintptr) (r1, r2, errno uintptr) {
	if realp == 0 || effectivep == 0 || savedp == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	if darwinFns.ProcInfo == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	pid, _, _ := darwinCallNoError(darwinFns.Getpid)
	var info AppleProcessInfo
	size := unsafe.Sizeof(info)
	wrote := int32(darwinLibcCall6(darwinFns.ProcInfo, pid, appleProcessInfoFlavor, 0, uintptr(unsafe.Pointer(&info)), size, 0))
	if wrote != int32(size) {
		return ^uintptr(0), 0, darwinErrno()
	}
	realID, effective, saved := info.RealUser, info.User, info.SavedUser
	if group {
		realID, effective, saved = info.RealGroup, info.Group, info.SavedGroup
	}
	*(*uint32)(unsafe.Pointer(realp)) = realID
	*(*uint32)(unsafe.Pointer(effectivep)) = effective
	*(*uint32)(unsafe.Pointer(savedp)) = saved
	return 0, 0, 0
}

// darwinPrctl serves the options that name the calling thread. Linux
// answers EINVAL to an option it does not know, and so does this.
//
//go:nosplit
func darwinPrctl(option, argument uintptr) (r1, r2, errno uintptr) {
	if option != prctlSetName && option != prctlGetName {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if argument == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	var name [LinuxThreadNameSize]byte
	if option == prctlGetName {
		if darwinFns.Getname == 0 || darwinFns.PthreadSelf == 0 {
			return ^uintptr(0), 0, darwinENOSYS
		}
		self := darwinLibcCall6(darwinFns.PthreadSelf, 0, 0, 0, 0, 0, 0)
		if failure := int32(darwinLibcCall6(darwinFns.Getname, self, uintptr(unsafe.Pointer(&name[0])), LinuxThreadNameSize, 0, 0, 0)); failure != 0 {
			return ^uintptr(0), 0, xlatErrnoDarwin(uintptr(failure))
		}
		name[LinuxThreadNameSize-1] = 0
		*(*[LinuxThreadNameSize]byte)(unsafe.Pointer(argument)) = name
		return 0, 0, 0
	}
	if darwinFns.Setname == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	// Linux cuts a longer name. It reads no byte after the first zero byte.
	for at := uintptr(0); at < LinuxThreadNameSize-1; at++ {
		char := *(*byte)(unsafe.Pointer(argument + at))
		if char == 0 {
			break
		}
		name[at] = char
	}
	switch failure := int32(darwinLibcCall6(darwinFns.Setname, uintptr(unsafe.Pointer(&name[0])), 0, 0, 0, 0, 0)); failure {
	case 0:
		return 0, 0, 0
	case -1:
		return ^uintptr(0), 0, darwinErrno()
	default:
		return ^uintptr(0), 0, xlatErrnoDarwin(uintptr(failure))
	}
}

//go:nosplit
func darwinFaccessat2(dirfd, path, mode, flags uintptr) (r1, r2, errno uintptr) {
	appleFlags, ok := DarwinAccessFlags(flags)
	if !ok {
		return ^uintptr(0), 0, darwinEINVAL
	}
	return darwinCall(darwinFns.Faccessat, darwinXlatDirfd(dirfd), path, mode, appleFlags, 0, 0)
}

// darwinSyncFileRange writes the data of the whole file. Apple has no call
// for a part of one, and the whole file is no less than the caller asked.
//
//go:nosplit
func darwinSyncFileRange(fd, offset, length, flags uintptr) (r1, r2, errno uintptr) {
	if flags&^syncRangeFlags != 0 || int64(offset) < 0 || int64(length) < 0 {
		return ^uintptr(0), 0, darwinEINVAL
	}
	return darwinFdatasync(fd)
}

// darwinThreadKill serves tkill. The id of a thread is its pthread_t, which
// is what gettid returns on this host. pthread_kill returns the error itself.
//
//go:nosplit
func darwinThreadKill(thread, sig uintptr) (r1, r2, errno uintptr) {
	if darwinFns.ThreadKill == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	appleSig, ok := darwinXlatSignal(sig)
	if !ok {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if failure := int32(darwinLibcCall6(darwinFns.ThreadKill, thread, appleSig, 0, 0, 0, 0)); failure != 0 {
		return ^uintptr(0), 0, xlatErrnoDarwin(uintptr(failure))
	}
	return 0, 0, 0
}

// darwinTgkill serves tgkill for a thread of this process. Apple lets no
// process send a signal to a thread of another.
//
//go:nosplit
func darwinTgkill(process, thread, sig uintptr) (r1, r2, errno uintptr) {
	if self, _, _ := darwinCallNoError(darwinFns.Getpid); int32(process) != int32(self) {
		return ^uintptr(0), 0, darwinEPERM
	}
	return darwinThreadKill(thread, sig)
}

// darwinGetaffinity serves sched_getaffinity. Apple binds no process to a
// CPU, so the mask names every CPU of the host. The result is the size of
// the mask, as the Linux call returns it.
//
//go:nosplit
func darwinGetaffinity(pid, length, mask uintptr) (r1, r2, errno uintptr) {
	if mask == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	if darwinFns.SysctlName == 0 {
		return ^uintptr(0), 0, darwinENOSYS
	}
	if pid != 0 {
		// A signal of zero asks only if the process is there.
		if _, _, failure := darwinKill(pid, 0); failure == darwinESRCH {
			return ^uintptr(0), 0, darwinESRCH
		}
	}
	var cpus int32
	size := unsafe.Sizeof(cpus)
	if int32(darwinLibcCall6(darwinFns.SysctlName, uintptr(unsafe.Pointer(&darwinCPUCountSysctl[0])), uintptr(unsafe.Pointer(&cpus)), uintptr(unsafe.Pointer(&size)), 0, 0, 0)) == -1 {
		return ^uintptr(0), 0, darwinErrno()
	}
	var local [cpuMaskMax]byte
	room := len(local)
	if length < cpuMaskMax {
		room = int(length)
	}
	wrote, ok := DarwinCPUMask(local[:room], int(cpus))
	if !ok {
		return ^uintptr(0), 0, darwinEINVAL
	}
	for at := 0; at < wrote; at++ {
		*(*byte)(unsafe.Pointer(mask + uintptr(at))) = local[at]
	}
	return uintptr(wrote), 0, 0
}

// darwinSigpending serves rt_sigpending. The set takes Linux signal numbers.
//
//go:nosplit
func darwinSigpending(set, size uintptr) (r1, r2, errno uintptr) {
	if size != linuxSigsetSize {
		return ^uintptr(0), 0, darwinEINVAL
	}
	if set == 0 {
		return ^uintptr(0), 0, darwinEFAULT
	}
	var appleSet uint32
	if _, _, failure := darwinCallInt3(darwinFns.Sigpending, uintptr(unsafe.Pointer(&appleSet)), 0, 0); failure != 0 {
		return ^uintptr(0), 0, failure
	}
	*(*uint64)(unsafe.Pointer(set)) = sigmaskA2L(appleSet)
	return 0, 0, 0
}
