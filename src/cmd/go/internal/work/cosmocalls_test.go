// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package work

import (
	"testing"

	"cmd/go/internal/cfg"
	"cmd/internal/cosmoape"
)

// Only a compile for cosmo/arm64 reads the table of calls, so only its key
// carries the table. A change to the table then leaves every other target's
// objects in the cache.
func TestDarwinCallsKeyIsForCosmoArm64Alone(t *testing.T) {
	t.Serial("cfg.Goos and cfg.Goarch are package globals that decide what any concurrent build would target")
	goos, goarch := cfg.Goos, cfg.Goarch
	t.Cleanup(func() { cfg.Goos, cfg.Goarch = goos, goarch })

	builder := &Builder{}
	for _, target := range []struct{ goos, goarch string }{
		{"cosmo", "amd64"}, {"linux", "arm64"}, {"linux", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}, {"js", "wasm"},
	} {
		cfg.Goos, cfg.Goarch = target.goos, target.goarch
		if line := builder.darwinCallsKey(); line != "" {
			t.Errorf("a compile for %s/%s carries %q, and it reads no table of calls", target.goos, target.goarch, line)
		}
	}

	if !readsDarwinCalls("cosmo", "arm64") {
		t.Error("a compile for cosmo/arm64 reads the table of calls, and its key does not carry it")
	}
}

// A linked compiler reads this binary's table. Another program's table is
// not known, so its file stands for it.
func TestDarwinCallsLineNamesTheTableTheCompilerReads(t *testing.T) {
	unread := func() string {
		t.Error("the key of a linked compiler hashed a file")
		return ""
	}
	if got, want := darwinCallsLine(true, unread), "darwin unanswered "+cosmoape.DarwinUnansweredID()+"\n"; got != want {
		t.Errorf("a linked compiler: key line %q, want %q", got, want)
	}
	if got, want := darwinCallsLine(false, func() string { return "filehash" }), "darwin unanswered file filehash\n"; got != want {
		t.Errorf("a compiler in another program: key line %q, want %q", got, want)
	}
}
