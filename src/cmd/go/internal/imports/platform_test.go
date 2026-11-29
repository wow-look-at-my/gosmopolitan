// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package imports

import "testing"

func TestPlatformConstrained(t *testing.T) {
	for _, test := range []struct {
		name    string
		content string
		want    bool
	}{
		{"proc.go", "package runtime\n", false},
		{"os_cosmo.go", "package runtime\n", true},
		{"asm_arm64.s", "#include \"textflag.h\"\n", true},
		{"sys_linux_amd64.go", "package runtime\n", true},
		// A name with no underscore before the word names no platform.
		{"linux.go", "package runtime\n", false},
		{"syscall_cosmo_msg.go", "package syscall\n", false},
		{"syscall_cosmo_msg.go", "//go:build cosmo\n\npackage syscall\n", true},
		{"generic.go", "//go:build !amd64 && !arm64\n\npackage bytealg\n", true},
		{"unix.go", "// Copyright\n\n//go:build unix\n\npackage os\n", true},
		{"cgo.go", "//go:build cgo\n\npackage net\n", true},
		{"level.go", "//go:build amd64.v3\n\npackage math\n", true},
		{"old.go", "// +build darwin\n\npackage os\n", true},
		// These tags are the same on every host.
		{"exp.go", "//go:build goexperiment.swissmap\n\npackage maps\n", false},
		{"purego.go", "//go:build !purego && gc\n\npackage sha256\n", false},
		{"ignore.go", "//go:build ignore\n\npackage main\n", false},
		// A constraint after the package clause is a comment.
		{"late.go", "package main\n\n//go:build linux\n", false},
	} {
		if got := PlatformConstrained(test.name, []byte(test.content)); got != test.want {
			t.Errorf("PlatformConstrained(%q, %q) = %v, want %v", test.name, test.content, got, test.want)
		}
	}
}
