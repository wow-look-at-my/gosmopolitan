// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && arm64

// Where the /proc files get their numbers on a macOS host: libproc, sysctl and the Mach host calls.

package syscall

import _ "unsafe" // for the declarations with no body

// Implemented in the runtime (runtime/prochost_cosmo_arm64.go), which is the only package that can reach Apple's libc.
func cosmoProcPidinfo(pid, flavor int32, arg uint64, buf []byte) (count int, errno int32)
func cosmoProcPidpath(pid int32, buf []byte) (count int, errno int32)
func cosmoProcName(pid int32, buf []byte) (count int, errno int32)
func cosmoProcListpids(pids []int32) (count int, errno int32)
func cosmoHostCPULoad(ticks []uint32) (processors int, ok bool)
func cosmoHostVMInfo(info []uint32) (words int, ok bool)
func cosmoHostTimebase() (numer, denom uint32, ok bool)
func cosmoFdPath(fd int32, buf []byte) (errno int32)
func cosmoSysctlByName(name []byte, out []byte) (count int, ok bool)

// libproc's flavors and the size of what each writes, from XNU's
// sys/proc_info.h.
const (
	appleProcListFds       = 1
	appleProcBSDInfo       = 3
	appleProcTaskInfo      = 4
	appleProcVnodePathInfo = 9

	appleProcBSDInfoSize       = 136
	appleProcTaskInfoSize      = 96
	appleProcVnodePathInfoSize = 2352
	appleProcFdInfoSize        = 8
	// appleVnodeInfoSize is the vnode_info ahead of each path in a proc_vnodepathinfo.
	appleVnodeInfoSize = 152
	appleMaxPathLen    = 1024
	// appleProcPathMax is PROC_PIDPATHINFO_MAXSIZE.
	appleProcPathMax = 4 * appleMaxPathLen
)

// The process states of XNU's sys/proc.h.
const (
	appleSIDL  = 1
	appleSSTOP = 4
	appleSZOMB = 5
)

// The sysctl names read below, from XNU's sys/sysctl.h.
const (
	appleCTLKern = 1
	appleCTLVM   = 2
	appleCTLHW   = 6

	appleKernBoottime  = 21
	appleKernProcargs2 = 49
	appleVMLoadavg     = 2
	appleVMSwapusage   = 5
	appleHWPagesize    = 7
	appleHWMemsize     = 24
)

// appleNoDevice is NODEV, the terminal of a process that has none.
const appleNoDevice = 0xffffffff

// appleVMInfoWords is HOST_VM_INFO64_COUNT, the size of a vm_statistics64 in 32-bit words.
const appleVMInfoWords = 38

// appleMaxProcessors bounds the tick table one read asks for.
const appleMaxProcessors = 1024

type appleProcHost struct{}

// procHostNow is the host this process runs on.
func procHostNow() procHost { return appleProcHost{} }

// appleErrno turns the errno of a failed libproc call into the Errno a /proc reader sees.
func appleErrno(errno int32) Errno {
	switch Errno(errno) {
	case 0, ESRCH:
		return ESRCH
	case EPERM, EACCES:
		return EACCES
	}
	return Errno(errno)
}

// appleSysctl reads a sysctl of a size not known ahead.
func appleSysctl(mib ...uint32) ([]byte, bool) {
	size, ok := cosmoDarwinSysctl(mib, nil)
	if !ok || size <= 0 {
		return nil, false
	}
	// A value can grow between both calls.
	buf := make([]byte, size+size/8+64)
	got, ok := cosmoDarwinSysctl(mib, buf)
	if !ok {
		return nil, false
	}
	return buf[:got], true
}

func (appleProcHost) self() int { return Getpid() }

func (appleProcHost) pageSize() int { return Getpagesize() }

func (appleProcHost) pids() ([]int, Errno) {
	count, errno := cosmoProcListpids(nil)
	if count <= 0 {
		return nil, appleErrno(errno)
	}
	raw := make([]int32, count+64)
	count, errno = cosmoProcListpids(raw)
	if count <= 0 {
		return nil, appleErrno(errno)
	}
	count = min(count, len(raw))
	pids := make([]int, 0, count)
	for _, pid := range raw[:count] {
		if pid > 0 {
			pids = append(pids, int(pid))
		}
	}
	// The kernel answers newest first. A directory lists them in order.
	for idx := 1; idx < len(pids); idx++ {
		for back := idx; back > 0 && pids[back-1] > pids[back]; back-- {
			pids[back-1], pids[back] = pids[back], pids[back-1]
		}
	}
	return pids, 0
}

