// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package imports

import (
	"bytes"
	"go/build/constraint"
	"strings"

	"internal/syslist"
)

// PlatformConstrained reports whether the name or the build constraint of a
// source file names an operating system, an architecture or cgo. Such a file
// is in the build on some hosts only. A file that names none is in the build
// on every host that sets the same other tags.
func PlatformConstrained(name string, content []byte) bool {
	if !MatchFile(name, map[string]bool{}) {
		return true
	}
	header, goBuild, _, err := parseFileHeader(content)
	if err != nil {
		// A header that does not parse is in no build. The caller reads that from ShouldBuild.
		return false
	}
	if goBuild != nil {
		expr, err := constraint.Parse(string(goBuild))
		return err == nil && namesPlatform(expr)
	}
	for _, line := range bytes.Split(header, []byte("\n")) {
		text := string(bytes.TrimSpace(line))
		if !constraint.IsPlusBuild(text) {
			continue
		}
		if expr, err := constraint.Parse(text); err == nil && namesPlatform(expr) {
			return true
		}
	}
	return false
}

// namesPlatform reports whether expr reads a platform tag.
func namesPlatform(expr constraint.Expr) bool {
	switch expr := expr.(type) {
	case *constraint.TagExpr:
		return isPlatformTag(expr.Tag)
	case *constraint.NotExpr:
		return namesPlatform(expr.X)
	case *constraint.AndExpr:
		return namesPlatform(expr.X) || namesPlatform(expr.Y)
	case *constraint.OrExpr:
		return namesPlatform(expr.X) || namesPlatform(expr.Y)
	}
	return false
}

// isPlatformTag reports whether tag is an operating system, an architecture,
// a feature level of an architecture such as amd64.v3, "unix" or "cgo".
func isPlatformTag(tag string) bool {
	if tag == "unix" || tag == "cgo" || syslist.KnownOS[tag] || syslist.KnownArch[tag] {
		return true
	}
	arch, _, isLevel := strings.Cut(tag, ".")
	return isLevel && syslist.KnownArch[arch]
}
