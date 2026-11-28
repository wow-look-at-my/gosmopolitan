// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// The /proc files a host with no proc filesystem serves, in the text Linux writes.

package syscall

import "internal/strconv"

// A program written for Linux reads the host through /proc. A macOS host has
// no such tree, so this file answers the paths below from what that host does
// report (procfs_apple_cosmo_arm64.go). Each file carries the text Linux
// writes, so a parser reads it unchanged.
//
// A field the host has no number for is left out. Where the format allows it.
// /proc/stat has no ctxt, intr, processes or procs_running line. A field with
// a fixed position carries zero instead. docs/PLATFORM-STATUS.md lists each.

// procHost is what a host reports. A method answers with the Errno a
// reader of the matching /proc file on Linux can see.
type procHost interface {
	self() int
	pids() ([]int, Errno)
	// process answers ESRCH for a pid no process has.
	process(pid int) (procProcess, Errno)
	// task answers EACCES for a process of another user.
	task(pid int) (procTask, Errno)
	cmdline(pid int) ([]byte, Errno)
	cwd(pid int) (string, Errno)
	root(pid int) (string, Errno)
	exe(pid int) (string, Errno)
	// fds and fdPath describe this process alone.
	fds() ([]int, Errno)
	fdPath(fd int) (string, Errno)
	cpus() ([]procCPU, Errno)
	bootTime() (int64, Errno)
	now() (sec int64, nsec int64)
	// loadavg is those load averages in hundredths.
	loadavg() ([3]uint64, Errno)
	memory() (procMemory, Errno)
	interfaces() ([]procInterface, Errno)
	pageSize() int
	cpuModel() string
	kernel() (sysname, release, hostname string)
}

// procProcess is the identity of one process.
type procProcess struct {
	pid, ppid, pgid int
	// name is the short command name.
	name string
	// state is the letter Linux writes: R, S, T, Z or I.
	state           byte
	uid, euid, suid uint32
	gid, egid, sgid uint32
	// tty is the controlling terminal in the host's own device encoding. Zero is none.
	tty   uint32
	tpgid int
	nice  int
	// startSec and startUsec are the wall-clock time the process started.
	startSec, startUsec int64
}

// procTask is what a process uses.
type procTask struct {
	virtual, resident      uint64
	userNanos, systemNanos uint64
	threads, running       int
	faults, pageins        uint64
}

// procCPU is the time one processor spent in each state, in ticks of procTicksPerSecond.
type procCPU struct {
	user, nice, system, idle uint64
}

// procMemory is the host's memory, in bytes.
type procMemory struct {
	total, free, available, cached, active, inactive uint64
	swapTotal, swapFree                              uint64
}

// procInterface is the traffic of one network interface since boot.
type procInterface struct {
	name                                               string
	rxBytes, rxPackets, rxErrors, rxDrops, rxMulticast uint64
	txBytes, txPackets, txErrors, collisions           uint64
}

// procTicksPerSecond is USER_HZ, the unit of every time in /proc/stat and /proc/<pid>/stat.
const procTicksPerSecond = 100

// procCommMax is the longest name /proc/<pid>/comm holds on Linux, TASK_COMM_LEN less its terminator.
const procCommMax = 15

const (
	procKindFile = iota
	procKindDir
	procKindLink
)

// procNode is what one path under /proc names.
type procNode struct {
	kind int
	// read is the text of a file.
	read func() ([]byte, Errno)
	// link is the target of a symbolic link.
	link func() (string, Errno)
	// names is the entries of a directory.
	names func() ([]string, Errno)
	// inside is the directory a link inside /proc leads to. Only /proc/self has one.
	inside *procNode
}

// procPath reports whether name is /proc or a path below it.
func procPath(name string) bool {
	return len(name) >= len(procRoot) && name[:len(procRoot)] == procRoot &&
		(len(name) == len(procRoot) || name[len(procRoot)] == '/')
}

// procSplit cuts the part of a path after /proc into its elements. It reports
// false for a path with a dot-dot element, which this file does not resolve.
func procSplit(name string) ([]string, bool) {
	var parts []string
	rest := name[len(procRoot):]
	for len(rest) > 0 {
		end := 0
		for end < len(rest) && rest[end] != '/' {
			end++
		}
		part := rest[:end]
		if part == ".." {
			return nil, false
		}
		if part != "" && part != "." {
			parts = append(parts, part)
		}
		if end == len(rest) {
			break
		}
		rest = rest[end+1:]
	}
	return parts, true
}

