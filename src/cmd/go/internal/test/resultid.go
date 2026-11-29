// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package test

import (
	"fmt"

	"cmd/go/internal/cache"
	"cmd/go/internal/work"
)

// testResultID is the first key of a cached test result: the test binary,
// its arguments, the command that runs it and the host that runs it.
//
// A cosmo test binary is one file on every host, and it takes another path
// on each. Every CI host shares one store. Without the host in the key, a
// pass on Linux answers for a Mac.
func testResultID(binary string, cacheArgs []string, host string) cache.ActionID {
	h := cache.NewHash("testResult")
	fmt.Fprintf(h, "test binary %s args %q execcmd %q host %s", binary, cacheArgs, work.ExecCmd, host)
	return h.Sum()
}
