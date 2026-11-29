// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package syscall

import "unsafe"

// Exports for procfs_cosmo_test.go, which has to live in package syscall_test.

// ProcFakeHost answers fixed numbers.
type ProcFakeHost struct{}

func (ProcFakeHost) self() int        { return 7 }
func (ProcFakeHost) pageSize() int    { return 16384 }
func (ProcFakeHost) cpuModel() string { return "Test CPU" }

func (ProcFakeHost) pids() ([]int, Errno) { return []int{1, 3, 7}, 0 }

func (ProcFakeHost) process(pid int) (procProcess, Errno) {
	switch pid {
	case 1:
		return procProcess{pid: 1, name: "launchd", state: 'S'}, 0
	case 3:
		return procProcess{}, EACCES
	case 7:
		return procProcess{
			pid: 7, ppid: 1, pgid: 7, name: "a-name-of-twenty-char", state: 'R',
			uid: 501, euid: 502, suid: 503, gid: 20, egid: 21, sgid: 22,
			tty: 0x10000003, tpgid: 7, nice: 5, startSec: 1000100, startUsec: 250000,
		}, 0
	}
	return procProcess{}, ESRCH
}

func (ProcFakeHost) task(pid int) (procTask, Errno) {
	if pid != 7 {
		return procTask{}, EACCES
	}
	return procTask{
		virtual: 4 << 30, resident: 32 << 20, userNanos: 1500000000, systemNanos: 250000000,
		threads: 9, running: 1, faults: 1000, pageins: 40,
	}, 0
}

func (ProcFakeHost) cmdline(pid int) ([]byte, Errno) {
	if pid != 7 {
		return nil, EACCES
	}
	return []byte("prog\x00-flag\x00"), 0
}

func (ProcFakeHost) cwd(pid int) (string, Errno) {
	if pid != 7 {
		return "", EACCES
	}
	return "/work/dir", 0
}

func (ProcFakeHost) root(pid int) (string, Errno) { return "/", 0 }
func (ProcFakeHost) exe(pid int) (string, Errno)  { return "/bin/prog", 0 }
func (ProcFakeHost) fds() ([]int, Errno)          { return []int{0, 1, 2, 5}, 0 }

func (ProcFakeHost) fdPath(fd int) (string, Errno) {
	if fd != 5 {
		return "", ENOENT
	}
	return "/work/dir/file", 0
}

func (ProcFakeHost) cpus() ([]procCPU, Errno) {
	return []procCPU{{user: 100, nice: 1, system: 50, idle: 800}, {user: 200, nice: 2, system: 60, idle: 700}}, 0
}

func (ProcFakeHost) bootTime() (int64, Errno)    { return 1000000, 0 }
func (ProcFakeHost) now() (int64, int64)         { return 1000250, 500000000 }
func (ProcFakeHost) loadavg() ([3]uint64, Errno) { return [3]uint64{123, 45, 6}, 0 }

func (ProcFakeHost) memory() (procMemory, Errno) {
	return procMemory{
		total: 16 << 30, free: 1 << 30, available: 6 << 30, cached: 3 << 30, active: 5 << 30, inactive: 5 << 30,
		swapTotal: 2 << 30, swapFree: 1 << 30,
	}, 0
}

func (ProcFakeHost) interfaces() ([]procInterface, Errno) {
	return []procInterface{{
		name: "lo0", rxBytes: 1000, rxPackets: 10, rxErrors: 1, rxDrops: 2, rxMulticast: 3,
		txBytes: 2000, txPackets: 20, txErrors: 4, collisions: 5,
	}}, 0
}

func (ProcFakeHost) kernel() (sysname, release, hostname string) {
	return "Darwin", "25.0.0", "host.local"
}

