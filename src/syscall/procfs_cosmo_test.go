// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package syscall_test

import _ "embed"

import (
	"encoding/binary"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// The /proc files a macOS host serves are text built from numbers the host reports.

var procHost syscall.ProcFakeHost

func procRead(t *testing.T, path string) string {
	t.Helper()
	text, failure := syscall.ProcReadForTest(procHost, path)
	if failure != 0 {
		t.Fatalf("read %s: %v", path, failure)
	}
	return text
}

func TestProcHostFiles(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"/proc/stat", "cpu  300 3 110 1500 0 0 0 0 0 0\n" +
			"cpu0 100 1 50 800 0 0 0 0 0 0\n" +
			"cpu1 200 2 60 700 0 0 0 0 0 0\n" +
			"btime 1000000\n"},
		{"/proc/meminfo", testProcHostFilesYml},
		{"/proc/loadavg", "1.23 0.45 0.06 1/3 0\n"},
		{"/proc/uptime", "250.50 15.00\n"},
		{"/proc/cpuinfo", "processor\t: 0\nmodel name\t: Test CPU\n\nprocessor\t: 1\nmodel name\t: Test CPU\n\n"},
		{"/proc/net/dev", "Inter-|   Receive                                                |  Transmit\n" +
			" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
			"   lo0: 1000 10 1 2 0 0 0 3 2000 20 4 0 0 5 0 0\n"},
		{"/proc/sys/kernel/hostname", "host.local\n"},
		{"/proc/sys/kernel/osrelease", "25.0.0\n"},
		{"/proc/sys/kernel/ostype", "Darwin\n"},
	} {
		if got := procRead(t, tc.path); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.path, got, tc.want)
		}
	}
	// A process's own net directory holds the same table: the host has no network namespaces.
	if got, want := procRead(t, "/proc/7/net/dev"), procRead(t, "/proc/net/dev"); got != want {
		t.Errorf("/proc/7/net/dev differs from /proc/net/dev:\n%s", got)
	}
}

func TestProcPidFiles(t *testing.T) {
	// Linux keeps several bytes of a name.
	if got, want := procRead(t, "/proc/7/comm"), "a-name-of-twent\n"; got != want {
		t.Errorf("comm = %q, want %q", got, want)
	}
	if got, want := procRead(t, "/proc/self/cmdline"), "prog\x00-flag\x00"; got != want {
		t.Errorf("cmdline = %q, want %q", got, want)
	}

	stat := procRead(t, "/proc/7/stat")
	wantStat := "7 (a-name-of-twent) R 1 7 0 268435459 7 0 960 0 40 0 150 25 0 0 25 5 9 0 10025 4294967296 2048" +
		strings.Repeat(" 0", 28) + "\n"
	if stat != wantStat {
		t.Errorf("stat:\n got %q\nwant %q", stat, wantStat)
	}
	if fields := strings.Fields(stat); len(fields) != 52 {
		t.Errorf("stat has %d fields, want Linux's 52", len(fields))
	}

	wantStatus := testProcPidFilesYml
	if got := procRead(t, "/proc/7/status"); got != wantStatus {
		t.Errorf("status:\n got %q\nwant %q", got, wantStatus)
	}

	// A process of another user shows who it is and nothing about what it uses.
	other := procRead(t, "/proc/1/status")
	if !strings.HasPrefix(other, "Name:\tlaunchd\nState:\tS (sleeping)\n") || strings.Contains(other, "Vm") {
		t.Errorf("status of another user's process:\n%q", other)
	}
	if fields := strings.Fields(procRead(t, "/proc/1/stat")); len(fields) != 52 || fields[13] != "0" {
		t.Errorf("stat of another user's process: %q", fields)
	}
	if _, failure := syscall.ProcReadForTest(procHost, "/proc/1/cmdline"); failure != syscall.EACCES {
		t.Errorf("cmdline of another user's process: %v, want EACCES", failure)
	}

	// A host that lists a process. It refuses to describe it, as macOS does for
	// one of another user, still gives its directory and the names every process
	// has.
	if got, failure := syscall.ProcListForTest(procHost, "/proc/3", 4096); failure != 0 || !slices.Contains(got, "comm") {
		t.Errorf("the directory of an unreadable process: %q, %v", got, failure)
	}
	if mode, failure := syscall.ProcModeForTest(procHost, "/proc/3", true); failure != 0 || mode != syscall.S_IFDIR|0555 {
		t.Errorf("mode of an unreadable process's directory: %#o, %v", mode, failure)
	}
	if _, failure := syscall.ProcReadForTest(procHost, "/proc/3/comm"); failure != syscall.EACCES {
		t.Errorf("comm of an unreadable process: %v, want EACCES", failure)
	}
	if _, failure := syscall.ProcReadForTest(procHost, "/proc/3/nope"); failure != syscall.ENOENT {
		t.Errorf("a name no process has: %v, want ENOENT", failure)
	}
	if _, failure := syscall.ProcReadlinkForTest(procHost, "/proc/3/cwd"); failure != syscall.EACCES {
		t.Errorf("cwd of an unreadable process: %v, want EACCES", failure)
	}
	if _, failure := syscall.ProcReadForTest(procHost, "/proc/3/net/dev"); failure != 0 {
		t.Errorf("net of an unreadable process: %v, want the host's table", failure)
	}
}

