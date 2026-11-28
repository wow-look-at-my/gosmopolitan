// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// The Apple calls behind the /proc files the syscall package serves on a macOS host.

package runtime

import "unsafe"

// The Apple calls behind the /proc files the syscall package serves on a
// macOS host (syscall/procfs_apple_cosmo_arm64.go). libproc and the Mach host
// calls live in libSystem, so dlsym finds each.
var cosmoProcHost struct {
	pidinfo       uintptr
	pidpath       uintptr
	name          uintptr
	listallpids   uintptr
	hostSelf      uintptr
	processorInfo uintptr
	statistics64  uintptr
	deallocate    uintptr
	taskSelf      uintptr
	timebaseInfo  uintptr
	// host is the port mach_host_self answered. Every call of that function adds a reference, so it is asked one time.
	host uint32
}

var (
	dlsymNameProcPidinfo     = []byte("proc_pidinfo\x00")
	dlsymNameProcPidpath     = []byte("proc_pidpath\x00")
	dlsymNameProcName        = []byte("proc_name\x00")
	dlsymNameProcListallpids = []byte("proc_listallpids\x00")
	dlsymNameMachHostSelf    = []byte("mach_host_self\x00")
	dlsymNameProcessorInfo   = []byte("host_processor_info\x00")
	dlsymNameStatistics64    = []byte("host_statistics64\x00")
	dlsymNameVMDeallocate    = []byte("vm_deallocate\x00")
	dlsymNameMachTaskSelf    = []byte("mach_task_self_\x00")
	dlsymNameTimebaseInfo    = []byte("mach_timebase_info\x00")
)

// cosmoProcHostInit resolves the calls. osArchInit runs it, where dlsym is safe.
func cosmoProcHostInit() {
	cosmoProcHost.pidinfo = cosmoDlsym(&dlsymNameProcPidinfo[0])
	cosmoProcHost.pidpath = cosmoDlsym(&dlsymNameProcPidpath[0])
	cosmoProcHost.name = cosmoDlsym(&dlsymNameProcName[0])
	cosmoProcHost.listallpids = cosmoDlsym(&dlsymNameProcListallpids[0])
	cosmoProcHost.hostSelf = cosmoDlsym(&dlsymNameMachHostSelf[0])
	cosmoProcHost.processorInfo = cosmoDlsym(&dlsymNameProcessorInfo[0])
	cosmoProcHost.statistics64 = cosmoDlsym(&dlsymNameStatistics64[0])
	cosmoProcHost.deallocate = cosmoDlsym(&dlsymNameVMDeallocate[0])
	cosmoProcHost.taskSelf = cosmoDlsym(&dlsymNameMachTaskSelf[0])
	cosmoProcHost.timebaseInfo = cosmoDlsym(&dlsymNameTimebaseInfo[0])
	if cosmoProcHost.hostSelf != 0 {
		cosmoProcHost.host = uint32(cosmoLibcCall6(cosmoProcHost.hostSelf, 0, 0, 0, 0, 0, 0))
	}
}

// cosmoHostCall runs one libc call on the system stack and reports the
// result with the errno the call left, in Linux numbering.
//
//go:nosplit
func cosmoHostCall(fn, a1, a2, a3, a4, a5 uintptr) (result uintptr, errno int32) {
	systemstack(func() {
		result = cosmoLibcCall6(fn, a1, a2, a3, a4, a5, 0)
		errno = cosmoDarwinErrno()
	})
	return result, errno
}

// procHostBuffer is the address and the size of a buffer a libc call fills.
func procHostBuffer(buf []byte) (unsafe.Pointer, uintptr) {
	if len(buf) == 0 {
		return nil, 0
	}
	return unsafe.Pointer(&buf[0]), uintptr(len(buf))
}

// syscall_cosmoProcPidinfo is libproc's proc_pidinfo: one flavor of facts
// about a process, written into buf. It reports the bytes written. A count
// of zero or less is a failure, and errno says which.
//
//go:linkname syscall_cosmoProcPidinfo syscall.cosmoProcPidinfo
func syscall_cosmoProcPidinfo(pid, flavor int32, arg uint64, buf []byte) (count int, errno int32) {
	if __hostos != _HOSTXNU || cosmoProcHost.pidinfo == 0 {
		return 0, _ENOSYS
	}
	addr, size := procHostBuffer(buf)
	result, errno := cosmoHostCall(cosmoProcHost.pidinfo, uintptr(pid), uintptr(flavor), uintptr(arg), uintptr(addr), size)
	return int(int32(result)), errno
}

// syscall_cosmoProcPidpath is libproc's proc_pidpath: the path of the file a process runs.
//
//go:linkname syscall_cosmoProcPidpath syscall.cosmoProcPidpath
func syscall_cosmoProcPidpath(pid int32, buf []byte) (count int, errno int32) {
	if __hostos != _HOSTXNU || cosmoProcHost.pidpath == 0 {
		return 0, _ENOSYS
	}
	addr, size := procHostBuffer(buf)
	result, errno := cosmoHostCall(cosmoProcHost.pidpath, uintptr(pid), uintptr(addr), size, 0, 0)
	return int(int32(result)), errno
}

// syscall_cosmoProcName is libproc's proc_name: the name of a process.
//
//go:linkname syscall_cosmoProcName syscall.cosmoProcName
func syscall_cosmoProcName(pid int32, buf []byte) (count int, errno int32) {
	if __hostos != _HOSTXNU || cosmoProcHost.name == 0 {
		return 0, _ENOSYS
	}
	addr, size := procHostBuffer(buf)
	result, errno := cosmoHostCall(cosmoProcHost.name, uintptr(pid), uintptr(addr), size, 0, 0)
	return int(int32(result)), errno
}

