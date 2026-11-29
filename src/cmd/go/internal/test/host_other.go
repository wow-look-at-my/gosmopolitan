// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build !cosmo

package test

import "runtime"

// testHost names the system that runs a test binary.
func testHost() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}