func (host appleProcHost) process(pid int) (procProcess, Errno) {
	var info [appleProcBSDInfoSize]byte
	count, errno := cosmoProcPidinfo(int32(pid), appleProcBSDInfo, 0, info[:])
	if count != len(info) {
		return procProcess{}, appleErrno(errno)
	}
	// The layout is proc_bsdinfo. The short name is at a set value and the long one at a set value.
	name := appleString(info[64:96])
	if name == "" {
		name = appleString(info[48:64])
	}
	process := procProcess{
		pid:       pid,
		name:      name,
		state:     'S',
		ppid:      int(appleUint32(info[:], 16)),
		euid:      appleUint32(info[:], 20),
		egid:      appleUint32(info[:], 24),
		uid:       appleUint32(info[:], 28),
		gid:       appleUint32(info[:], 32),
		suid:      appleUint32(info[:], 36),
		sgid:      appleUint32(info[:], 40),
		pgid:      int(appleUint32(info[:], 100)),
		tty:       appleUint32(info[:], 108),
		tpgid:     int(int32(appleUint32(info[:], 112))),
		nice:      int(int32(appleUint32(info[:], 116))),
		startSec:  int64(appleUint64(info[:], 120)),
		startUsec: int64(appleUint64(info[:], 128)),
	}
	if process.tty == appleNoDevice {
		process.tty = 0
	}
	switch appleUint32(info[:], 4) {
	case appleSIDL:
		process.state = 'I'
	case appleSSTOP:
		process.state = 'T'
	case appleSZOMB:
		process.state = 'Z'
	default:
		// XNU calls every live process runnable. The count of its threads that run says more.
		if task, failure := host.task(pid); failure == 0 && task.running > 0 {
			process.state = 'R'
		}
	}
	return process, 0
}

func (appleProcHost) task(pid int) (procTask, Errno) {
	var info [appleProcTaskInfoSize]byte
	count, errno := cosmoProcPidinfo(int32(pid), appleProcTaskInfo, 0, info[:])
	if count != len(info) {
		return procTask{}, appleErrno(errno)
	}
	// libproc reports CPU time in the kernel's own units on this architecture.
	numer, denom, ok := cosmoHostTimebase()
	if !ok {
		return procTask{}, EIO
	}
	nanos := func(units uint64) uint64 {
		return units/uint64(denom)*uint64(numer) + units%uint64(denom)*uint64(numer)/uint64(denom) }
	return procTask{
		virtual:     appleUint64(info[:], 0),
		resident:    appleUint64(info[:], 8),
		userNanos:   nanos(appleUint64(info[:], 16)),
		systemNanos: nanos(appleUint64(info[:], 24)),
		faults:      uint64(appleUint32(info[:], 52)),
		pageins:     uint64(appleUint32(info[:], 56)),
		threads:     int(appleUint32(info[:], 84)),
		running:     int(appleUint32(info[:], 88)),
	}, 0
}

// cmdline is the arguments of a process, each ended by a zero byte, as
// Linux writes them. KERN_PROCARGS2 answers a count, the path of the
// program, padding, the arguments and then the environment.
func (appleProcHost) cmdline(pid int) ([]byte, Errno) {
	raw, ok := appleSysctl(appleCTLKern, appleKernProcargs2, uint32(pid))
	if !ok || len(raw) < 4 {
		return nil, EACCES
	}
	return appleProcargs(raw), 0
}

// vnodePath reads the working directory of a process, or its root directory.
func (appleProcHost) vnodePath(pid int, offset int) (string, Errno) {
	info := make([]byte, appleProcVnodePathInfoSize)
	count, errno := cosmoProcPidinfo(int32(pid), appleProcVnodePathInfo, 0, info)
	if count != len(info) {
		return "", appleErrno(errno)
	}
	return appleString(info[offset : offset+appleMaxPathLen]), 0
}

func (host appleProcHost) cwd(pid int) (string, Errno) {
	return host.vnodePath(pid, appleVnodeInfoSize)
}

func (host appleProcHost) root(pid int) (string, Errno) {
	path, failure := host.vnodePath(pid, 2*appleVnodeInfoSize+appleMaxPathLen)
	if failure == 0 && path == "" {
		// A process that never changed its root reports no path for it.
		path = "/"
	}
	return path, failure
}

func (appleProcHost) exe(pid int) (string, Errno) {
	buf := make([]byte, appleProcPathMax)
	count, errno := cosmoProcPidpath(int32(pid), buf)
	if count <= 0 {
		return "", appleErrno(errno)
	}
	return string(buf[:min(count, len(buf))]), 0
}

func (host appleProcHost) fds() ([]int, Errno) {
	pid := int32(host.self())
	size, errno := cosmoProcPidinfo(pid, appleProcListFds, 0, nil)
	if size <= 0 {
		return nil, appleErrno(errno)
	}
	raw := make([]byte, size+32*appleProcFdInfoSize)
	size, errno = cosmoProcPidinfo(pid, appleProcListFds, 0, raw)
	if size <= 0 {
		return nil, appleErrno(errno)
	}
	size = min(size, len(raw))
	fds := make([]int, 0, size/appleProcFdInfoSize)
	for offset := 0; offset+appleProcFdInfoSize <= size; offset += appleProcFdInfoSize {
		fds = append(fds, int(int32(appleUint32(raw, offset))))
	}
	return fds, 0
}

