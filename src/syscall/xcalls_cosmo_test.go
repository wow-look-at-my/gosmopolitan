// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package syscall_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"unsafe"
)

const (
	statxNoFollow  = 0x100
	statxEmptyPath = 0x1000
	statxBasic     = 0x7ff
)

// statxHost asks the host for a statx by number, as golang.org/x/sys/unix does.
func statxHost(dirfd int, path string, flags int, out *syscall.StatxForTest) syscall.Errno {
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return syscall.EINVAL
	}
	_, _, errno := syscall.Syscall6(syscall.SysStatxForTest, uintptr(dirfd), uintptr(unsafe.Pointer(name)), uintptr(flags), statxBasic,
		uintptr(unsafe.Pointer(out)), 0)
	return errno
}

func statxEmulated(dirfd int, path string, flags int, out *syscall.StatxForTest) syscall.Errno {
	name, err := syscall.BytePtrFromString(path)
	if err != nil {
		return syscall.EINVAL
	}
	return syscall.StatxOverStatForTest(dirfd, name, flags, statxBasic, out)
}

// On a Linux host the kernel answers the first call, so the emulation and
// the kernel answer to one expectation.
func TestStatxOverStat(t *testing.T) {
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no statx")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("twelve bytes"), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("file", link); err != nil {
		t.Fatal(err)
	}
	opened, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	directory, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()

	const cwd = -100
	cases := []struct {
		name  string
		dirfd int
		path  string
		flags int
	}{
		{"a file", cwd, file, 0},
		{"a link, followed", cwd, link, 0},
		{"a link itself", cwd, link, statxNoFollow},
		{"a name below a directory", int(directory.Fd()), "file", 0},
		{"a descriptor and no name", int(opened.Fd()), "", statxEmptyPath},
		{"a device", cwd, "/dev/null", 0},
	}
	for _, c := range cases {
		var host, emulated syscall.StatxForTest
		if errno := statxHost(c.dirfd, c.path, c.flags, &host); errno != 0 {
			t.Errorf("%s: the host: %v", c.name, errno)
			continue
		}
		if errno := statxEmulated(c.dirfd, c.path, c.flags, &emulated); errno != 0 {
			t.Errorf("%s: the emulation: %v", c.name, errno)
			continue
		}
		if emulated.Mask != statxBasic {
			t.Errorf("%s: the emulation's mask is %#x, want %#x", c.name, emulated.Mask, statxBasic)
		}
		// The kernel names more fields than a stat fills. The fields of a stat are what both must agree on.
		host.Mask, emulated.Mask = 0, 0
		host.Btime, host.Attributes, host.AttributesMask = emulated.Btime, 0, 0
		if host != emulated {
			t.Errorf("%s:\nthe host      %+v\nthe emulation %+v", c.name, host, emulated)
		}
	}

	var out syscall.StatxForTest
	for _, c := range []struct {
		name  string
		path  string
		flags int
		want  syscall.Errno
	}{
		{"no such file", filepath.Join(dir, "absent"), 0, syscall.ENOENT},
		{"no name and no flag for it", "", 0, syscall.ENOENT},
		{"a flag that does not exist", file, 0x10000000, syscall.EINVAL},
	} {
		if errno := statxHost(cwd, c.path, c.flags, &out); errno != c.want {
			t.Errorf("%s: the host: %v, want %v", c.name, errno, c.want)
		}
		if errno := statxEmulated(cwd, c.path, c.flags, &out); errno != c.want {
			t.Errorf("%s: the emulation: %v, want %v", c.name, errno, c.want)
		}
	}
}

func TestHostSysinfo(t *testing.T) {
	var info syscall.Sysinfo_t
	if errno := syscall.HostSysinfoForTest(procHost, &info); errno != 0 {
		t.Fatal(errno)
	}
	want := syscall.Sysinfo_t{
		Uptime:    250,
		Loads:     [3]uint64{123 << 16 / 100, 45 << 16 / 100, 6 << 16 / 100},
		Totalram:  16 << 30,
		Freeram:   1 << 30,
		Totalswap: 2 << 30,
		Freeswap:  1 << 30,
		Procs:     3,
		Unit:      1,
	}
	if info != want {
		t.Errorf("sysinfo:\n got %+v\nwant %+v", info, want)
	}
	if errno := syscall.HostSysinfoForTest(nil, &info); errno != syscall.ENOSYS {
		t.Errorf("sysinfo with no host readings: %v, want ENOSYS", errno)
	}
}

func copyRangeHost(from int, fromAt *int64, to int, toAt *int64, length int, flags uintptr) (int, syscall.Errno) {
	copied, _, errno := syscall.Syscall6(syscall.SYS_COPY_FILE_RANGE, uintptr(from), uintptr(unsafe.Pointer(fromAt)), uintptr(to),
		uintptr(unsafe.Pointer(toAt)), uintptr(length), flags)
	if errno != 0 {
		return 0, errno
	}
	return int(copied), 0
}

