// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"os"

	"cmd/go/internal/base"
	"cmd/go/internal/modload"
)

// pipelineTestEnv is set by go-toolchain on the go test commands it starts.
// go-toolchain spells the same name in src/runner.
const pipelineTestEnv = "GO_TOOLCHAIN_PIPELINE_TEST"

// refuseForkMark ends the command when a main module has the fork mark and
// go-toolchain did not start it. A bare go test skips the checks go-toolchain
// runs beside the tests.
func refuseForkMark(ld *modload.Loader) {
	if os.Getenv(pipelineTestEnv) != "" {
		return
	}
	for _, m := range ld.MainModules.Versions() {
		file := ld.MainModules.ModFile(m)
		if file == nil {
			continue
		}
		for _, g := range file.Godebug {
			if g.Key == modload.ForkGodebug {
				base.Fatalf("go: go test does not run in module %s, whose go.mod has godebug %s=1: run go-toolchain", m.Path, g.Key)
			}
		}
	}
}
