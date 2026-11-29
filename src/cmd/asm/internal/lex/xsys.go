// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package lex

import (
	"bytes"
	"path/filepath"
	"strings"
)

// golang.org/x/sys/unix carries assembly for Linux that issues a system call
// instruction itself. Only a Linux host can run that instruction. A cosmo
// binary also runs on macOS and on Windows, where the instruction reaches
// another kernel with a Linux call number.
//
// For the cosmo target the assembler reads that file through xsysHostAware,
// which points each such function at a function in package syscall that asks
// the host (syscall/xsys_cosmo.go).

// xsysUnix is the package, in its module or vendored under another path.
const xsysUnix = "golang.org/x/sys/unix"

// xsysTargets maps a function of the assembly to the syscall function that
// takes its place. The two have one signature.
var xsysTargets = map[string]string{
	"SyscallNoError":    "xsysSyscallNoError",
	"RawSyscallNoError": "xsysRawSyscallNoError",
	"gettimeofday":      "xsysGettimeofday",
}

// isXsysLinuxAsm reports whether file is the Linux assembly of
// golang.org/x/sys/unix in a build for the cosmo target.
func isXsysLinuxAsm(pkgpath, file, goos, goarch string) bool {
	if goos != "cosmo" {
		return false
	}
	if pkgpath != xsysUnix && !strings.HasSuffix(pkgpath, "/"+xsysUnix) {
		return false
	}
	return filepath.Base(file) == "asm_linux_"+goarch+".s"
}

// xsysHostAware rewrites the assembly. The body of each function in
// xsysTargets becomes one jump. Every other line stays as it is, and the
// result has as many lines as src, so a position in it is a position in the
// file.
func xsysHostAware(src []byte) []byte {
	lines := bytes.Split(src, []byte("\n"))
	target, jumped := "", false
	for idx, line := range lines {
		if name, ok := xsysTextName(line); ok {
			target, jumped = xsysTargets[name], false
			continue
		}
		if target == "" {
			continue
		}
		if jumped {
			lines[idx] = nil
			continue
		}
		lines[idx] = []byte("\tJMP\tsyscall·" + target + "(SB)")
		jumped = true
	}
	return bytes.Join(lines, []byte("\n"))
}

// xsysTextName reads the function a TEXT line starts: TEXT ·Name(SB),...
func xsysTextName(line []byte) (string, bool) {
	rest, ok := bytes.CutPrefix(line, []byte("TEXT"))
	if !ok {
		return "", false
	}
	rest = bytes.TrimLeft(rest, " \t")
	rest, ok = bytes.CutPrefix(rest, []byte("·"))
	if !ok {
		return "", false
	}
	name, _, ok := bytes.Cut(rest, []byte("(SB)"))
	if !ok {
		return "", false
	}
	return string(name), true
}