// ProcReadForTest is the text of a /proc file as host serves it.
func ProcReadForTest(host ProcFakeHost, path string) (string, Errno) {
	node, failure := procLookup(host, path)
	if failure != 0 {
		return "", failure
	}
	if node.kind != procKindFile {
		return "", EISDIR
	}
	text, failure := node.read()
	return string(text), failure
}

// ProcReadlinkForTest is the target of a /proc link.
func ProcReadlinkForTest(host ProcFakeHost, path string) (string, Errno) {
	node, failure := procLookup(host, path)
	if failure != 0 {
		return "", failure
	}
	buf := make([]byte, 256)
	count, failure := procReadlink(node, buf)
	return string(buf[:count]), failure
}

// ProcListForTest is the entries of a /proc directory, read the way getdents64 hands them over.
func ProcListForTest(host ProcFakeHost, path string, bufSize int) ([]string, Errno) {
	node, failure := procLookup(host, path)
	if failure != 0 {
		return nil, failure
	}
	if node.inside != nil {
		node = *node.inside
	}
	if node.kind != procKindDir {
		return nil, ENOTDIR
	}
	names, failure := node.names()
	if failure != 0 {
		return nil, failure
	}
	var listed []string
	buf := make([]byte, bufSize)
	next := 0
	for {
		count, after := procDirents(buf, names, next)
		if count == 0 {
			if after < len(names) {
				return listed, EINVAL
			}
			return listed, 0
		}
		next = after
		for record := buf[:count]; len(record) > 0; {
			length := int(record[16]) | int(record[17])<<8
			listed = append(listed, appleString(record[procDirentHeader:length]))
			record = record[length:]
		}
	}
}

// ProcOpenForTest opens a /proc path of host the way openat does.
func ProcOpenForTest(host ProcFakeHost, path string, flags int) (int, Errno) {
	node, failure := procLookup(host, path)
	if failure != 0 {
		return -1, failure
	}
	return procOpen(node, path, flags)
}

// ProcDirPathForTest makes a path absolute against an open /proc directory, as the path trap does.
func ProcDirPathForTest(fd int, name string) (string, bool) {
	raw := append([]byte(name), 0)
	return hostPathString(uintptr(fd), &raw[0])
}

