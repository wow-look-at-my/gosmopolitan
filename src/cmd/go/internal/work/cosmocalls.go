// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// cosmocalls.go keys a compile on the table of Linux calls that a macOS host does not answer.

package work

import (
	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/internal/cosmoape"
)

// darwinCallsKey answers the line a compile key carries for the table
// cosmoape.DarwinUnanswered, or "" for a compile that does not read it. The
// compiler marks the unanswered calls of a cosmo/arm64 package from that
// table (cmd/compile/internal/cosmocalls.Mark) and reads it for no other
// target. No tool ID reads the table (keyedSources), so this line is what
// tells two tables apart.
func (b *Builder) darwinCallsKey() string {
	if !readsDarwinCalls(cfg.Goos, cfg.Goarch) {
		return ""
	}
	path := base.ToolCmd("compile")
	return darwinCallsLine(linkedHere("compile", path), func() string { return b.fileHash(path[0]) })
}

// readsDarwinCalls reports whether a compile for the target reads the table.
// The macOS host runs the arm64 code of a cosmo program.
func readsDarwinCalls(goos, goarch string) bool {
	return goos == "cosmo" && goarch == "arm64"
}

// darwinCallsLine answers the key line. A compiler linked into this binary
// reads this binary's table. The table of another binary is not known here,
// so the hash of that binary's file stands for it.
func darwinCallsLine(linked bool, compilerFile func() string) string {
	if linked {
		return "darwin unanswered " + cosmoape.DarwinUnansweredID() + "\n"
	}
	file := compilerFile()
	if file == "" {
		base.Fatalf("go: the compiler is another program, and its file cannot be hashed for the table of calls it reads")
	}
	return "darwin unanswered file " + file + "\n"
}
