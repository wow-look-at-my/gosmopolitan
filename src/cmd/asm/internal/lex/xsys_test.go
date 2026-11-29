// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package lex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The files under testdata/xsys are the assembly of golang.org/x/sys/unix
// as that module ships it.

func xsysSource(t *testing.T, goarch string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", "xsys", "asm_linux_"+goarch+".s"))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// xsysBody returns the lines of one function, without the blank ones.
func xsysBody(t *testing.T, text, name string) []string {
	t.Helper()
	var body []string
	inside := false
	for _, line := range strings.Split(text, "\n") {
		if found, ok := xsysTextName([]byte(line)); ok {
			inside = found == name
			continue
		}
		if inside && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "//") {
			body = append(body, strings.TrimSpace(line))
		}
	}
	if body == nil {
		t.Fatalf("the assembly has no function %s", name)
	}
	return body
}

func TestXsysHostAware(t *testing.T) {
	for _, tc := range []struct {
		goarch      string
		instruction string
		replaced    []string
		kept        []string
	}{
		{"arm64", "SVC", []string{"SyscallNoError", "RawSyscallNoError"}, []string{"Syscall", "Syscall6", "RawSyscall", "RawSyscall6"}},
		{"amd64", "SYSCALL", []string{"SyscallNoError", "RawSyscallNoError", "gettimeofday"}, []string{"Syscall", "Syscall6", "RawSyscall", "RawSyscall6"}},
	} {
		before := xsysSource(t, tc.goarch)
		if !strings.Contains(before, "\t"+tc.instruction+"\n") {
			t.Fatalf("%s: the upstream assembly has no %s instruction, so this test checks nothing", tc.goarch, tc.instruction)
		}
		after := string(xsysHostAware([]byte(before)))
		if got, want := strings.Count(after, "\n"), strings.Count(before, "\n"); got != want {
			t.Errorf("%s: %d lines became %d, so positions moved", tc.goarch, want, got)
		}
		for _, name := range tc.replaced {
			body := xsysBody(t, after, name)
			want := "JMP\tsyscall·" + xsysTargets[name] + "(SB)"
			if len(body) != 1 || body[0] != want {
				t.Errorf("%s: %s is %q, want the one line %q", tc.goarch, name, body, want)
			}
		}
		for _, name := range tc.kept {
			got, want := xsysBody(t, after, name), xsysBody(t, before, name)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("%s: %s changed from %q to %q", tc.goarch, name, want, got)
			}
		}
		for _, line := range strings.Split(after, "\n") {
			switch strings.TrimSpace(line) {
			case "SVC", "SYSCALL", "CALL\tAX":
				t.Errorf("%s: the result still runs %q", tc.goarch, strings.TrimSpace(line))
			}
		}
	}
}

func TestIsXsysLinuxAsm(t *testing.T) {
	for _, tc := range []struct {
		pkgpath, file, goos, goarch string
		want                        bool
	}{
		{"golang.org/x/sys/unix", "/mod/golang.org/x/sys@v0.49.0/unix/asm_linux_arm64.s", "cosmo", "arm64", true},
		{"cmd/vendor/golang.org/x/sys/unix", "asm_linux_amd64.s", "cosmo", "amd64", true},
		{"example.com/app/vendor/golang.org/x/sys/unix", "asm_linux_amd64.s", "cosmo", "amd64", true},
		{"golang.org/x/sys/unix", "asm_linux_arm64.s", "linux", "arm64", false},
		{"golang.org/x/sys/unix", "asm_linux_arm64.s", "cosmo", "amd64", false},
		{"golang.org/x/sys/unix", "asm_bsd_arm64.s", "cosmo", "arm64", false},
		{"golang.org/x/sys/cpu", "asm_linux_arm64.s", "cosmo", "arm64", false},
		{"example.com/notgolang.org/x/sys/unix", "asm_linux_arm64.s", "cosmo", "arm64", false},
	} {
		if got := isXsysLinuxAsm(tc.pkgpath, tc.file, tc.goos, tc.goarch); got != tc.want {
			t.Errorf("isXsysLinuxAsm(%q, %q, %q, %q) = %v, want %v", tc.pkgpath, tc.file, tc.goos, tc.goarch, got, tc.want)
		}
	}
}