// ProcDirReadForTest reads directory records from an open /proc directory through the getdents64 trap.
func ProcDirReadForTest(fd int, buf []byte) (int, Errno, bool) {
	count, _, failure, served := procDirSyscall(SYS_GETDENTS64, uintptr(fd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return int(count), failure, served
}

// ProcDirRewindForTest seeks an open /proc directory back to its start.
func ProcDirRewindForTest(fd int) (Errno, bool) {
	_, _, failure, served := procDirSyscall(SYS_LSEEK, uintptr(fd), 0, 0)
	return failure, served
}

// ProcDirTrapForTest reports whether a getdents64 on fd is this package's to serve.
func ProcDirTrapForTest(fd int) bool { return procDirTrap(SYS_GETDENTS64, uintptr(fd)) }

// RawCloseForTest closes fd with no trap in front of the kernel, which is how a descriptor goes away unseen.
func RawCloseForTest(fd int) { RawSyscall(SYS_CLOSE, uintptr(fd), 0, 0) }

// ProcModeForTest is the mode stat reports for a /proc path. follow is false for lstat.
func ProcModeForTest(host ProcFakeHost, path string, follow bool) (uint32, Errno) {
	node, failure := procLookup(host, path)
	if failure != 0 {
		return 0, failure
	}
	if node.kind == procKindLink && follow && node.inside == nil {
		// The target is a real file of the host.
		return S_IFLNK, 0
	}
	var stat Stat_t
	failure = procStat(host, node, follow, &stat)
	return uint32(stat.Mode), failure
}

// DevPtsHostPathForTest is the macOS path of a /dev/pts path, without its terminator.
func DevPtsHostPathForTest(path string) (string, bool) {
	host, ok := devPtsHostPath(path)
	if !ok {
		return "", false
	}
	return string(host[:len(host)-1]), true
}

// HostPathUnderForTest runs the nosplit prefix test the trap uses, on a Go string.
func HostPathUnderForTest(path, root string) bool {
	raw := append([]byte(path), 0)
	return hostPathUnder(uintptr(unsafe.Pointer(&raw[0])), root)
}

// AppleKinfoForTest is one process as appleKinfoProc reads it.
type AppleKinfoForTest struct {
	Pid, Ppid, Pgid, Tpgid, Nice int
	Name                         string
	State                        byte
	Uid, Euid, Suid              uint32
	Gid, Egid, Sgid              uint32
	Tty                          uint32
	StartSec, StartUsec          int64
}

func AppleKinfoProcForTest(raw []byte) (AppleKinfoForTest, bool) {
	process, ok := appleKinfoProc(raw)
	return AppleKinfoForTest{
		process.pid, process.ppid, process.pgid, process.tpgid, process.nice, process.name, process.state,
		process.uid, process.euid, process.suid, process.gid, process.egid, process.sgid, process.tty,
		process.startSec, process.startUsec,
	}, ok
}

var (
	AppleProcargsForTest = appleProcargs
	ProcPathForTest      = procPath
)

// AppleInterfaceForTest is one interface as appleInterfaces reads it.
type AppleInterfaceForTest struct {
	Name                                               string
	RxBytes, RxPackets, RxErrors, RxDrops, RxMulticast uint64
	TxBytes, TxPackets, TxErrors, Collisions           uint64
}

func AppleInterfacesForTest(table []byte) []AppleInterfaceForTest {
	var out []AppleInterfaceForTest
	for _, face := range appleInterfaces(table) {
		out = append(out, AppleInterfaceForTest{
			face.name, face.rxBytes, face.rxPackets, face.rxErrors, face.rxDrops, face.rxMulticast,
			face.txBytes, face.txPackets, face.txErrors, face.collisions,
		})
	}
	return out
}

const (
	AppleIfMsghdr2SizeForTest = appleIfMsghdr2Size
	AppleIfData64AtForTest    = appleIfData64At
)

// PollFdForTest is Linux's struct pollfd.
type PollFdForTest struct {
	Fd      int32
	Events  int16
	Revents int16
}

// DarwinPollForTest runs the select-backed ppoll. Linux's pselect6 reads the same sets, so it runs on a Linux host too.
func DarwinPollForTest(fds []PollFdForTest, timeout *Timespec) (int, Errno) {
	var first *pollFd
	if len(fds) > 0 {
		first = (*pollFd)(unsafe.Pointer(&fds[0]))
	}
	found, _, failure := darwinPoll(first, len(fds), timeout)
	return int(found), failure
}

// Exports for xcalls_cosmo_test.go: the emulation of statx and sysinfo, on a host that has both.

type StatxForTest = linuxStatx

func StatxOverStatForTest(dirfd int, path *byte, flags int, mask uint32, out *StatxForTest) Errno {
	return statxOverStat(dirfd, path, flags, mask, out)
}

func HostSysinfoForTest(host procHost, out *Sysinfo_t) Errno { return hostSysinfo(host, out) }

const SysStatxForTest = sysStatx

// Exports for the tests of filerange_cosmo.go.

func CopyFileRangeForTest(from int, fromAt *int64, to int, toAt *int64, length int, flags uintptr) (int, Errno) {
	copied, errno := copyFileRange(from, fromAt, to, toAt, length, flags)
	return int(copied), errno
}

func CloseRangeForTest(host procHost, first, last uint32, flags uintptr) Errno {
	return closeRangeOf(host, first, last, flags)
}

// ProcFdsHost is ProcFakeHost with a list of descriptors of the test's own.
type ProcFdsHost struct {
	ProcFakeHost
	Fds []int
}

func (host ProcFdsHost) fds() ([]int, Errno) { return host.Fds, 0 }