// syscall_cosmoProcListpids is libproc's proc_listallpids. It fills pids and
// reports how many processes the host has, which can be more than pids holds.
//
//go:linkname syscall_cosmoProcListpids syscall.cosmoProcListpids
func syscall_cosmoProcListpids(pids []int32) (count int, errno int32) {
	if __hostos != _HOSTXNU || cosmoProcHost.listallpids == 0 {
		return 0, _ENOSYS
	}
	var addr unsafe.Pointer
	if len(pids) > 0 {
		addr = unsafe.Pointer(&pids[0])
	}
	result, errno := cosmoHostCall(cosmoProcHost.listallpids, uintptr(addr), uintptr(len(pids))*4, 0, 0, 0)
	return int(int32(result)), errno
}

// Mach's names for both tables read below, from mach/host_info.h and mach/processor_info.h.
const (
	machProcessorCPULoadInfo = 2
	machHostVMInfo64         = 4
	// machCPUStates is CPU_STATE_MAX: user, system, idle and nice ticks, in that order.
	machCPUStates = 4
)

// syscall_cosmoHostCPULoad is Mach's host_processor_info with
// PROCESSOR_CPU_LOAD_INFO. It copies each processor's tick counts into
// ticks, in Mach's order, and reports the number of processors. Mach hands
// the table over as fresh memory, which goes back before this returns.
//
//go:linkname syscall_cosmoHostCPULoad syscall.cosmoHostCPULoad
func syscall_cosmoHostCPULoad(ticks []uint32) (processors int, ok bool) {
	host := &cosmoProcHost
	if __hostos != _HOSTXNU || host.processorInfo == 0 || host.deallocate == 0 || host.taskSelf == 0 || host.host == 0 {
		return 0, false
	}
	var count, words uint32
	var table unsafe.Pointer
	result, _ := cosmoHostCall(host.processorInfo, uintptr(host.host), machProcessorCPULoadInfo,
		uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&table)), uintptr(unsafe.Pointer(&words)))
	if int32(result) != 0 || table == nil {
		return 0, false
	}
	have := min(int(words), int(count)*machCPUStates)
	copy(ticks, unsafe.Slice((*uint32)(table), have))
	task := *(*uint32)(unsafe.Pointer(host.taskSelf))
	cosmoHostCall(host.deallocate, uintptr(task), uintptr(table), uintptr(words)*4, 0, 0)
	return int(count), true
}

// syscall_cosmoHostVMInfo is Mach's host_statistics64 with HOST_VM_INFO64.
// It fills info, a vm_statistics64 as 32-bit words, and reports the words
// written.
//
//go:linkname syscall_cosmoHostVMInfo syscall.cosmoHostVMInfo
func syscall_cosmoHostVMInfo(info []uint32) (words int, ok bool) {
	host := &cosmoProcHost
	if __hostos != _HOSTXNU || host.statistics64 == 0 || host.host == 0 || len(info) == 0 {
		return 0, false
	}
	count := uint32(len(info))
	result, _ := cosmoHostCall(host.statistics64, uintptr(host.host), machHostVMInfo64,
		uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(&count)), 0)
	if int32(result) != 0 {
		return 0, false
	}
	return int(count), true
}

// syscall_cosmoHostTimebase is mach_timebase_info: the fraction that turns
// the kernel's time units into nanoseconds. libproc reports a process's CPU
// time in those units.
//
//go:linkname syscall_cosmoHostTimebase syscall.cosmoHostTimebase
func syscall_cosmoHostTimebase() (numer, denom uint32, ok bool) {
	if __hostos != _HOSTXNU || cosmoProcHost.timebaseInfo == 0 {
		return 0, 0, false
	}
	var info [2]uint32
	result, _ := cosmoHostCall(cosmoProcHost.timebaseInfo, uintptr(unsafe.Pointer(&info)), 0, 0, 0, 0)
	if int32(result) != 0 || info[1] == 0 {
		return 0, 0, false
	}
	return info[0], info[1], true
}

// appleFGetpath is fcntl's F_GETPATH: the path a descriptor was opened by.
const appleFGetpath = 50

// syscall_cosmoFdPath is fcntl(fd, F_GETPATH). The path ends at the
// first zero byte.
//
//go:linkname syscall_cosmoFdPath syscall.cosmoFdPath
func syscall_cosmoFdPath(fd int32, buf []byte) (errno int32) {
	if __hostos != _HOSTXNU || cosmoDarwinFcntlFn == 0 || len(buf) < 1024 {
		return _ENOSYS
	}
	var result uintptr
	systemstack(func() {
		// fcntl is variadic, so its third argument goes on the stack.
		result = cosmoLibcCallVariadic1(cosmoDarwinFcntlFn, uintptr(fd), appleFGetpath, uintptr(unsafe.Pointer(&buf[0])))
		errno = cosmoDarwinErrno()
	})
	if int32(result) == -1 {
		return errno
	}
	return 0
}

// syscall_cosmoSysctlByName is Apple's sysctlbyname for a read. name ends
// in a zero byte. It reports the bytes written.
//
//go:linkname syscall_cosmoSysctlByName syscall.cosmoSysctlByName
func syscall_cosmoSysctlByName(name []byte, out []byte) (count int, ok bool) {
	lib := __syslib
	if __hostos != _HOSTXNU || lib == nil || lib.version < 10 || lib.sysctlbyname == 0 || len(name) == 0 || name[len(name)-1] != 0 {
		return 0, false
	}
	addr, size := procHostBuffer(out)
	result, _ := cosmoHostCall(lib.sysctlbyname, uintptr(unsafe.Pointer(&name[0])), uintptr(addr),
		uintptr(unsafe.Pointer(&size)), 0, 0)
	if int32(result) != 0 {
		return 0, false
	}
	return int(size), true
}
