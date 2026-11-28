// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package test

import (
	"strings"
	"testing"
)

func TestResultIDNamesTheHost(t *testing.T) {
	args := []string{"-test.v"}
	linux := testResultID("binary", args, "linux/arm64")
	if again := testResultID("binary", args, "linux/arm64"); again != linux {
		t.Errorf("one binary on one host has two keys: %x and %x", linux, again)
	}
	for _, host := range []string{"darwin/arm64", "windows/arm64", "linux/amd64"} {
		if testResultID("binary", args, host) == linux {
			t.Errorf("a result from %s answers for linux/arm64", host)
		}
	}
	if testResultID("other", args, "linux/arm64") == linux {
		t.Error("another binary has the same key")
	}
}

func TestHostNamesASystemAndAnArchitecture(t *testing.T) {
	system, arch, ok := strings.Cut(testHost(), "/")
	if !ok || system == "" || arch == "" {
		t.Fatalf("testHost() = %q, want system/architecture", testHost())
	}
	// A go command built for cosmo must name the host under it, not the target.
	if system == "cosmo" {
		t.Errorf("testHost() = %q names the target, which every host shares", testHost())
	}
}