func (appleProcHost) fdPath(fd int) (string, Errno) {
	buf := make([]byte, appleMaxPathLen)
	if errno := cosmoFdPath(int32(fd), buf); errno != 0 {
		// A descriptor that is not open, or one that names no file.
		return "", ENOENT
	}
	return appleString(buf), 0
}

// cpus is the ticks of each processor.
func (appleProcHost) cpus() ([]procCPU, Errno) {
	ticks := make([]uint32, appleMaxProcessors*4)
	processors, ok := cosmoHostCPULoad(ticks)
	if !ok || processors <= 0 {
		return nil, EIO
	}
	processors = min(processors, appleMaxProcessors)
	cpus := make([]procCPU, processors)
	for idx := range cpus {
		row := ticks[idx*4:]
		cpus[idx] = procCPU{user: uint64(row[0]), system: uint64(row[1]), idle: uint64(row[2]), nice: uint64(row[3])}
	}
	return cpus, 0
}

func (appleProcHost) bootTime() (int64, Errno) {
	var boot [16]byte
	if got, ok := cosmoDarwinSysctl([]uint32{appleCTLKern, appleKernBoottime}, boot[:]); !ok || got < 8 {
		return 0, EIO
	}
	return int64(appleUint64(boot[:], 0)), 0
}

func (appleProcHost) now() (sec int64, nsec int64) {
	var now Timeval
	if err := Gettimeofday(&now); err != nil {
		return 0, 0
	}
	return now.Sec, now.Usec * 1000
}

// loadavg reads struct loadavg: fixed-point averages and, after padding, their scale.
func (appleProcHost) loadavg() ([3]uint64, Errno) {
	var load [3]uint64
	var raw [24]byte
	if got, ok := cosmoDarwinSysctl([]uint32{appleCTLVM, appleVMLoadavg}, raw[:]); !ok || got < len(raw) {
		return load, EIO
	}
	scale := appleUint64(raw[:], 16)
	if scale == 0 {
		return load, EIO
	}
	for idx := range load {
		load[idx] = uint64(appleUint32(raw[:], idx*4)) * 100 / scale
	}
	return load, 0
}

// memory reads the host's page counts. The words are vm_statistics64. The words free at a set value. The words
// also free active at a set value, inactive at a set value and the file-backed count at a set value.
func (appleProcHost) memory() (procMemory, Errno) {
	var total [8]byte
	if got, ok := cosmoDarwinSysctl([]uint32{appleCTLHW, appleHWMemsize}, total[:]); !ok || got != len(total) {
		return procMemory{}, EIO
	}
	var page [4]byte
	if got, ok := cosmoDarwinSysctl([]uint32{appleCTLHW, appleHWPagesize}, page[:]); !ok || got != len(page) {
		return procMemory{}, EIO
	}
	words := make([]uint32, appleVMInfoWords)
	if got, ok := cosmoHostVMInfo(words); !ok || got < appleVMInfoWords {
		return procMemory{}, EIO
	}
	// struct xsw_usage: the total, the free and the used bytes of swap.
	var swap [32]byte
	if got, ok := cosmoDarwinSysctl([]uint32{appleCTLVM, appleVMSwapusage}, swap[:]); !ok || got < 24 {
		return procMemory{}, EIO
	}
	pageBytes := uint64(appleUint32(page[:], 0))
	return procMemory{
		total:     appleUint64(total[:], 0),
		free:      uint64(words[0]) * pageBytes,
		available: (uint64(words[0]) + uint64(words[2])) * pageBytes,
		cached:    uint64(words[34]) * pageBytes,
		active:    uint64(words[1]) * pageBytes,
		inactive:  uint64(words[2]) * pageBytes,
		swapTotal: appleUint64(swap[:], 0),
		swapFree:  appleUint64(swap[:], 8),
	}, 0
}

func (appleProcHost) interfaces() ([]procInterface, Errno) {
	table, err := RouteRIB(NET_RT_IFLIST2, 0)
	if err != nil {
		return nil, procErrno(err)
	}
	return appleInterfaces(table), 0
}

var appleCPUBrand = []byte("machdep.cpu.brand_string\x00")

func (appleProcHost) cpuModel() string {
	buf := make([]byte, 128)
	count, ok := cosmoSysctlByName(appleCPUBrand, buf)
	if !ok {
		return ""
	}
	return appleString(buf[:min(count, len(buf))])
}

func (appleProcHost) kernel() (sysname, release, hostname string) {
	var uts Utsname
	if err := Uname(&uts); err != nil {
		return "", "", ""
	}
	return appleString(uts.Sysname[:]), appleString(uts.Release[:]), appleString(uts.Nodename[:])
}
