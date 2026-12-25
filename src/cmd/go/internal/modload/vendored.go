// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package modload

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"

	"golang.org/x/mod/module"
)

// ErrVendored says what to do in place of a copy of a dependency.
var ErrVendored = errors.New("this toolchain builds no copy of a dependency\n" +
	"\tgo.mod already names each dependency, so remove the copy\n" +
	"\tto change a dependency, fork its repository: go get FORK")

// VendorAllowed reports whether the main module may have a vendor directory.
// Only the modules of GOROOT do: they build before there is a module cache.
func VendorAllowed(ld *Loader) bool {
	return cfg.TestVendor || len(ld.MainModules.Versions()) > 0 &&
		!slices.ContainsFunc(ld.MainModules.Versions(), func(m module.Version) bool { return !ld.MainModules.InGorootSrc(m) })
}

// checkVendored returns an error for a command that would build the main module
// next to, or from, copies of its dependencies.
func checkVendored(ld *Loader) error {
	if VendorAllowed(ld) {
		return nil
	}
	if cfg.BuildModExplicit && cfg.BuildMod == "vendor" {
		return fmt.Errorf("-mod=vendor: %w", ErrVendored)
	}
	if buildsNothing() {
		return nil
	}
	for _, root := range ld.modRoots {
		if err := vendoredIn(filepath.Join(root, "vendor")); err != nil {
			return err
		}
	}
	return nil
}

// checkVendoredBelow is checkVendored for a vendor directory below the root of
// the main module.
func checkVendoredBelow(ld *Loader, root, dir string) error {
	if VendorAllowed(ld) || buildsNothing() || !slices.Contains(ld.modRoots, root) {
		return nil
	}
	return vendoredIn(dir)
}

// buildsNothing reports whether the command only reads and writes go.mod.
func buildsNothing() bool {
	switch cfg.CmdName {
	case "get", "mod download", "mod init", "mod tidy", "mod graph", "mod verify", "mod why":
		return true
	}
	return false
}

// vendoredIn returns an error when the vendor directory dir has Go packages.
// Other languages use the name too.
func vendoredIn(dir string) error {
	if info, err := fsys.Stat(dir); err != nil || !info.IsDir() {
		return nil
	}
	errFound := errors.New("found")
	err := fsys.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (strings.HasSuffix(path, ".go") || path == filepath.Join(dir, "modules.txt")) {
			return errFound
		}
		return nil
	})
	if err == nil {
		return nil
	}
	if err != errFound {
		return err
	}
	return fmt.Errorf("%s: %w", base.ShortPath(dir), ErrVendored)
}