// procLookup finds what a path under /proc names. A path nothing serves is ENOENT, as it is on Linux.
func procLookup(host procHost, name string) (procNode, Errno) {
	parts, ok := procSplit(name)
	if !ok {
		return procNode{}, ENOENT
	}
	if len(parts) == 0 {
		return procDir(func() ([]string, Errno) { return procRootNames(host) }), 0
	}
	if parts[0] == "self" {
		pid := host.self()
		if len(parts) == 1 {
			inside, failure := procLookupPid(host, pid, nil)
			if failure != 0 {
				return procNode{}, failure
			}
			return procNode{kind: procKindLink, inside: &inside,
				link: func() (string, Errno) { return strconv.Itoa(pid), 0 }}, 0
		}
		return procLookupPid(host, pid, parts[1:])
	}
	if pid, ok := procAtoi(parts[0]); ok {
		return procLookupPid(host, pid, parts[1:])
	}
	return procLookupHost(host, parts)
}

func procFile(read func() ([]byte, Errno)) procNode {
	return procNode{kind: procKindFile, read: read}
}

func procDir(names func() ([]string, Errno)) procNode {
	return procNode{kind: procKindDir, names: names}
}

func procLink(link func() (string, Errno)) procNode {
	return procNode{kind: procKindLink, link: link}
}

func procFixedNames(names ...string) func() ([]string, Errno) {
	return func() ([]string, Errno) { return names, 0 }
}

// procHostFiles is the files directly in /proc that describe the whole host.
var procHostFiles = []string{"cpuinfo", "loadavg", "meminfo", "net", "self", "stat", "sys", "uptime"}

// procPidFiles is the entries of /proc/<pid>.
var procPidFiles = []string{"cmdline", "comm", "cwd", "exe", "fd", "net", "root", "stat", "status"}

func procRootNames(host procHost) ([]string, Errno) {
	pids, failure := host.pids()
	if failure != 0 {
		return nil, failure
	}
	names := append([]string(nil), procHostFiles...)
	for _, pid := range pids {
		names = append(names, strconv.Itoa(pid))
	}
	return names, 0
}

// procLookupHost finds a path that describes the whole host.
func procLookupHost(host procHost, parts []string) (procNode, Errno) {
	switch parts[0] {
	case "stat", "meminfo", "loadavg", "uptime", "cpuinfo":
		if len(parts) != 1 {
			return procNode{}, ENOTDIR
		}
		file := parts[0]
		return procFile(func() ([]byte, Errno) { return procHostText(host, file) }), 0
	case "net":
		return procLookupNet(host, parts[1:])
	case "sys":
		return procLookupSys(host, parts[1:])
	}
	return procNode{}, ENOENT
}

func procHostText(host procHost, file string) ([]byte, Errno) {
	switch file {
	case "stat":
		return procStatText(host)
	case "meminfo":
		return procMeminfoText(host)
	case "loadavg":
		return procLoadavgText(host)
	case "uptime":
		return procUptimeText(host)
	}
	return procCpuinfoText(host)
}

func procLookupNet(host procHost, parts []string) (procNode, Errno) {
	if len(parts) == 0 {
		return procDir(procFixedNames("dev")), 0
	}
	if len(parts) == 1 && parts[0] == "dev" {
		return procFile(func() ([]byte, Errno) { return procNetDevText(host) }), 0
	}
	return procNode{}, ENOENT
}

// procSysKernel is the files of /proc/sys/kernel this host can answer.
var procSysKernel = []string{"hostname", "osrelease", "ostype"}

func procLookupSys(host procHost, parts []string) (procNode, Errno) {
	if len(parts) == 0 {
		return procDir(procFixedNames("kernel")), 0
	}
	if parts[0] != "kernel" {
		return procNode{}, ENOENT
	}
	if len(parts) == 1 {
		return procDir(procFixedNames(procSysKernel...)), 0
	}
	if len(parts) != 2 {
		return procNode{}, ENOENT
	}
	file := parts[1]
	for _, known := range procSysKernel {
		if known != file {
			continue
		}
		return procFile(func() ([]byte, Errno) {
			sysname, release, hostname := host.kernel()
			text := hostname
			switch file {
			case "osrelease":
				text = release
			case "ostype":
				text = sysname
			}
			return []byte(text + "\n"), 0
		}), 0
	}
	return procNode{}, ENOENT
}

