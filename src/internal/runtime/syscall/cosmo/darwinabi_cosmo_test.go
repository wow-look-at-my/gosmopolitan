// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package cosmo_test

import (
	"internal/runtime/syscall/cosmo"
	"io"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

// The darwin emulation's ABI translation (darwinabi_cosmo.go) is pure
// arithmetic over Apple's numbering, identical on both cosmo
// architectures, so these tests pin it on any host. The Linux CI leg
// runs them; a macOS run proves the dlsym wiring behind them.
//
// Ground truth: Linux RLIMIT_* is the asm-generic numbering
// (include/uapi/asm-generic/resource.h), Apple's is bsd/sys/resource.h.

func TestDarwinXlatResource(t *testing.T) {
	// Every Linux resource Apple can serve, and what it becomes.
	for _, tc := range []struct {
		name  string
		linux uintptr
		apple uintptr
	}{
		{"CPU", 0, 0},
		{"FSIZE", 1, 1},
		{"DATA", 2, 2},
		{"STACK", 3, 3},
		{"CORE", 4, 4},
		// Apple's RLIMIT_RSS is a synonym for RLIMIT_AS, so both distinct Linux resources share one Apple limit.
		{"RSS", 5, 5},
		{"NPROC", 6, 7},
		{"NOFILE", 7, 8},
		{"MEMLOCK", 8, 6},
		{"AS", 9, 5},
	} {
		got, ok := cosmo.XlatResourceForTest(tc.linux)
		if !ok {
			t.Errorf("RLIMIT_%s (%d): not translatable, want %d", tc.name, tc.linux, tc.apple)
			continue
		}
		if got != tc.apple {
			t.Errorf("RLIMIT_%s (%d): got Apple %d, want %d", tc.name, tc.linux, got, tc.apple)
		}
	}

	// RLIMIT_LOCKS and everything above it have no Apple counterpart.
	for res := uintptr(10); res <= 15; res++ {
		if _, ok := cosmo.XlatResourceForTest(res); ok {
			t.Errorf("Linux resource %d: translatable, want refused", res)
		}
	}
}

func TestDarwinRlimitInfinity(t *testing.T) {
	if cosmo.LinuxRlimInfinityTest != ^uint64(0) {
		t.Errorf("Linux RLIM_INFINITY = %#x, want %#x", cosmo.LinuxRlimInfinityTest, ^uint64(0))
	}
	if cosmo.AppleRlimInfinityTest != uint64(1)<<63-1 {
		t.Errorf("Apple RLIM_INFINITY = %#x, want %#x", cosmo.AppleRlimInfinityTest, uint64(1)<<63-1)
	}

	// The sentinel converts in both directions; an ordinary limit does not move.
	if got := cosmo.RlimitToLinuxForTest(cosmo.AppleRlimInfinityTest); got != cosmo.LinuxRlimInfinityTest {
		t.Errorf("Apple infinity -> Linux: got %#x, want %#x", got, uint64(cosmo.LinuxRlimInfinityTest))
	}
	if got := cosmo.RlimitToAppleForTest(cosmo.LinuxRlimInfinityTest); got != cosmo.AppleRlimInfinityTest {
		t.Errorf("Linux infinity -> Apple: got %#x, want %#x", got, uint64(cosmo.AppleRlimInfinityTest))
	}
	for _, v := range []uint64{0, 1, 256, 1 << 20} {
		if got := cosmo.RlimitToLinuxForTest(v); got != v {
			t.Errorf("Apple %d -> Linux: got %d, want unchanged", v, got)
		}
		if got := cosmo.RlimitToAppleForTest(v); got != v {
			t.Errorf("Linux %d -> Apple: got %d, want unchanged", v, got)
		}
	}
}

func TestDarwinXlatUtimeNsec(t *testing.T) {
	if got := cosmo.XlatUtimeNsecForTest(cosmo.LinuxUtimeNowForTest); got != cosmo.AppleUtimeNowForTest {
		t.Errorf("UTIME_NOW: got %d, want %d", got, cosmo.AppleUtimeNowForTest)
	}
	if got := cosmo.XlatUtimeNsecForTest(cosmo.LinuxUtimeOmitForTest); got != cosmo.AppleUtimeOmitForTest {
		t.Errorf("UTIME_OMIT: got %d, want %d", got, cosmo.AppleUtimeOmitForTest)
	}
	// A real nanosecond count passes through.
	for _, ns := range []int64{0, 1, 500, 999999999} {
		if got := cosmo.XlatUtimeNsecForTest(ns); got != ns {
			t.Errorf("nsec %d: got %d, want unchanged", ns, got)
		}
	}
}

func TestDarwinNiceBias(t *testing.T) {
	// The Linux getpriority syscall returns 20-nice so its result is
	// never negative. A caller on macOS must see the same number.
	if cosmo.NiceBiasForTest != 20 {
		t.Errorf("nice bias = %d, want 20", cosmo.NiceBiasForTest)
	}
}

// TestDarwinStructSizes pins the Apple struct layouts the syscall package
// allocates on the emulation's behalf. A mismatch here is a buffer the kernel
// overruns, so the sizes are asserted rather than assumed.
func TestDarwinStructSizes(t *testing.T) {
	var sf cosmo.DarwinStatfs
	if got := unsafe.Sizeof(sf); got != 2168 {
		t.Errorf("sizeof(DarwinStatfs) = %d, want 2168", got)
	}
	if got := unsafe.Offsetof(sf.Fsid); got != 48 {
		t.Errorf("offsetof(DarwinStatfs.Fsid) = %d, want 48", got)
	}
	if got := unsafe.Offsetof(sf.Flags); got != 64 {
		t.Errorf("offsetof(DarwinStatfs.Flags) = %d, want 64", got)
	}
	if got := unsafe.Offsetof(sf.Mntonname); got != 88 {
		t.Errorf("offsetof(DarwinStatfs.Mntonname) = %d, want 88", got)
	}
	if got := unsafe.Offsetof(sf.Fstypename); got != 72 {
		t.Errorf("offsetof(DarwinStatfs.Fstypename) = %d, want 72", got)
	}
	if got := unsafe.Offsetof(sf.Mntfromname); got != 1112 {
		t.Errorf("offsetof(DarwinStatfs.Mntfromname) = %d, want 1112", got)
	}
	if got := unsafe.Offsetof(sf.FlagsExt); got != 2136 {
		t.Errorf("offsetof(DarwinStatfs.FlagsExt) = %d, want 2136", got)
	}

	var un cosmo.DarwinUtsname
	if got := unsafe.Sizeof(un); got != 1280 {
		t.Errorf("sizeof(DarwinUtsname) = %d, want 1280", got)
	}
	if got := unsafe.Offsetof(un.Machine); got != 4*256 {
		t.Errorf("offsetof(DarwinUtsname.Machine) = %d, want %d", got, 4*256)
	}

	// Both rusage structs are the same many bytes, which is what makes the difference easy to miss.
	var dru cosmo.DarwinRusage
	var lru cosmo.LinuxRusage
	if got := unsafe.Sizeof(dru); got != 144 {
		t.Errorf("sizeof(DarwinRusage) = %d, want 144", got)
	}
	if got := unsafe.Sizeof(lru); got != 144 {
		t.Errorf("sizeof(LinuxRusage) = %d, want 144", got)
	}
	if got := unsafe.Sizeof(cosmo.DarwinTimeval{}); got != 16 {
		t.Errorf("sizeof(DarwinTimeval) = %d, want 16", got)
	}
	if got := unsafe.Offsetof(dru.Maxrss); got != 32 {
		t.Errorf("offsetof(DarwinRusage.Maxrss) = %d, want 32", got)
	}
	if got := unsafe.Offsetof(lru.Maxrss); got != 32 {
		t.Errorf("offsetof(LinuxRusage.Maxrss) = %d, want 32", got)
	}
}

// TestDarwinRusageToLinux pins the thing the conversion has to get right. The
// microseconds survive the width change, and every counter after the timevals
// lands in the same field it started in. A memcpy would pass a size check and
// fail this.
func TestDarwinRusageToLinux(t *testing.T) {
	src := cosmo.DarwinRusage{
		Utime:  cosmo.DarwinTimeval{Sec: 12, Usec: 999999},
		Stime:  cosmo.DarwinTimeval{Sec: 34, Usec: 1},
		Maxrss: 1, Ixrss: 2, Idrss: 3, Isrss: 4,
		Minflt: 5, Majflt: 6, Nswap: 7, Inblock: 8,
		Oublock: 9, Msgsnd: 10, Msgrcv: 11, Nsignals: 12,
		Nvcsw: 13, Nivcsw: 14,
	}
	var dst cosmo.LinuxRusage
	cosmo.DarwinRusageToLinux(&src, &dst)

	if dst.Utime.Sec != 12 || dst.Utime.Usec != 999999 {
		t.Errorf("Utime = %d.%06d, want 12.999999", dst.Utime.Sec, dst.Utime.Usec)
	}
	if dst.Stime.Sec != 34 || dst.Stime.Usec != 1 {
		t.Errorf("Stime = %d.%06d, want 34.000001", dst.Stime.Sec, dst.Stime.Usec)
	}
	for i, pair := range []struct {
		name      string
		got, want int64
	}{
		{"Maxrss", dst.Maxrss, 1}, {"Ixrss", dst.Ixrss, 2},
		{"Idrss", dst.Idrss, 3}, {"Isrss", dst.Isrss, 4},
		{"Minflt", dst.Minflt, 5}, {"Majflt", dst.Majflt, 6},
		{"Nswap", dst.Nswap, 7}, {"Inblock", dst.Inblock, 8},
		{"Oublock", dst.Oublock, 9}, {"Msgsnd", dst.Msgsnd, 10},
		{"Msgrcv", dst.Msgrcv, 11}, {"Nsignals", dst.Nsignals, 12},
		{"Nvcsw", dst.Nvcsw, 13}, {"Nivcsw", dst.Nivcsw, 14},
	} {
		if pair.got != pair.want {
			t.Errorf("field %d (%s) = %d, want %d", i, pair.name, pair.got, pair.want)
		}
	}
}

// TestDarwinXlatIoctl pins the request numbers against the tree's own
// tables. An ioctl request encodes direction and argument size, so
// both systems number even the calls they share differently. A
// request forwarded unchanged does not fail, it asks the kernel for
// whatever operation happens to carry that number there.
// The numbers here are the ones in syscall/zerrors_linux_arm64.go and
// syscall/zerrors_darwin_arm64.go, written out a second time.
func TestDarwinXlatIoctlSameLayout(t *testing.T) {
	for _, tc := range []struct {
		name         string
		linux, apple uintptr
	}{
		{"TIOCEXCL", 0x540c, 0x2000740d},
		{"TIOCNXCL", 0x540d, 0x2000740e},
		{"TIOCOUTQ", 0x5411, 0x40047473},
		{"TIOCSTI", 0x5412, 0x80017472},
		{"TIOCMGET", 0x5415, 0x4004746a},
		{"TIOCMBIS", 0x5416, 0x8004746c},
		{"TIOCMBIC", 0x5417, 0x8004746b},
		{"TIOCMSET", 0x5418, 0x8004746d},
		{"TIOCPKT", 0x5420, 0x80047470},
		{"TIOCSBRK", 0x5427, 0x2000747b},
		{"TIOCCBRK", 0x5428, 0x2000747a},
	} {
		got, ok := cosmo.DarwinXlatIoctl(tc.linux)
		if !ok {
			t.Errorf("%s (%#x): not served", tc.name, tc.linux)
			continue
		}
		if got != tc.apple {
			t.Errorf("%s: %#x -> %#x, want %#x", tc.name, tc.linux, got, tc.apple)
		}
	}

	// These take a value or go through fcntl, so no Apple request stands for one.
	for _, tc := range []struct {
		name string
		req  uintptr
	}{
		{"TCSBRK", 0x5409}, {"TCXONC", 0x540a}, {"TCFLSH", 0x540b},
		{"FIONBIO", 0x5421}, {"FIONCLEX", 0x5450}, {"FIOCLEX", 0x5451},
	} {
		if got, ok := cosmo.DarwinXlatIoctl(tc.req); ok {
			t.Errorf("%s (%#x) passes through as %#x", tc.name, tc.req, got)
		}
	}
}

func TestDarwinQueueSelector(t *testing.T) {
	for linux, apple := range []uintptr{1, 2, 3} {
		got, ok := cosmo.DarwinQueueSelector(uintptr(linux))
		if !ok || got != apple {
			t.Errorf("queue %d -> %d, %v, want %d", linux, got, ok, apple)
		}
	}
	if got, ok := cosmo.DarwinQueueSelector(3); ok {
		t.Errorf("queue 3 is not a Linux selector, but maps to %d", got)
	}
}

func TestDarwinMsyncFlags(t *testing.T) {
	for _, tc := range []struct {
		name         string
		linux, apple uintptr
	}{
		{"none", 0, 0},
		{"MS_ASYNC", 0x1, 0x1},
		{"MS_INVALIDATE", 0x2, 0x2},
		{"MS_SYNC", 0x4, 0x10},
		{"MS_SYNC|MS_INVALIDATE", 0x6, 0x12},
	} {
		got, ok := cosmo.DarwinMsyncFlags(tc.linux)
		if !ok || got != tc.apple {
			t.Errorf("%s: %#x -> %#x, %v, want %#x", tc.name, tc.linux, got, ok, tc.apple)
		}
	}
	// Apple's MS_SYNC is a bit Linux does not define.
	if got, ok := cosmo.DarwinMsyncFlags(0x10); ok {
		t.Errorf("flag 0x10 is not a Linux msync flag, but maps to %#x", got)
	}
}

func TestDarwinFallocatePlan(t *testing.T) {
	const page = 4096
	for _, tc := range []struct {
		name                               string
		mode, offset, length, size, blocks int64
		grow                               int64
		resize                             bool
		errno                              uintptr
	}{
		{"a new file grows to the range", 0, 0, 8 * page, 0, 0, 8 * page, true, 0},
		{"a range past the end grows the file", 0, page, 3 * page, 2 * page, 16, 2 * page, true, 0},
		{"keep-size allocates and leaves the length", 1, 0, 8 * page, page, 8, 7 * page, false, 0},
		{"a range inside a whole file asks nothing", 0, 0, page, 2 * page, 16, 0, false, 0},
		{"a range inside a file with a hole is refused", 0, 0, page, 4 * page, 8, 0, false, 95},
		{"a range past a hole is not refused", 0, 4 * page, page, 4 * page, 8, page, true, 0},
		{"a punched hole is refused", 3, 0, page, 2 * page, 16, 0, false, 95},
		{"a negative offset is refused", 0, -1, page, 0, 0, 0, false, 22},
		{"an empty range is refused", 0, 0, 0, 0, 0, 0, false, 22},
		{"a range past the largest offset is refused", 0, 1<<63 - 1, page, 0, 0, 0, false, 27},
	} {
		grow, resize, errno := cosmo.DarwinFallocatePlan(tc.mode, tc.offset, tc.length, tc.size, tc.blocks)
		if grow != tc.grow || resize != tc.resize || errno != tc.errno {
			t.Errorf("%s: got grow %d, resize %v, errno %d, want %d, %v, %d",
				tc.name, grow, resize, errno, tc.grow, tc.resize, tc.errno)
		}
	}
}

func TestDarwinMsgFlags(t *testing.T) {
	for _, tc := range []struct {
		name         string
		linux, apple uintptr
	}{
		{"none", 0, 0},
		{"MSG_OOB", 0x1, 0x1},
		{"MSG_PEEK", 0x2, 0x2},
		{"MSG_DONTROUTE", 0x4, 0x4},
		{"MSG_DONTWAIT", 0x40, 0x80},
		{"MSG_EOR", 0x80, 0x8},
		{"MSG_WAITALL", 0x100, 0x40},
		{"MSG_NOSIGNAL is dropped", 0x4000, 0},
		{"MSG_PEEK|MSG_DONTWAIT|MSG_NOSIGNAL", 0x4042, 0x82},
	} {
		got, ok := cosmo.DarwinMsgFlags(tc.linux)
		if !ok || got != tc.apple {
			t.Errorf("%s: %#x -> %#x, %v, want %#x", tc.name, tc.linux, got, ok, tc.apple)
		}
	}
	for _, refused := range []uintptr{0x20, 0x8000, 0x2000, 0x40000000} {
		if got, ok := cosmo.DarwinMsgFlags(refused); ok {
			t.Errorf("flag %#x has no Apple flag, but maps to %#x", refused, got)
		}
	}
}

func TestDarwinPtySignal(t *testing.T) {
	for _, tc := range []struct {
		name         string
		linux, apple uintptr
	}{
		{"SIGINT", 2, 2},
		{"SIGQUIT", 3, 3},
		{"SIGTSTP", 20, 18},
	} {
		got, ok := cosmo.DarwinPtySignal(tc.linux)
		if !ok || got != tc.apple {
			t.Errorf("%s: %d -> %d, %v, want %d", tc.name, tc.linux, got, ok, tc.apple)
		}
	}
	for _, refused := range []uintptr{0, 1, 9, 15, 18, 28} {
		if got, ok := cosmo.DarwinPtySignal(refused); ok {
			t.Errorf("Linux refuses signal %d on a pty, but it maps to %d", refused, got)
		}
	}
}

func TestDarwinFlowAction(t *testing.T) {
	for linux, apple := range []uintptr{1, 2, 3, 4} {
		got, ok := cosmo.DarwinFlowAction(uintptr(linux))
		if !ok || got != apple {
			t.Errorf("action %d -> %d, %v, want %d", linux, got, ok, apple)
		}
	}
	if got, ok := cosmo.DarwinFlowAction(4); ok {
		t.Errorf("action 4 is not a Linux action, but maps to %d", got)
	}
}

func TestDarwinXlatIoctl(t *testing.T) {
	for _, tc := range []struct {
		name         string
		linux, apple uintptr
	}{
		{"TIOCSCTTY", cosmo.LinuxTIOCSCTTYForTest, cosmo.AppleTIOCSCTTYForTest},
		{"TIOCGPGRP", cosmo.LinuxTIOCGPGRPForTest, cosmo.AppleTIOCGPGRPForTest},
		{"TIOCSPGRP", cosmo.LinuxTIOCSPGRPForTest, cosmo.AppleTIOCSPGRPForTest},
		{"TIOCGWINSZ", cosmo.LinuxTIOCGWINSZForTest, cosmo.AppleTIOCGWINSZForTest},
		{"TIOCSWINSZ", cosmo.LinuxTIOCSWINSZForTest, cosmo.AppleTIOCSWINSZForTest},
		{"TIOCNOTTY", cosmo.LinuxTIOCNOTTYForTest, cosmo.AppleTIOCNOTTYForTest},
	} {
		got, ok := cosmo.DarwinXlatIoctl(tc.linux)
		if !ok {
			t.Errorf("%s (%#x): not served", tc.name, tc.linux)
			continue
		}
		if got != tc.apple {
			t.Errorf("%s: %#x -> %#x, want %#x", tc.name, tc.linux, got, tc.apple)
		}
	}

	// The pty trio is already Apple's and comes back unchanged, for a
	// caller that passes Apple's own. Linux's pair is not in this table:
	// TIOCGPTN asks for a NUMBER where Apple answers TIOCPTYGNAME with a
	// NAME, so darwinPtyIoctl serves it.
	for _, tc := range []struct {
		name string
		req  uintptr
	}{
		{"TIOCPTYGRANT", cosmo.AppleTIOCPTYGRANTForTest},
		{"TIOCPTYUNLK", cosmo.AppleTIOCPTYUNLKForTest},
		{"TIOCPTYGNAME", cosmo.AppleTIOCPTYGNAMEForTest},
		{"SIOCGIFFLAGS", cosmo.AppleSIOCGIFFLAGSForTest},
		{"SIOCSIFFLAGS", cosmo.AppleSIOCSIFFLAGSForTest},
		{"CTLIOCGINFO", cosmo.AppleCTLIOCGINFOForTest},
	} {
		got, ok := cosmo.DarwinXlatIoctl(tc.req)
		if !ok {
			t.Errorf("%s (%#x): not served, so ptySlave answers ENOSYS", tc.name, tc.req)
			continue
		}
		if got != tc.req {
			t.Errorf("%s: %#x -> %#x, want it unchanged", tc.name, tc.req, got)
		}
	}

	// The termios requests are served by their own table, because their argument
	// is a struct that has to be converted rather than passed along. This must
	// not claim them.
	for _, req := range []uintptr{
		cosmo.LinuxTCGETSForTest, cosmo.LinuxTCSETSForTest, 0,
		0x2000745f, // an unlisted BSD _IO request in the same 't' group
	} {
		if _, ok := cosmo.DarwinXlatIoctl(req); ok {
			t.Errorf("request %#x reported as served by the plain table; it is not", req)
		}
	}
}

// TestSyscallTIOCRequestsAreLinuxNumbers ties the requests the syscall
// package exports to the Linux numbers the emulation translates from. A
// pty library (github.com/creack/pty, hinshun/vt10x) passes them to a bare
// SYS_IOCTL.
func TestSyscallTIOCRequestsAreLinuxNumbers(t *testing.T) {
	for _, tc := range []struct {
		name          string
		exported, std uintptr
	}{
		{"TIOCSCTTY", syscall.TIOCSCTTY, cosmo.LinuxTIOCSCTTYForTest},
		{"TIOCGPGRP", syscall.TIOCGPGRP, cosmo.LinuxTIOCGPGRPForTest},
		{"TIOCSPGRP", syscall.TIOCSPGRP, cosmo.LinuxTIOCSPGRPForTest},
		{"TIOCGWINSZ", syscall.TIOCGWINSZ, cosmo.LinuxTIOCGWINSZForTest},
		{"TIOCSWINSZ", syscall.TIOCSWINSZ, cosmo.LinuxTIOCSWINSZForTest},
		{"TIOCNOTTY", syscall.TIOCNOTTY, cosmo.LinuxTIOCNOTTYForTest},
	} {
		if tc.exported != tc.std {
			t.Errorf("syscall.%s = %#x, the emulation translates %#x", tc.name, tc.exported, tc.std)
		}
	}

	// Linux numbers a pty by index and Apple by name. No single Apple request answers either of these, so the plain
	// table must not claim them: darwinPtyIoctl serves both over Apple's trio.
	for _, tc := range []struct {
		name string
		req  uintptr
		want uintptr
	}{
		{"TIOCGPTN", syscall.TIOCGPTN, cosmo.LinuxTIOCGPTNForTest},
		{"TIOCSPTLCK", syscall.TIOCSPTLCK, cosmo.LinuxTIOCSPTLCKForTest},
	} {
		if tc.req != tc.want {
			t.Errorf("syscall.%s = %#x, the emulation serves %#x", tc.name, tc.req, tc.want)
		}
		if got, ok := cosmo.DarwinXlatIoctl(tc.req); ok {
			t.Errorf("%s (%#x) translated to %#x by the plain table; no one Apple request answers it", tc.name, tc.req, got)
		}
	}
}

// TestDarwinPtyNumber pins both directions between Linux's pty number and
// Apple's pty name. TIOCGPTN reads the number out of the name, and
// /dev/pts/<number> is opened under the name again.
func TestDarwinPtyNumber(t *testing.T) {
	for _, tc := range []struct {
		name   string
		number uint32
		ok     bool
	}{
		{"/dev/ttys000", 0, true},
		{"/dev/ttys003", 3, true},
		{"/dev/ttys042", 42, true},
		{"/dev/ttys999", 999, true},
		{"/dev/ttys1000", 1000, true},
		{"/dev/ttys", 0, false},
		{"/dev/ttys00x", 0, false},
		{"/dev/ttyp3", 0, false},
		{"/dev/pts/3", 0, false},
		{"", 0, false},
		{"/dev/ttys0000000000", 0, false},
	} {
		var buf [cosmo.DarwinPtyNameSize]byte
		copy(buf[:], tc.name)
		number, ok := cosmo.DarwinPtyNumber(&buf)
		if ok != tc.ok || number != tc.number {
			t.Errorf("DarwinPtyNumber(%q) = %d, %v, want %d, %v", tc.name, number, ok, tc.number, tc.ok)
		}
		if !tc.ok {
			continue
		}
		var path [32]byte
		length := cosmo.DarwinPtyPath(path[:], tc.number)
		if got := string(path[:length]); got != tc.name {
			t.Errorf("DarwinPtyPath(%d) = %q, want %q", tc.number, got, tc.name)
		}
	}

	// A name with no terminator is not a name.
	var full [cosmo.DarwinPtyNameSize]byte
	copy(full[:], "/dev/ttys")
	for idx := len("/dev/ttys"); idx < len(full); idx++ {
		full[idx] = '1'
	}
	if number, ok := cosmo.DarwinPtyNumber(&full); ok {
		t.Errorf("DarwinPtyNumber of an unterminated name = %d, want it refused", number)
	}
	if length := cosmo.DarwinPtyPath(make([]byte, 4), 3); length != 0 {
		t.Errorf("DarwinPtyPath into a short buffer wrote %d bytes, want 0", length)
	}
}

// TestDarwinXlatTermiosIoctl pins the termios requests, from the same tables.
func TestDarwinXlatTermiosIoctl(t *testing.T) {
	for _, tc := range []struct {
		name         string
		linux, apple uintptr
	}{
		{"TCGETS", cosmo.LinuxTCGETSForTest, cosmo.AppleTIOCGETAForTest},
		{"TCSETS", cosmo.LinuxTCSETSForTest, cosmo.AppleTIOCSETAForTest},
		{"TCSETSW", cosmo.LinuxTCSETSWForTest, cosmo.AppleTIOCSETAWForTest},
		{"TCSETSF", cosmo.LinuxTCSETSFForTest, cosmo.AppleTIOCSETAFForTest},
	} {
		got, ok := cosmo.XlatTermiosIoctlForTest(tc.linux)
		if !ok {
			t.Errorf("%s (%#x): not served", tc.name, tc.linux)
			continue
		}
		if got != tc.apple {
			t.Errorf("%s: %#x -> %#x, want %#x", tc.name, tc.linux, got, tc.apple)
		}
	}
	if _, ok := cosmo.XlatTermiosIoctlForTest(cosmo.LinuxTIOCGWINSZForTest); ok {
		t.Error("TIOCGWINSZ reported as a termios request; it is not")
	}
}

// TestDarwinTermiosSizes pins both struct shapes. The Linux one is the
// 36-byte struct the TCGETS ioctl reads and writes, NOT x/sys/unix's larger
// Termios: writing the extra speed fields would run past a caller that
// allocated what the kernel fills.
func TestDarwinTermiosSizes(t *testing.T) {
	if got := unsafe.Sizeof(cosmo.DarwinTermios{}); got != 72 {
		t.Errorf("sizeof(DarwinTermios) = %d, want 72", got)
	}
	if got := unsafe.Sizeof(cosmo.LinuxTermios{}); got != 36 {
		t.Errorf("sizeof(LinuxTermios) = %d, want 36", got)
	}
	var lt cosmo.LinuxTermios
	if got := unsafe.Offsetof(lt.Cc); got != 17 {
		t.Errorf("offsetof(LinuxTermios.Cc) = %d, want 17", got)
	}
}

// TestDarwinTermiosFlagCollisions is the test this whole translation exists
// for. Linux bits land on an Apple bit that means something else entirely, so
// a forwarded flag word does not fail - it quietly reconfigures the terminal.
func TestDarwinTermiosFlagCollisions(t *testing.T) {
	const (
		linuxIXON  = 0x400
		appleIXON  = 0x200
		appleIXOFF = 0x400

		linuxICANON = 0x2
		appleICANON = 0x100
		appleECHOE  = 0x2

		linuxISIG   = 0x1
		appleISIG   = 0x80
		appleECHOKE = 0x1
	)

	var at cosmo.DarwinTermios
	lt := cosmo.LinuxTermios{Iflag: linuxIXON, Lflag: linuxICANON | linuxISIG}
	lt.Cflag = 0xd // B9600, so the conversion has a rate it can encode
	if !cosmo.DarwinTermiosFromLinux(&lt, &at) {
		t.Fatal("DarwinTermiosFromLinux refused an ordinary termios")
	}

	if at.Iflag&appleIXON == 0 {
		t.Errorf("Iflag = %#x, want Apple IXON (%#x) set", at.Iflag, appleIXON)
	}
	if at.Iflag&appleIXOFF != 0 {
		t.Errorf("Iflag = %#x: Linux IXON became Apple IXOFF - flow control is inverted", at.Iflag)
	}
	if at.Lflag&appleICANON == 0 || at.Lflag&appleISIG == 0 {
		t.Errorf("Lflag = %#x, want Apple ICANON|ISIG (%#x)", at.Lflag, appleICANON|appleISIG)
	}
	if at.Lflag&appleECHOE != 0 || at.Lflag&appleECHOKE != 0 {
		t.Errorf("Lflag = %#x: a Linux bit landed on an Apple echo bit", at.Lflag)
	}
}

// TestDarwinTermiosRoundTrip converts a terminal in the state a raw-mode
// setup leaves it in, and back, and requires both to agree. Every field
// a Linux caller can name has to survive both directions.
func TestDarwinTermiosRoundTrip(t *testing.T) {
	// What a library writes for raw mode: no input processing, no output
	// post-processing, no canonical mode or echo, 8-bit characters.
	want := cosmo.LinuxTermios{
		Iflag: 0x0,
		Oflag: 0x0,
		Cflag: 0x30 | 0x80 | 0xd, // CS8 | CREAD | B9600
		Lflag: 0x0,
	}
	want.Cc[6] = 1  // VMIN
	want.Cc[5] = 0  // VTIME
	want.Cc[0] = 3  // VINTR, kept so the mapping is exercised
	want.Cc[16] = 7 // VEOL2, the highest Linux slot Apple has

	var at cosmo.DarwinTermios
	if !cosmo.DarwinTermiosFromLinux(&want, &at) {
		t.Fatal("DarwinTermiosFromLinux refused a raw-mode termios")
	}
	if at.Cc[16] != 1 || at.Cc[17] != 0 {
		t.Errorf("Apple VMIN/VTIME = %d/%d, want 1/0", at.Cc[16], at.Cc[17])
	}
	if at.Cc[8] != 3 {
		t.Errorf("Apple VINTR (slot 8) = %d, want 3", at.Cc[8])
	}
	if at.Ospeed != 9600 || at.Ispeed != 9600 {
		t.Errorf("speeds = %d/%d, want 9600/9600", at.Ispeed, at.Ospeed)
	}

	var got cosmo.LinuxTermios
	if !cosmo.DarwinTermiosToLinux(&at, &got) {
		t.Fatal("DarwinTermiosToLinux refused what it had just produced")
	}
	if got != want {
		t.Errorf("round trip changed the termios:\n got %+v\nwant %+v", got, want)
	}
}

// TestDarwinTermiosPreservesAppleBits covers the get-modify-set a
// terminal library performs. Apple has settings Linux cannot name, and
// writing only what the caller passed would clear them.
func TestDarwinTermiosPreservesAppleBits(t *testing.T) {
	const (
		appleALTWERASE  = 0x200
		appleNOKERNINFO = 0x2000000
		appleONOEOT     = 0x8
	)

	at := cosmo.DarwinTermios{
		Lflag: appleALTWERASE | appleNOKERNINFO,
		Oflag: appleONOEOT,
	}
	var lt cosmo.LinuxTermios
	at.Ospeed, at.Ispeed = 9600, 9600
	if !cosmo.DarwinTermiosToLinux(&at, &lt) {
		t.Fatal("DarwinTermiosToLinux refused a plain termios")
	}
	// The Linux caller cannot see them, so it cannot pass them back.
	if !cosmo.DarwinTermiosFromLinux(&lt, &at) {
		t.Fatal("DarwinTermiosFromLinux refused what it had just produced")
	}
	if at.Lflag&appleALTWERASE == 0 || at.Lflag&appleNOKERNINFO == 0 {
		t.Errorf("Lflag = %#x: Apple-only local flags were cleared by a round trip", at.Lflag)
	}
	if at.Oflag&appleONOEOT == 0 {
		t.Errorf("Oflag = %#x: Apple-only output flag was cleared by a round trip", at.Oflag)
	}
}

// TestDarwinBaud pins the encoding both ways, and the refusal. Linux
// names a rate with a code inside c_cflag. Apple stores the rate itself.
// A rate Linux has no code for cannot be reported at all.
func TestDarwinBaud(t *testing.T) {
	for _, tc := range []struct {
		code uint32
		rate uint64
	}{
		{0x0, 0}, {0xd, 9600}, {0xf, 38400}, {0x1002, 115200},
	} {
		if got, ok := cosmo.DarwinBaudFromLinux(tc.code); !ok || got != tc.rate {
			t.Errorf("DarwinBaudFromLinux(%#x) = %d, %v; want %d, true", tc.code, got, ok, tc.rate)
		}
		if got, ok := cosmo.DarwinBaudToLinux(tc.rate); !ok || got != tc.code {
			t.Errorf("DarwinBaudToLinux(%d) = %#x, %v; want %#x, true", tc.rate, got, ok, tc.code)
		}
	}
	if _, ok := cosmo.DarwinBaudToLinux(76800); ok {
		t.Error("76800 baud reported as encodable; Linux has no code for it")
	}
}

func TestDarwinFlock(t *testing.T) {
	var af cosmo.DarwinFlock
	if got := unsafe.Sizeof(af); got != 24 {
		t.Errorf("sizeof(DarwinFlock) = %d, want 24", got)
	}
	if got := unsafe.Offsetof(af.Type); got != 20 {
		t.Errorf("offsetof(DarwinFlock.Type) = %d, want 20", got)
	}
	if got := unsafe.Offsetof(af.Pid); got != 16 {
		t.Errorf("offsetof(DarwinFlock.Pid) = %d, want 16", got)
	}

	// Apple agrees on none of those. An untranslated type asks for the
	// wrong lock - and a read lock where the caller wanted a write
	// lock is a weaker lock. Rather than an error.
	for _, tc := range []struct{ linux, darwin int16 }{{0, 1}, {1, 3}, {2, 2}} {
		got, ok := cosmo.DarwinLockType(tc.linux)
		if !ok || got != tc.darwin {
			t.Errorf("DarwinLockType(%d) = %d, %v; want %d, true", tc.linux, got, ok, tc.darwin)
		}
		back, ok := cosmo.LinuxLockType(tc.darwin)
		if !ok || back != tc.linux {
			t.Errorf("LinuxLockType(%d) = %d, %v; want %d, true", tc.darwin, back, ok, tc.linux)
		}
	}
	if _, ok := cosmo.DarwinLockType(9); ok {
		t.Error("Linux lock type 9 accepted; Apple has no value for it")
	}
	if _, ok := cosmo.LinuxLockType(0); ok {
		t.Error("Apple lock type 0 accepted; Apple numbers its types from one")
	}
}

func TestLinuxFlockMatchesFlock_t(t *testing.T) {
	var lf cosmo.LinuxFlock
	var sf syscall.Flock_t
	if a, b := unsafe.Sizeof(lf), unsafe.Sizeof(sf); a != b || a != 32 {
		t.Errorf("sizeof(LinuxFlock) = %d, sizeof(syscall.Flock_t) = %d, want 32", a, b)
	}
	for _, f := range []struct {
		name      string
		got, want uintptr
	}{
		{"Type", unsafe.Offsetof(lf.Type), unsafe.Offsetof(sf.Type)},
		{"Whence", unsafe.Offsetof(lf.Whence), unsafe.Offsetof(sf.Whence)},
		{"Start", unsafe.Offsetof(lf.Start), unsafe.Offsetof(sf.Start)},
		{"Len", unsafe.Offsetof(lf.Len), unsafe.Offsetof(sf.Len)},
		{"Pid", unsafe.Offsetof(lf.Pid), unsafe.Offsetof(sf.Pid)},
	} {
		if f.got != f.want {
			t.Errorf("offsetof(LinuxFlock.%s) = %d, syscall.Flock_t has it at %d", f.name, f.got, f.want)
		}
	}
}

// TestRawFcntlLock takes a record lock through the bare SYS_FCNTL call with
// a Linux-shaped record, the way a libc translated from C (modernc.org/libc,
// under SQLite) does. Rather than through syscall.FcntlFlock.
func TestRawFcntlLock(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "flock")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fd := f.Fd()

	lk := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart, Start: 0, Len: 0}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_SETLK, uintptr(unsafe.Pointer(&lk))); errno != 0 {
		t.Fatalf("fcntl(F_SETLK, F_WRLCK) = %v", errno)
	}

	// A process never conflicts with its own lock, so F_GETLK reports the range free - in Linux's numbering.
	q := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart, Start: 0, Len: 0}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETLK, uintptr(unsafe.Pointer(&q))); errno != 0 {
		t.Fatalf("fcntl(F_GETLK) = %v", errno)
	}
	if q.Type != syscall.F_UNLCK {
		t.Errorf("F_GETLK Type = %d, want F_UNLCK (%d)", q.Type, syscall.F_UNLCK)
	}

	un := syscall.Flock_t{Type: syscall.F_UNLCK, Whence: io.SeekStart, Start: 0, Len: 0}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_SETLK, uintptr(unsafe.Pointer(&un))); errno != 0 {
		t.Fatalf("fcntl(F_SETLK, F_UNLCK) = %v", errno)
	}
}

func TestDarwinTidyVersion(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Darwin Kernel Version 24.1.0", "Darwin Kernel Version 24.1.0"},
		{"one\ntwo\tthree", "one two three"},
		{"one line\n", "one line"},
		{"tabs at the end\t\n", "tabs at the end"},
		{"", ""},
	}
	for _, c := range cases {
		var field [cosmo.LinuxUtsnameField]byte
		copy(field[:], c.in)
		cosmo.DarwinTidyVersion(&field)
		got := string(field[:])
		for at, b := range field {
			if b == 0 {
				got = string(field[:at])
				break
			}
		}
		if got != c.want {
			t.Errorf("DarwinTidyVersion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	var full [cosmo.LinuxUtsnameField]byte
	for at := range full {
		full[at] = 0x27
	}
	cosmo.DarwinTidyVersion(&full)
	if full[0] != 0x27 || full[len(full)-1] != 0x27 {
		t.Error("DarwinTidyVersion changed a field with no end")
	}
}
