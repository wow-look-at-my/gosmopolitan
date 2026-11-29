// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package syscall_test

import (
	"internal/testenv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// Each test runs against the call the host gives and against this
// package's emulation.

const (
	atFdcwd       = -100
	atEmptyPath   = 0x1000
	resolveBelow  = 0x08
	execveatChild = "GO_SYSCALL_TEST_EXECVEAT"
)

func openat2Host(dirfd int, path string, how *syscall.OpenHowForTest, size uintptr) (int, error) {
	text, err := syscall.BytePtrFromString(path)
	if err != nil {
		return -1, err
	}
	fd, _, errno := syscall.Syscall6(syscall.Openat2ForTest, uintptr(dirfd), uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(how)), size, 0, 0)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func TestOpenat2(t *testing.T) {
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no openat2: docs/STUBS-INVENTORY.md")
	}
	for _, maker := range []struct {
		name string
		open func(dirfd int, path string, how *syscall.OpenHowForTest, size uintptr) (int, error)
	}{{"host", openat2Host}, {"emulation", syscall.Openat2EmulatedForTest}} {
		t.Run(maker.name, func(t *testing.T) {
			dir := t.TempDir()
			size := unsafe.Sizeof(syscall.OpenHowForTest{})
			how := syscall.OpenHowForTest{Flags: syscall.O_RDWR | syscall.O_CREAT, Mode: 0o600}
			fd, err := maker.open(atFdcwd, filepath.Join(dir, "file"), &how, size)
			if err == syscall.ENOSYS && maker.name == "host" {
				t.Skip("the kernel of this host has no openat2")
			}
			if err != nil {
				t.Fatalf("openat2 that makes a file: %v", err)
			}
			if n, err := syscall.Write(fd, []byte("text")); err != nil || n != 4 {
				t.Errorf("write: %d, %v", n, err)
			}
			syscall.Close(fd)

			root, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY, 0)
			if err != nil {
				t.Fatalf("open the directory: %v", err)
			}
			defer syscall.Close(root)
			how = syscall.OpenHowForTest{Flags: syscall.O_RDONLY}
			fd, err = maker.open(root, "file", &how, size)
			if err != nil {
				t.Fatalf("openat2 below a directory: %v", err)
			}
			got := make([]byte, 8)
			if n, err := syscall.Read(fd, got); err != nil || string(got[:n]) != "text" {
				t.Errorf("the file holds %q, %v, want text", got[:n], err)
			}
			syscall.Close(fd)

			how = syscall.OpenHowForTest{Flags: syscall.O_RDONLY, Mode: 0o600}
			if fd, err := maker.open(root, "file", &how, size); err != syscall.EINVAL {
				syscall.Close(fd)
				t.Errorf("a mode with no file to make: %v, want EINVAL", err)
			}
			how = syscall.OpenHowForTest{Flags: syscall.O_RDONLY}
			if fd, err := maker.open(root, "file", &how, size-8); err != syscall.EINVAL {
				syscall.Close(fd)
				t.Errorf("a struct that is too short: %v, want EINVAL", err)
			}
			// The emulation has no rule about how a path resolves.
			how = syscall.OpenHowForTest{Flags: syscall.O_RDONLY, Resolve: resolveBelow}
			fd, err = maker.open(root, "file", &how, size)
			if maker.name == "emulation" {
				if err != syscall.ENOSYS {
					t.Errorf("a rule about how the path resolves: %v, want ENOSYS", err)
				}
			} else if err != nil {
				t.Errorf("a rule about how the path resolves: %v", err)
			}
			if err == nil {
				syscall.Close(fd)
			}
		})
	}
}

func execveatHost(dirfd int, path string, argv, envp []*byte, flags int) error {
	text, err := syscall.BytePtrFromString(path)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall6(syscall.ExecveatForTest, uintptr(dirfd), uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(&argv[0])), uintptr(unsafe.Pointer(&envp[0])), uintptr(flags), 0)
	return errno
}

// execveatRun is the child of TestExecveat: it becomes a shell that prints a line.
func execveatRun(mode string) {
	kind, how, _ := strings.Cut(mode, "/")
	run := execveatHost
	if kind == "emulation" {
		run = syscall.ExecveatEmulatedForTest
	}
	words := []string{"sh", "-c", "echo execveat-" + how}
	argv := make([]*byte, len(words)+1)
	for i, word := range words {
		argv[i], _ = syscall.BytePtrFromString(word)
	}
	envp := []*byte{nil}
	var err error
	switch how {
	case "path":
		err = run(atFdcwd, "/bin/sh", argv, envp, 0)
	case "directory":
		dir, failure := syscall.Open("/bin", syscall.O_RDONLY|syscall.O_DIRECTORY, 0)
		if failure != nil {
			os.Stdout.WriteString("open /bin: " + failure.Error() + "\n")
			os.Exit(3)
		}
		err = run(dir, "sh", argv, envp, 0)
	case "descriptor":
		file, failure := syscall.Open("/bin/sh", syscall.O_RDONLY, 0)
		if failure != nil {
			os.Stdout.WriteString("open /bin/sh: " + failure.Error() + "\n")
			os.Exit(3)
		}
		err = run(file, "", argv, envp, atEmptyPath)
	}
	os.Stdout.WriteString("execveat: " + err.Error() + "\n")
	os.Exit(3)
}

func TestExecveat(t *testing.T) {
	if mode := os.Getenv(execveatChild); mode != "" {
		execveatRun(mode)
	}
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no execveat: docs/STUBS-INVENTORY.md")
	}
	for _, kind := range []string{"host", "emulation"} {
		for _, how := range []string{"path", "directory", "descriptor"} {
			t.Run(kind+"/"+how, func(t *testing.T) {
				cmd := testenv.Command(t, testenv.Executable(t), "-test.run=^TestExecveat$")
				cmd.Env = append(cmd.Environ(), execveatChild+"="+kind+"/"+how)
				out, err := cmd.CombinedOutput()
				if kind == "host" && strings.Contains(string(out), syscall.ENOSYS.Error()) {
					t.Skip("the kernel of this host has no execveat")
				}
				if err != nil || strings.TrimSpace(string(out)) != "execveat-"+how {
					t.Errorf("the child printed %q, %v, want execveat-%s", out, err, how)
				}
			})
		}
	}
}