// procLookupPid finds a path below /proc/<pid>. A pid no process has is ENOENT.
// A pid the host lists and will not describe to this reader is still a
// directory, as it is on Linux.
func procLookupPid(host procHost, pid int, parts []string) (procNode, Errno) {
	process, failure := host.process(pid)
	if failure != 0 {
		if failure == ESRCH {
			return procNode{}, ENOENT
		}
		// The host lists this pid and will not describe it to this reader.
		return procLookupUnreadable(host, pid, parts, failure)
	}
	if len(parts) == 0 {
		return procDir(procFixedNames(procPidFiles...)), 0
	}
	if parts[0] == "fd" {
		return procLookupFd(host, pid, parts[1:])
	}
	if parts[0] == "net" {
		return procLookupNet(host, parts[1:])
	}
	if len(parts) != 1 {
		return procNode{}, ENOENT
	}
	switch parts[0] {
	case "comm":
		return procFile(func() ([]byte, Errno) { return []byte(procComm(process.name) + "\n"), 0 }), 0
	case "cmdline":
		return procFile(func() ([]byte, Errno) { return host.cmdline(pid) }), 0
	case "stat":
		return procFile(func() ([]byte, Errno) { return procPidStatText(host, process) }), 0
	case "status":
		return procFile(func() ([]byte, Errno) { return procPidStatusText(host, process) }), 0
	case "cwd":
		return procLink(func() (string, Errno) { return host.cwd(pid) }), 0
	case "root":
		return procLink(func() (string, Errno) { return host.root(pid) }), 0
	case "exe":
		return procLink(func() (string, Errno) { return host.exe(pid) }), 0
	}
	return procNode{}, ENOENT
}

// procLookupUnreadable serves what a pid directory holds when the host lists
// the pid. It refuses to describe the process, as macOS does for a process of
// another user. The directory and the names every process has stay, and the
// files that would carry the process's own numbers answer the refusal.
func procLookupUnreadable(host procHost, pid int, parts []string, refusal Errno) (procNode, Errno) {
	if len(parts) == 0 {
		return procDir(procFixedNames(procPidFiles...)), 0
	}
	if parts[0] == "fd" {
		return procLookupFd(host, pid, parts[1:])
	}
	if parts[0] == "net" {
		return procLookupNet(host, parts[1:])
	}
	if len(parts) != 1 {
		return procNode{}, ENOENT
	}
	for _, known := range procPidFiles {
		if known == parts[0] {
			return procNode{}, refusal
		}
	}
	return procNode{}, ENOENT
}

// procLookupFd finds a path below /proc/<pid>/fd. A host tells a process
// its own descriptors and no other process's.
func procLookupFd(host procHost, pid int, parts []string) (procNode, Errno) {
	if pid != host.self() {
		return procNode{}, EACCES
	}
	if len(parts) == 0 {
		return procDir(func() ([]string, Errno) {
			fds, failure := host.fds()
			if failure != 0 {
				return nil, failure
			}
			names := make([]string, len(fds))
			for idx, fd := range fds {
				names[idx] = strconv.Itoa(fd)
			}
			return names, 0
		}), 0
	}
	fd, ok := procAtoi(parts[0])
	if !ok || len(parts) != 1 {
		return procNode{}, ENOENT
	}
	return procLink(func() (string, Errno) { return host.fdPath(fd) }), 0
}

// procComm cuts a name to the length Linux keeps in comm.
func procComm(name string) string {
	if len(name) > procCommMax {
		return name[:procCommMax]
	}
	return name
}

// procText builds one file's text.
type procText []byte

func (text *procText) str(value string) { *text = append(*text, value...) }

func (text *procText) num(value uint64) { *text = append(*text, strconv.FormatUint(value, 10)...) }

func (text *procText) int(value int) { *text = append(*text, strconv.Itoa(value)...) }

