// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// waitid.go checks waitid as a program written for Linux issues it: with WNOWAIT, to see a child end and reap it later.

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	probeWaitPid     = 1
	probeWaitExited  = 0x4
	probeWaitNoWait  = 0x01000000
	probeChildExited = 1
	probeChildKilled = 2
)

// probeChildInfo is the start of Linux's siginfo_t as waitid fills it.
type probeChildInfo struct {
	Signo  int32
	Errno  int32
	Code   int32
	_      int32
	Pid    int32
	Uid    uint32
	Status int32
	_      [100]byte
}

// waitidChild starts a shell that runs script, and waits with WNOWAIT until
// it ended. It returns what waitid reported and the status the reap gave.
func waitidChild(s *softStep, script string) (info probeChildInfo, state *os.ProcessState, ok bool) {
	child, err := os.StartProcess("/bin/sh", []string{"sh", "-c", script}, &os.ProcAttr{})
	if !s.do("start a child", err) {
		return info, nil, false
	}
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, probeWaitPid, uintptr(child.Pid), uintptr(unsafe.Pointer(&info)),
			probeWaitExited|probeWaitNoWait, 0, 0)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			s.do("waitid with WNOWAIT", errno)
			// The child must not stay behind.
			child.Kill()
			child.Wait()
			return info, nil, false
		}
		break
	}
	// WNOWAIT left the child a zombie, so this wait still finds it.
	state, err = child.Wait()
	if !s.do("wait after waitid", err) {
		return info, nil, false
	}
	return info, state, true
}

func checkWaitid() {
	s := &softStep{name: "waitid", soft: cosmoHostOS() == "windows"}
	if info, state, ok := waitidChild(s, "exit 7"); ok {
		if info.Signo != int32(syscall.SIGCHLD) || info.Code != probeChildExited || info.Status != 7 || info.Pid != int32(state.Pid()) {
			s.do("waitid of an exit", fmt.Errorf("signal %d, code %d, status %d, pid %d, want signal %d, code %d, status 7, pid %d",
				info.Signo, info.Code, info.Status, info.Pid, syscall.SIGCHLD, probeChildExited, state.Pid()))
		}
		if state.ExitCode() != 7 {
			s.do("wait after waitid", fmt.Errorf("the exit code is %d, want 7", state.ExitCode()))
		}
	}
	// SIGUSR1 has one number on Linux and another on a Mac.
	if info, state, ok := waitidChild(s, "kill -USR1 $$"); ok {
		if info.Code != probeChildKilled || info.Status != int32(syscall.SIGUSR1) {
			s.do("waitid of a signal", fmt.Errorf("code %d, status %d, want code %d, status %d",
				info.Code, info.Status, probeChildKilled, syscall.SIGUSR1))
		}
		if status, isStatus := state.Sys().(syscall.WaitStatus); !isStatus || !status.Signaled() || status.Signal() != syscall.SIGUSR1 {
			s.do("wait after waitid", fmt.Errorf("the child ended as %v, want signal %v", state, syscall.SIGUSR1))
		}
	}
	s.finish("waitid with WNOWAIT reports a child and leaves it to reap")
}
