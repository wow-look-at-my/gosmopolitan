// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build !cosmo

package main

// xsysRawMarker starts the line the xsysraw child prints.
const xsysRawMarker = "xsysraw"

// xsysRawChild is the child of checkXsysRaw, which only a cosmo build starts.
func xsysRawChild() {}

// checkXsysRaw covers what the cosmo assembler does to golang.org/x/sys/unix.
func checkXsysRaw() { ok(xsysRawMarker, "skipped: not a cosmo build") }