// padded writes value in a field of at least width, with spaces on the left.
func (text *procText) padded(value string, width int) {
	for pad := len(value); pad < width; pad++ {
		*text = append(*text, ' ')
	}
	text.str(value)
}

// hundredths writes value, a count of hundredths, as a decimal with places.
func (text *procText) hundredths(value uint64) {
	text.num(value / 100)
	text.str(".")
	if value%100 < 10 {
		text.str("0")
	}
	text.num(value % 100)
}

// procStatText is /proc/stat: the processor times and the boot time.
func procStatText(host procHost) ([]byte, Errno) {
	cpus, failure := host.cpus()
	if failure != 0 {
		return nil, failure
	}
	boot, failure := host.bootTime()
	if failure != 0 {
		return nil, failure
	}
	var all procCPU
	for _, cpu := range cpus {
		all.user += cpu.user
		all.nice += cpu.nice
		all.system += cpu.system
		all.idle += cpu.idle
	}
	var text procText
	text.str("cpu ")
	text.cpu(all)
	for idx, cpu := range cpus {
		text.str("cpu")
		text.int(idx)
		text.cpu(cpu)
	}
	text.str("btime ")
	text.num(uint64(boot))
	text.str("\n")
	return text, 0
}

// cpu writes those times of one cpu line. The host counts some of them.
// It does not count the others apart, so they are zero.
func (text *procText) cpu(cpu procCPU) {
	for _, ticks := range []uint64{cpu.user, cpu.nice, cpu.system, cpu.idle} {
		text.str(" ")
		text.num(ticks)
	}
	text.str(" 0 0 0 0 0 0\n")
}

// procMeminfoText is /proc/meminfo.
func procMeminfoText(host procHost) ([]byte, Errno) {
	memory, failure := host.memory()
	if failure != 0 {
		return nil, failure
	}
	var text procText
	for _, line := range []struct {
		key   string
		bytes uint64
	}{
		{"MemTotal:", memory.total},
		{"MemFree:", memory.free},
		{"MemAvailable:", memory.available},
		{"Cached:", memory.cached},
		{"Active:", memory.active},
		{"Inactive:", memory.inactive},
		{"SwapTotal:", memory.swapTotal},
		{"SwapFree:", memory.swapFree},
	} {
		text.str(line.key)
		text.padded(strconv.FormatUint(line.bytes/1024, 10), 24-len(line.key))
		text.str(" kB\n")
	}
	return text, 0
}

// procLoadavgText is /proc/loadavg. The host does not count the tasks that
// can run, so the fourth field names the reader alone. It keeps no last pid,
// so the fifth is zero.
func procLoadavgText(host procHost) ([]byte, Errno) {
	load, failure := host.loadavg()
	if failure != 0 {
		return nil, failure
	}
	pids, failure := host.pids()
	if failure != 0 {
		return nil, failure
	}
	var text procText
	for _, average := range load {
		text.hundredths(average)
		text.str(" ")
	}
	text.str("1/")
	text.int(len(pids))
	text.str(" 0\n")
	return text, 0
}

// procUptimeText is /proc/uptime: the seconds since boot, and the seconds every processor together sat idle.
func procUptimeText(host procHost) ([]byte, Errno) {
	boot, failure := host.bootTime()
	if failure != 0 {
		return nil, failure
	}
	cpus, failure := host.cpus()
	if failure != 0 {
		return nil, failure
	}
	sec, nsec := host.now()
	up := uint64(0)
	if sec >= boot {
		up = uint64(sec-boot)*100 + uint64(nsec)/10000000
	}
	var idle uint64
	for _, cpu := range cpus {
		idle += cpu.idle
	}
	var text procText
	text.hundredths(up)
	text.str(" ")
	text.hundredths(idle * 100 / procTicksPerSecond)
	text.str("\n")
	return text, 0
}

// procCpuinfoText is /proc/cpuinfo: one block for each processor, with both fields every host can fill.
func procCpuinfoText(host procHost) ([]byte, Errno) {
	cpus, failure := host.cpus()
	if failure != 0 {
		return nil, failure
	}
	model := host.cpuModel()
	var text procText
	for idx := range cpus {
		text.str("processor\t: ")
		text.int(idx)
		text.str("\n")
		if model != "" {
			text.str("model name\t: ")
			text.str(model)
			text.str("\n")
		}
		text.str("\n")
	}
	return text, 0
}

