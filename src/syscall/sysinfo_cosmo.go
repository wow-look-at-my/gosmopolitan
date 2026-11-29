// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// sysinfo on a macOS host, from the readings /proc is served from.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

const sysinfoLoadShift = 16

// darwinSysinfoTrap reports whether trap is sysinfo on a host with none.
//
//go:nosplit
func darwinSysinfoTrap(trap uintptr) bool {
	return trap == SYS_SYSINFO && cosmo.Darwin()
}

// darwinSysinfoSyscall serves a trapped sysinfo. The struct may be on the
// caller's stack, and the work below can grow that stack.
//
//go:nosplit
func darwinSysinfoSyscall(buf uintptr) (r1, r2 uintptr, err Errno) {
	return epollResult(0, hostSysinfo(procHostNow(), (*Sysinfo_t)(unsafe.Pointer(buf))))
}

// hostSysinfo fills what sysinfo reports from a host's readings. The host
// counts no shared and no buffer memory, so those stay zero. Memory is in
// bytes.
func hostSysinfo(host procHost, out *Sysinfo_t) Errno {
	if out == nil {
		return EFAULT
	}
	if host == nil {
		return ENOSYS
	}
	boot, failure := host.bootTime()
	if failure != 0 {
		return failure
	}
	load, failure := host.loadavg()
	if failure != 0 {
		return failure
	}
	memory, failure := host.memory()
	if failure != 0 {
		return failure
	}
	pids, failure := host.pids()
	if failure != 0 {
		return failure
	}
	*out = Sysinfo_t{}
	if now, _ := host.now(); now > boot {
		out.Uptime = now - boot
	}
	for idx, hundredths := range load {
		out.Loads[idx] = hundredths << sysinfoLoadShift / 100
	}
	out.Totalram, out.Freeram = memory.total, memory.free
	out.Totalswap, out.Freeswap = memory.swapTotal, memory.swapFree
	out.Procs = uint16(min(len(pids), 1<<16-1))
	out.Unit = 1
	return 0
}
