// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build !cosmo

package main

const xsysExitMarker = "xsysexit"

// xsysExitChild is the child of a check that only a cosmo build carries.
func xsysExitChild() {}

// checkXsysCalls covers calls issued by Linux number, which only a cosmo build can issue on every host.
func checkXsysCalls() { ok("xsyscalls", "skipped: not a cosmo build") }