// On a Linux host the kernel answers the first of those, so the emulation
// and the kernel answer to one expectation.
func TestCopyFileRange(t *testing.T) {
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no copy_file_range")
	}
	for _, copier := range []struct {
		name string
		copy func(from int, fromAt *int64, to int, toAt *int64, length int, flags uintptr) (int, syscall.Errno)
	}{{"host", copyRangeHost}, {"emulation", syscall.CopyFileRangeForTest}} {
		t.Run(copier.name, func(t *testing.T) {
			dir := t.TempDir()
			open := func(name, text string) *os.File {
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				file, err := os.OpenFile(path, os.O_RDWR, 0)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { file.Close() })
				return file
			}
			content := func(file *os.File) string {
				text, err := os.ReadFile(file.Name())
				if err != nil {
					t.Fatal(err)
				}
				return string(text)
			}
			place := func(file *os.File) int64 {
				at, err := file.Seek(0, 1)
				if err != nil {
					t.Fatal(err)
				}
				return at
			}

			from, to := open("from", "0123456789abcdef"), open("to", "....................")
			fromAt, toAt := int64(3), int64(2)
			copied, errno := copier.copy(int(from.Fd()), &fromAt, int(to.Fd()), &toAt, 10, 0)
			if errno != 0 || copied != 10 || fromAt != 13 || toAt != 12 {
				t.Fatalf("a copy at offsets: %d bytes, %v, offsets %d and %d, want 10 bytes and offsets 13 and 12", copied, errno, fromAt, toAt)
			}
			if got := content(to); got != "..3456789abc........" {
				t.Errorf("after a copy at offsets the file holds %q", got)
			}
			if place(from) != 0 || place(to) != 0 {
				t.Errorf("a copy at offsets moved a file: %d and %d", place(from), place(to))
			}

			// With no offsets the files move, and a copy ends where its source does.
			if _, err := from.Seek(12, 0); err != nil {
				t.Fatal(err)
			}
			if _, err := to.Seek(18, 0); err != nil {
				t.Fatal(err)
			}
			copied, errno = copier.copy(int(from.Fd()), nil, int(to.Fd()), nil, 100, 0)
			if errno != 0 || copied != 4 || place(from) != 16 || place(to) != 22 {
				t.Fatalf("a copy at the files' places: %d bytes, %v, places %d and %d, want 4 bytes and places 16 and 22", copied, errno, place(from), place(to))
			}
			if got := content(to); got != "..3456789abc......cdef" {
				t.Errorf("after a copy at the files' places the file holds %q", got)
			}

			if _, errno = copier.copy(int(from.Fd()), &fromAt, int(to.Fd()), &toAt, 1, 1); errno != syscall.EINVAL {
				t.Errorf("a flag: %v, want EINVAL", errno)
			}
			var pipe [2]int
			if err := syscall.Pipe2(pipe[:], syscall.O_CLOEXEC); err != nil {
				t.Fatal(err)
			}
			defer syscall.Close(pipe[0])
			defer syscall.Close(pipe[1])
			if _, errno = copier.copy(pipe[0], nil, int(to.Fd()), &toAt, 1, 0); errno != syscall.EINVAL {
				t.Errorf("a pipe as the source: %v, want EINVAL", errno)
			}
		})
	}
}

func TestCloseRange(t *testing.T) {
	// The test looks at descriptor numbers after it closed them. Another test must not open one meanwhile.
	t.Serial()
	var fds []int
	// held is the descriptors this test still has to close. A number it closed can be another's by then.
	var held []int
	defer func() {
		for _, fd := range held {
			syscall.Close(fd)
		}
	}()
	for range 4 {
		fd, err := syscall.Open(os.DevNull, syscall.O_RDONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		fds = append(fds, fd)
		held = append(held, fd)
	}
	slices.Sort(fds)
	held = slices.Clone(fds)
	host := syscall.ProcFdsHost{Fds: fds}
	open := func(fd int) bool {
		var st syscall.Stat_t
		return syscall.Fstat(fd, &st) == nil
	}
	cloexec := func(fd int) bool {
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
		return errno == 0 && flags&syscall.FD_CLOEXEC != 0
	}

	const closeOnExec = 0x4
	if errno := syscall.CloseRangeForTest(host, uint32(fds[1]), uint32(fds[2]), closeOnExec); errno != 0 {
		t.Fatal(errno)
	}
	if got := []bool{cloexec(fds[0]), cloexec(fds[1]), cloexec(fds[2]), cloexec(fds[3])}; !slices.Equal(got, []bool{false, true, true, false}) {
		t.Errorf("the close-on-exec flags are %v after the range of the middle two", got)
	}
	if errno := syscall.CloseRangeForTest(host, uint32(fds[2]), ^uint32(0), 0); errno != 0 {
		t.Fatal(errno)
	}
	held = fds[:2]
	if got := []bool{open(fds[0]), open(fds[1]), open(fds[2]), open(fds[3])}; !slices.Equal(got, []bool{true, true, false, false}) {
		t.Errorf("the descriptors are open as %v after the range from the third", got)
	}
	if errno := syscall.CloseRangeForTest(host, 5, 4, 0); errno != syscall.EINVAL {
		t.Errorf("a range that ends before it starts: %v, want EINVAL", errno)
	}
	if errno := syscall.CloseRangeForTest(host, 0, 0, 0x100); errno != syscall.EINVAL {
		t.Errorf("a flag that does not exist: %v, want EINVAL", errno)
	}
	if errno := syscall.CloseRangeForTest(nil, 0, 0, 0); errno != syscall.ENOSYS {
		t.Errorf("no host readings: %v, want ENOSYS", errno)
	}
}
