// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package syscall_test

import (
	"os"
	"path/filepath"
	"runtime"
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