func TestProcLinks(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"/proc/self", "7"},
		{"/proc/self/cwd", "/work/dir"},
		{"/proc/7/exe", "/bin/prog"},
		{"/proc/7/root", "/"},
		{"/proc/self/fd/5", "/work/dir/file"},
	} {
		got, failure := syscall.ProcReadlinkForTest(procHost, tc.path)
		if failure != 0 || got != tc.want {
			t.Errorf("readlink %s = %q, %v, want %q", tc.path, got, failure, tc.want)
		}
	}
	for _, tc := range []struct {
		path string
		want syscall.Errno
	}{
		{"/proc/stat", syscall.EINVAL},
		{"/proc/1/cwd", syscall.EACCES},
		{"/proc/self/fd/9", syscall.ENOENT},
		{"/proc/1/fd/0", syscall.EACCES},
	} {
		if _, failure := syscall.ProcReadlinkForTest(procHost, tc.path); failure != tc.want {
			t.Errorf("readlink %s: %v, want %v", tc.path, failure, tc.want)
		}
	}
}

func TestProcLookupRefuses(t *testing.T) {
	for _, tc := range []struct {
		path string
		want syscall.Errno
	}{
		{"/proc/99", syscall.ENOENT},
		{"/proc/7/nope", syscall.ENOENT},
		{"/proc/nope", syscall.ENOENT},
		{"/proc/stat/more", syscall.ENOTDIR},
		{"/proc/../etc/passwd", syscall.ENOENT},
		{"/proc/07", syscall.ENOENT},
		{"/proc/sys/vm", syscall.ENOENT},
		{"/proc", syscall.EISDIR},
	} {
		if _, failure := syscall.ProcReadForTest(procHost, tc.path); failure != tc.want {
			t.Errorf("read %s: %v, want %v", tc.path, failure, tc.want)
		}
	}
	for path, want := range map[string]bool{
		"/proc": true, "/proc/": true, "/proc/1": true, "/process": false, "/pro": false, "/dev/proc": false,
	} {
		if got := syscall.ProcPathForTest(path); got != want {
			t.Errorf("procPath(%q) = %v, want %v", path, got, want)
		}
		if got := syscall.HostPathUnderForTest(path, "/proc"); got != want {
			t.Errorf("hostPathUnder(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestProcDirectories(t *testing.T) {
	for _, tc := range []struct {
		path string
		want []string
	}{
		{"/proc", []string{"cpuinfo", "loadavg", "meminfo", "net", "self", "stat", "sys", "uptime", "1", "3", "7"}},
		{"/proc/self", []string{"cmdline", "comm", "cwd", "exe", "fd", "net", "root", "stat", "status"}},
		{"/proc/7/fd", []string{"0", "1", "2", "5"}},
		{"/proc/net", []string{"dev"}},
		{"/proc/sys", []string{"kernel"}},
		{"/proc/sys/kernel", []string{"hostname", "osrelease", "ostype"}},
	} {
		// A buffer of one record at a time and a buffer of them all must list the same names.
		for _, size := range []int{32, 4096} {
			got, failure := syscall.ProcListForTest(procHost, tc.path, size)
			if failure != 0 || !slices.Equal(got, tc.want) {
				t.Errorf("list %s with %d bytes = %q, %v, want %q", tc.path, size, got, failure, tc.want)
			}
		}
	}
	if _, failure := syscall.ProcListForTest(procHost, "/proc", 16); failure != syscall.EINVAL {
		t.Errorf("a buffer too small for one record: %v, want EINVAL", failure)
	}
	if _, failure := syscall.ProcListForTest(procHost, "/proc/1/fd", 4096); failure != syscall.EACCES {
		t.Errorf("another process's descriptors: %v, want EACCES", failure)
	}

	for _, tc := range []struct {
		path   string
		follow bool
		want   uint32
	}{
		{"/proc", true, syscall.S_IFDIR | 0555},
		{"/proc/7", true, syscall.S_IFDIR | 0555},
		{"/proc/3", true, syscall.S_IFDIR | 0555},
		{"/proc/stat", true, syscall.S_IFREG | 0444},
		{"/proc/self", false, syscall.S_IFLNK | 0777},
		{"/proc/self", true, syscall.S_IFDIR | 0555},
		{"/proc/self/cwd", false, syscall.S_IFLNK | 0777},
	} {
		got, failure := syscall.ProcModeForTest(procHost, tc.path, tc.follow)
		if failure != 0 || got != tc.want {
			t.Errorf("mode of %s (follow %v) = %#o, %v, want %#o", tc.path, tc.follow, got, failure, tc.want)
		}
	}
}

// TestProcOpenDirectory walks one open /proc directory the way os.ReadDir
// does. Read the records, then ask about each entry by a path relative to
// the descriptor.
func TestProcOpenDirectory(t *testing.T) {
	fd, failure := syscall.ProcOpenForTest(procHost, "/proc/self/", syscall.O_RDONLY|syscall.O_DIRECTORY)
	if failure != 0 {
		t.Fatalf("open /proc/self: %v", failure)
	}
	if !syscall.ProcDirTrapForTest(fd) {
		t.Fatal("the descriptor of an open /proc directory is not trapped")
	}
	if syscall.ProcDirTrapForTest(fd + 1000) {
		t.Error("a descriptor this package never opened is trapped")
	}

	buf := make([]byte, 4096)
	count, failure, served := syscall.ProcDirReadForTest(fd, buf)
	if !served || failure != 0 || count == 0 {
		t.Fatalf("getdents64: %d bytes, %v, served %v", count, failure, served)
	}
	if count, failure, _ := syscall.ProcDirReadForTest(fd, buf); count != 0 || failure != 0 {
		t.Errorf("a second read past the last entry: %d bytes, %v, want the end", count, failure)
	}
	if failure, served := syscall.ProcDirRewindForTest(fd); failure != 0 || !served {
		t.Errorf("a seek to the start: %v, served %v", failure, served)
	}
	if again, _, _ := syscall.ProcDirReadForTest(fd, buf); again != count {
		t.Errorf("a read after the rewind gave %d bytes, want %d again", again, count)
	}

	for name, want := range map[string]string{
		"stat": "/proc/self/stat", "fd/5": "/proc/self/fd/5", "": "/proc/self", "/etc/hosts": "/etc/hosts",
	} {
		got, ok := syscall.ProcDirPathForTest(fd, name)
		if !ok || got != want {
			t.Errorf("%q against the directory = %q, %v, want %q", name, got, ok, want)
		}
	}
	if _, ok := syscall.ProcDirPathForTest(fd+1000, "stat"); ok {
		t.Error("a relative path against a descriptor that is no /proc directory was resolved")
	}

	// A file is a pipe that ends, and a seek on it fails.
	file, failure := syscall.ProcOpenForTest(procHost, "/proc/self/comm", syscall.O_RDONLY)
	if failure != 0 {
		t.Fatalf("open /proc/self/comm: %v", failure)
	}
	text := make([]byte, 64)
	if got, err := syscall.Read(file, text); err != nil || string(text[:got]) != "a-name-of-twent\n" {
		t.Errorf("read comm: %q, %v", text[:max(got, 0)], err)
	}
	if got, err := syscall.Read(file, text); got != 0 || err != nil {
		t.Errorf("a read past the text: %d, %v, want the end of the file", got, err)
	}
	if _, err := syscall.Seek(file, 0, 0); err != syscall.ESPIPE {
		t.Errorf("a seek on a /proc file: %v, want ESPIPE", err)
	}
	syscall.Close(file)
	if _, failure := syscall.ProcOpenForTest(procHost, "/proc/self/comm", syscall.O_WRONLY); failure != syscall.EACCES {
		t.Errorf("open for writing: %v, want EACCES", failure)
	}
	if _, failure := syscall.ProcOpenForTest(procHost, "/proc/self/comm", syscall.O_RDONLY|syscall.O_DIRECTORY); failure != syscall.ENOTDIR {
		t.Errorf("open a file as a directory: %v, want ENOTDIR", failure)
	}

	// A close ends the trap, before the number can name another file.
	if err := syscall.Close(fd); err != nil {
		t.Fatal(err)
	}
	if syscall.ProcDirTrapForTest(fd) {
		t.Error("the descriptor is still trapped after its close")
	}

	// A descriptor closed with no trap in the way is found out by what it names now.
	fd, failure = syscall.ProcOpenForTest(procHost, "/proc", syscall.O_RDONLY)
	if failure != 0 {
		t.Fatalf("open /proc: %v", failure)
	}
	syscall.RawCloseForTest(fd)
	other, err := os.CreateTemp(t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if int(other.Fd()) != fd {
		t.Skipf("the next file took descriptor %d, not %d", other.Fd(), fd)
	}
	if _, _, served := syscall.ProcDirReadForTest(fd, buf); served {
		t.Error("a file that took a closed directory's number was read as that directory")
	}
	if syscall.ProcDirTrapForTest(fd) {
		t.Error("the stale descriptor is still trapped")
	}
}

func TestDevPtsHostPath(t *testing.T) {
	for _, tc := range []struct {
		path, want string
		ok         bool
	}{
		{"/dev/pts/0", "/dev/ttys000", true},
		{"/dev/pts/3", "/dev/ttys003", true},
		{"/dev/pts/12", "/dev/ttys012", true},
		{"/dev/pts/999", "/dev/ttys999", true},
		{"/dev/pts/1234", "/dev/ttys1234", true},
		{"/dev/pts/ptmx", "/dev/ptmx", true},
		{"/dev/pts", "", false},
		{"/dev/pts/", "", false},
		{"/dev/pts/03", "", false},
		{"/dev/pts/x", "", false},
		{"/dev/pts/3/x", "", false},
		{"/dev/ptsx/3", "", false},
	} {
		got, ok := syscall.DevPtsHostPathForTest(tc.path)
		if ok != tc.ok || got != tc.want {
			t.Errorf("devPtsHostPath(%q) = %q, %v, want %q, %v", tc.path, got, ok, tc.want, tc.ok)
		}
	}
}

// TestAppleKinfoProc fills a kinfo_proc at the offsets of each field and
// reads it back. golang.org/x/sys/unix's KinfoProc for darwin/arm64 gives the
// same offsets, and the runtimeprobe procfs check reads a live one on a Mac.
func TestAppleKinfoProc(t *testing.T) {
	raw := make([]byte, 0x288)
	binary.LittleEndian.PutUint64(raw[0:], 1700000000)
	binary.LittleEndian.PutUint32(raw[8:], 250000)
	raw[36] = 4
	binary.LittleEndian.PutUint32(raw[40:], 4321)
	raw[242] = 0xfb
	copy(raw[243:], "sixteen-char-nam")
	for offset, value := range map[int]uint32{392: 501, 396: 503, 400: 20, 404: 22, 420: 502, 428: 21, 560: 1, 564: 4300, 572: 0x10000003, 576: 4301} {
		binary.LittleEndian.PutUint32(raw[offset:], value)
	}
	got, ok := syscall.AppleKinfoProcForTest(raw)
	want := syscall.AppleKinfoForTest{
		Pid: 4321, Ppid: 1, Pgid: 4300, Tpgid: 4301, Nice: -5, Name: "sixteen-char-nam", State: 'T',
		Uid: 501, Euid: 502, Suid: 503, Gid: 20, Egid: 21, Sgid: 22, Tty: 0x10000003,
		StartSec: 1700000000, StartUsec: 250000,
	}
	if !ok || got != want {
		t.Errorf("kinfo_proc read as %+v, %v\nwant %+v", got, ok, want)
	}

	// A process with no terminal, and a state the letters S and R share.
	binary.LittleEndian.PutUint32(raw[572:], 0xffffffff)
	raw[36] = 2
	if got, _ := syscall.AppleKinfoProcForTest(raw); got.Tty != 0 || got.State != 'S' {
		t.Errorf("no terminal and a live state read as tty %#x, state %c", got.Tty, got.State)
	}
	if _, ok := syscall.AppleKinfoProcForTest(raw[:0x287]); ok {
		t.Error("a buffer one byte short was read as a kinfo_proc")
	}
}

func TestAppleProcargs(t *testing.T) {
	raw := binary.LittleEndian.AppendUint32(nil, 2)
	raw = append(raw, "/bin/prog\x00\x00\x00\x00prog\x00-flag\x00HOME=/x\x00"...)
	if got, want := string(syscall.AppleProcargsForTest(raw)), "prog\x00-flag\x00"; got != want {
		t.Errorf("arguments = %q, want %q", got, want)
	}
	// A count past the end of the buffer takes what is there and reads no further.
	short := binary.LittleEndian.AppendUint32(nil, 5)
	short = append(short, "/p\x00one\x00two"...)
	if got, want := string(syscall.AppleProcargsForTest(short)), "one\x00two"; got != want {
		t.Errorf("arguments of a cut buffer = %q, want %q", got, want)
	}
	if got := syscall.AppleProcargsForTest([]byte{1, 0}); got != nil {
		t.Errorf("arguments of two bytes = %q, want none", got)
	}
}

func TestAppleInterfaces(t *testing.T) {
	// One address message, which carries no counters, and then one interface.
	address := make([]byte, 24)
	binary.LittleEndian.PutUint16(address, uint16(len(address)))
	address[3] = 0xc

	link := make([]byte, 20)
	link[0], link[1], link[5] = byte(len(link)), syscall.AF_LINK, 3
	copy(link[8:], "en0")
	message := make([]byte, syscall.AppleIfMsghdr2SizeForTest, syscall.AppleIfMsghdr2SizeForTest+len(link))
	message[3] = syscall.RTM_IFINFO2
	data := message[syscall.AppleIfData64AtForTest:]
	for offset, value := range map[int]uint64{24: 11, 32: 12, 40: 13, 48: 14, 56: 15, 64: 16, 72: 17, 80: 18, 96: 19} {
		binary.LittleEndian.PutUint64(data[offset:], value)
	}
	message = append(message, link...)
	binary.LittleEndian.PutUint16(message, uint16(len(message)))

	got := syscall.AppleInterfacesForTest(append(address, message...))
	want := []syscall.AppleInterfaceForTest{{
		Name: "en0", RxPackets: 11, RxErrors: 12, TxPackets: 13, TxErrors: 14, Collisions: 15,
		RxBytes: 16, TxBytes: 17, RxMulticast: 18, RxDrops: 19,
	}}
	if !slices.Equal(got, want) {
		t.Errorf("interfaces = %+v, want %+v", got, want)
	}
	// A length that runs past the table ends the walk.
	if cut := syscall.AppleInterfacesForTest(message[:len(message)-1]); len(cut) != 0 {
		t.Errorf("a cut table gave %+v", cut)
	}
}

// TestDarwinPoll runs the select-backed ppoll over real descriptors. Linux's
// pselect6 reads the same sets, so the translation is tested here and the
// runtimeprobe ppoll check proves it against a Mac's terminal.
func TestDarwinPoll(t *testing.T) {
	const (
		pollIn   = 0x1
		pollOut  = 0x4
		pollNval = 0x20
	)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	readFd, writeFd := int32(reader.Fd()), int32(writer.Fd())
	now := &syscall.Timespec{}

	fds := []syscall.PollFdForTest{{Fd: readFd, Events: pollIn}, {Fd: writeFd, Events: pollOut}, {Fd: -1, Events: pollIn}}
	found, failure := syscall.DarwinPollForTest(fds, now)
	if failure != 0 || found != 1 || fds[0].Revents != 0 || fds[1].Revents != pollOut || fds[2].Revents != 0 {
		t.Fatalf("an empty pipe: found %d, %v, events %+v", found, failure, fds)
	}

	if _, err := writer.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	// No timeout: the byte is there, so the wait ends at once.
	found, failure = syscall.DarwinPollForTest(fds[:1], nil)
	if failure != 0 || found != 1 || fds[0].Revents != pollIn {
		t.Fatalf("a pipe with a byte: found %d, %v, events %+v", found, failure, fds[:1])
	}

	// A descriptor that is not open is named, and the others are still answered for.
	spare, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	gone := int32(spare.Fd())
	spare.Close()
	fds = []syscall.PollFdForTest{{Fd: gone, Events: pollIn}, {Fd: readFd, Events: pollIn}}
	found, failure = syscall.DarwinPollForTest(fds, now)
	if failure != 0 || found != 2 || fds[0].Revents != pollNval || fds[1].Revents != pollIn {
		t.Fatalf("a closed descriptor: found %d, %v, events %+v", found, failure, fds)
	}

	if _, failure := syscall.DarwinPollForTest([]syscall.PollFdForTest{{Fd: 1024, Events: pollIn}}, now); failure != syscall.EINVAL {
		t.Errorf("a descriptor past what select takes: %v, want EINVAL", failure)
	}
	if found, failure := syscall.DarwinPollForTest(nil, now); failure != 0 || found != 0 {
		t.Errorf("no descriptors: found %d, %v", found, failure)
	}
}

//go:embed testdata/test-proc-host-files.yml
var testProcHostFilesYml string

//go:embed testdata/test-proc-pid-files.yml
var testProcPidFilesYml string