// procNetDevText is /proc/net/dev.
func procNetDevText(host procHost) ([]byte, Errno) {
	interfaces, failure := host.interfaces()
	if failure != 0 {
		return nil, failure
	}
	var text procText
	text.str("Inter-|   Receive                                                |  Transmit\n")
	text.str(" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n")
	for _, face := range interfaces {
		text.padded(face.name, 6)
		text.str(":")
		for _, count := range []uint64{
			face.rxBytes, face.rxPackets, face.rxErrors, face.rxDrops, 0, 0, 0, face.rxMulticast,
			face.txBytes, face.txPackets, face.txErrors, 0, 0, face.collisions, 0, 0,
		} {
			text.str(" ")
			text.num(count)
		}
		text.str("\n")
	}
	return text, 0
}

// procStateNames is the word Linux writes after each state letter in status.
var procStateNames = map[byte]string{'R': "running", 'S': "sleeping", 'T': "stopped", 'Z': "zombie", 'I': "idle"}

// procPidStatText is /proc/<pid>/stat: the fifty-two fields of one line. A
// field this host has no number for is zero. A process of another user
// shows its identity and zero for what it uses.
func procPidStatText(host procHost, process procProcess) ([]byte, Errno) {
	task, failure := host.task(process.pid)
	if failure != 0 {
		task = procTask{}
	}
	boot, failure := host.bootTime()
	if failure != 0 {
		return nil, failure
	}
	started := (process.startSec-boot)*procTicksPerSecond + process.startUsec/(1000000/procTicksPerSecond)
	if started < 0 {
		started = 0
	}
	minor := uint64(0)
	if task.faults > task.pageins {
		minor = task.faults - task.pageins
	}
	nanosPerTick := uint64(1000000000 / procTicksPerSecond)
	var text procText
	text.int(process.pid)
	text.str(" (")
	text.str(procComm(process.name))
	text.str(") ")
	text.str(string(process.state))
	fields := []int64{
		int64(process.ppid), int64(process.pgid), 0, int64(process.tty), int64(process.tpgid), 0,
		int64(minor), 0, int64(task.pageins), 0,
		int64(task.userNanos / nanosPerTick), int64(task.systemNanos / nanosPerTick), 0, 0,
		int64(20 + process.nice), int64(process.nice), int64(task.threads), 0, started,
		int64(task.virtual), int64(task.resident / uint64(host.pageSize())),
	}
	for _, field := range fields {
		text.str(" ")
		text.str(strconv.Itoa(int(field)))
	}
	for count := len(fields) + 3; count < 52; count++ {
		text.str(" 0")
	}
	text.str("\n")
	return text, 0
}

// procPidStatusText is /proc/<pid>/status. The lines about what the process
// uses are left out for a process of another user.
func procPidStatusText(host procHost, process procProcess) ([]byte, Errno) {
	var text procText
	text.str("Name:\t")
	text.str(procComm(process.name))
	text.str("\nState:\t")
	text.str(string(process.state))
	text.str(" (")
	text.str(procStateNames[process.state])
	text.str(")\nTgid:\t")
	text.int(process.pid)
	text.str("\nPid:\t")
	text.int(process.pid)
	text.str("\nPPid:\t")
	text.int(process.ppid)
	text.str("\nUid:")
	for _, id := range []uint32{process.uid, process.euid, process.suid, process.euid} {
		text.str("\t")
		text.num(uint64(id))
	}
	text.str("\nGid:")
	for _, id := range []uint32{process.gid, process.egid, process.sgid, process.egid} {
		text.str("\t")
		text.num(uint64(id))
	}
	text.str("\n")
	task, failure := host.task(process.pid)
	if failure != 0 {
		return text, 0
	}
	text.str("VmSize:\t")
	text.padded(strconv.FormatUint(task.virtual/1024, 10), 8)
	text.str(" kB\nVmRSS:\t")
	text.padded(strconv.FormatUint(task.resident/1024, 10), 8)
	text.str(" kB\nThreads:\t")
	text.int(task.threads)
	text.str("\n")
	return text, 0
}
