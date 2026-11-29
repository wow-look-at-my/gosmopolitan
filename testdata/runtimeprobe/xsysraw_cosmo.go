// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"runtimeprobe/third_party/golang.org/x/sys/unix"
)

// xsysRawMarker starts the line the xsysraw child prints.
const xsysRawMarker = "xsysraw"

// xsysRawChild is the RUNTIMEPROBE_CHILD=xsysraw mode. It asks for its
// process, its parent and its user through the assembly of
// golang.org/x/sys/unix. It prints each answer beside the package os gives.
// It runs as a child because that assembly issues a system call instruction
// on a build that does not rewrite it. Nothing bounds what a host other than
// Linux does with one.
func xsysRawChild() {
	pid, _ := unix.RawSyscallNoError(syscall.SYS_GETPID, 0, 0, 0)
	parent, _ := unix.SyscallNoError(syscall.SYS_GETPPID, 0, 0, 0)
	user, _ := unix.RawSyscallNoError(syscall.SYS_GETUID, 0, 0, 0)
	var now syscall.Timeval
	clock := "clock-ok"
	if err := unix.Gettimeofday(&now); err != nil {
		clock = "clock:" + err.Error()
	} else if off := time.Since(time.Unix(now.Sec, int64(now.Usec)*1000)); off < -time.Minute || off > time.Minute {
		clock = "clock-off-by:" + off.String()
	}
	fmt.Println(xsysRawMarker, int(pid), os.Getpid(), int(parent), os.Getppid(), int(user), os.Getuid(), clock)
}

// checkXsysRaw runs the assembly of golang.org/x/sys/unix that issues a
// system call instruction itself. On every host its answers must be the
// answers package os gives.
func checkXsysRaw() {
	cmd, _, bad := selfCommand(xsysRawMarker, xsysRawMarker)
	if bad {
		return
	}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		fail(xsysRawMarker, "start the child: %v", err)
		return
	}
	failure, completed := waitBounded(xsysRawMarker, cmd)
	if !completed {
		return
	}
	if failure != nil {
		fail(xsysRawMarker, "the child failed: %v (stdout %q, stderr %q)", failure, stdout.String(), stderr.String())
		return
	}
	fields := strings.Fields(stdout.String())
	if len(fields) != 8 || fields[0] != xsysRawMarker {
		fail(xsysRawMarker, "the child printed %q", stdout.String())
		return
	}
	for idx, what := range []string{"process", "parent", "user"} {
		got, want := fields[1+2*idx], fields[2+2*idx]
		if _, err := strconv.Atoi(got); err != nil || got != want {
			fail(xsysRawMarker, "the %s is %s through the assembly and %s through package os", what, got, want)
			return
		}
	}
	if fields[7] != "clock-ok" {
		fail(xsysRawMarker, "gettimeofday through the assembly: %s", fields[7])
		return
	}
	ok(xsysRawMarker, "the assembly of golang.org/x/sys/unix answers as package os does")
}
