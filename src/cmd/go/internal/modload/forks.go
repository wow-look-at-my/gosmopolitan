// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// forks.go holds Fork.

package modload

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"cmd/go/internal/cfg"
	"cmd/go/internal/gover"
	"cmd/go/internal/modfetch"
	"cmd/go/internal/modfetch/codehost"
	"cmd/go/internal/orgmod"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

// A module has a name, which its go.mod file declares, and a place, which is
// the path it is fetched from.

// A Fork is a module at a place that is not its name.
type Fork struct {
	Name   string
	Place  module.Version
	Branch string // the branch of an org repository that go.mod is to name, or ""
}

// OrgForkBranch returns the branch that rev, the version in a query for the org
// repository at path, names. It returns "" for a query that names none. A
// version or a commit is an error: a build follows the head of a branch.
func OrgForkBranch(path, rev string) (string, error) {
	switch rev {
	case "", "latest", "upgrade", "patch", orgDefaultRev, orgmod.Placeholder(path):
		return "", nil
	}
	const minHash = 7
	if module.CanonicalVersion(rev) == rev || len(rev) >= minHash && codehost.AllHex(rev) {
		return "", fmt.Errorf("a build follows a branch of %s, so name a branch in place of %s", path, rev)
	}
	return rev, nil
}

// MajorFork finds the fork whose plain repository has path in it, when the name
// of the fork ends in a major version. The place of such a fork ends in it too,
// as the module system asks for in the path of its versions. It returns the fork
// with no version, and path with the major version in it, or "" for any other
// path. It reads repositories, so it is for a path that failed to resolve.
func MajorFork(ld *Loader, ctx context.Context, path, rev string) (Fork, string) {
	for plain := path; strings.Contains(plain, "/"); plain = plain[:strings.LastIndexByte(plain, '/')] {
		name, err := ld.Fetcher().NameAt(ctx, plain, rev)
		if err != nil || name == "" {
			continue
		}
		base, major, ok := module.SplitPathVersion(name)
		_, placed, _ := module.SplitPathVersion(plain)
		if !ok || !strings.HasPrefix(major, "/") || placed != "" || base == plain {
			return Fork{}, ""
		}
		place := plain + major
		return Fork{Name: name, Place: module.Version{Path: place}}, place + strings.TrimPrefix(path, plain)
	}
	return Fork{}, ""
}

// isPlace reports whether asked is the place of a fork, or the plain repository
// of a place that ends in a major version.
func isPlace(place, asked string) bool {
	base, major, ok := module.SplitPathVersion(place)
	return place == asked || ok && strings.HasPrefix(major, "/") && base == asked
}

// setBranch makes branch the one that a line of go.mod names.
func setBranch(line *modfile.Line, branch string) {
	line.Suffix = slices.DeleteFunc(line.Suffix, func(c modfile.Comment) bool { return orgmod.Branch([]string{c.Token}) != "" })
	line.Suffix = append(line.Suffix, modfile.Comment{Token: "// branch=" + branch, Suffix: true})
}

// ForkName returns the name of the module at m, or "" when m is at its own name.
func ForkName(ld *Loader, ctx context.Context, m module.Version) string {
	m, err := resolveOrgRequire(ld, ctx, m)
	if err != nil {
		return ""
	}
	return forkName(ld, m)
}

func forkName(ld *Loader, m module.Version) string {
	if m.Version == "" || m.Version == "none" || gover.IsToolchain(m.Path) {
		return ""
	}
	summary, err := rawGoModSummary(ld, m)
	if summary == nil || err != nil && !errors.Is(err, gover.ErrTooNew) || summary.module.Path == m.Path {
		return ""
	}
	return summary.module.Path
}

// ZeroVersion returns a version of path that is below every real one. A fork
// that nothing else requires by name is required at this version.
func ZeroVersion(path string) string {
	if orgmod.IsOrg(path) {
		return orgmod.Placeholder(path)
	}
	if _, pathMajor, ok := module.SplitPathVersion(path); ok && len(pathMajor) > 0 {
		return module.ZeroPseudoVersion(pathMajor[1:])
	}
	return module.ZeroPseudoVersion("v0")
}

// EditForks adds forks to the main module's go.mod file, and drops the forks at
// the given places. It loads go.mod again.
func EditForks(ld *Loader, ctx context.Context, add []Fork, drop []string) {
	ld.addForks = append(ld.addForks, add...)
	ld.dropForks = append(ld.dropForks, drop...)
	ld.requirements = nil
	LoadModFile(ld, ctx)
}

// HasForkAt reports whether the main module's go.mod file names a fork at place.
func HasForkAt(ld *Loader, place string) bool {
	return slices.ContainsFunc(ModFile(ld).Replace, func(r *modfile.Replace) bool { return isForkAt(r, place) })
}

func isForkAt(r *modfile.Replace, place string) bool {
	return isPlace(r.New.Path, place) && r.New.Version != "" && r.Old.Path != place
}

// recordForks puts each fork that modFile requires by its place into the form
// that names it. It reports whether modFile changed.
func recordForks(ld *Loader, ctx context.Context, modFile *modfile.File) (changed bool, err error) {
	if !orgResolvable() {
		return false, nil
	}
	for _, place := range ld.dropForks {
		for _, r := range slices.Clone(modFile.Replace) {
			if isForkAt(r, place) {
				name := r.Old.Path // DropReplace clears r
				modFile.DropReplace(name, r.Old.Version)
				dropZeroRequire(modFile, name)
				changed = true
			}
		}
	}
	for _, f := range ld.addForks {
		modFile.DropRequire(f.Place.Path)
		requireName(modFile, f.Name, false)
		if err := modFile.AddReplace(f.Name, "", f.Place.Path, orgmod.PlaceholderModule(f.Place).Version); err != nil {
			return false, err
		}
		if f.Branch != "" {
			setBranch(replaceLine(modFile, f.Name), f.Branch)
		}
		changed = true
	}

	for _, r := range slices.Clone(modFile.Require) {
		place := r.Mod
		// The go.mod file of an org module is read in any case. Another module's
		// is worth the read only when the main module uses it.
		if place.Path == "" || r.Indirect && !orgmod.IsOrg(place.Path) || Replacement(ld, place).Path != "" {
			continue
		}
		if !orgmod.IsOrg(place.Path) && mustHaveSums(ld) &&
			!modfetch.HaveSum(ld.Fetcher(), module.Version{Path: place.Path, Version: place.Version + "/go.mod"}) {
			continue
		}
		name := ForkName(ld, ctx, place)
		if name == "" && orgmod.IsOrg(place.Path) {
			if _, err := resolveOrgRequire(ld, ctx, place); err != nil {
				fork, _ := MajorFork(ld, ctx, place.Path, orgNamedBranch(ld, place.Path))
				name, place = fork.Name, orgmod.PlaceholderModule(fork.Place)
			}
		}
		if name == "" {
			continue
		}
		comments, indirect := lineComments(r.Syntax), r.Indirect
		for _, other := range modFile.Replace {
			if other.Old.Path == name && other.New.Path != place.Path {
				return false, fmt.Errorf("go.mod requires %s, which is a fork of %s, and replaces %s with %s: keep one of them", place.Path, name, name, other.New.Path)
			}
		}
		modFile.DropRequire(r.Mod.Path)
		requireName(modFile, name, indirect)
		changed = true
		if HasForkAt(ld, place.Path) {
			// The file has the usual form too.
			continue
		}
		if err := modFile.AddReplace(name, "", place.Path, place.Version); err != nil {
			return false, err
		}
		line := replaceLine(modFile, name)
		line.Suffix = append(line.Suffix, comments...)
	}
	if changed {
		modFile.Cleanup()
	}
	return changed, nil
}

// replaceLine returns the line that replaces name, which has to be there.
func replaceLine(modFile *modfile.File, name string) *modfile.Line {
	return modFile.Replace[slices.IndexFunc(modFile.Replace, func(r *modfile.Replace) bool { return r.Old.Path == name })].Syntax
}

// dropZeroRequire drops the requirement on name that only a fork of it meets.
func dropZeroRequire(modFile *modfile.File, name string) {
	for _, r := range modFile.Require {
		if r.Mod.Path == name && r.Mod.Version == ZeroVersion(name) && !orgmod.IsOrg(name) {
			modFile.DropRequire(name)
			return
		}
	}
}

func requireName(modFile *modfile.File, name string, indirect bool) {
	for _, r := range modFile.Require {
		if r.Mod.Path == name {
			return
		}
	}
	modFile.AddNewRequire(name, ZeroVersion(name), indirect)
}

// lineComments returns the comments of a require line, without its indirect mark.
func lineComments(line *modfile.Line) []modfile.Comment {
	var kept []modfile.Comment
	for _, c := range line.Suffix {
		rest, marked := strings.CutPrefix(c.Token, "// indirect")
		if rest = strings.TrimLeft(rest, "; "); !marked {
			kept = append(kept, c)
		} else if rest != "" {
			c.Token = "// " + rest
			kept = append(kept, c)
		}
	}
	return kept
}

// forkReplaces returns the replace lines of a dependency's go.mod file that name
// a fork. modfile.ParseLax drops every replace line of a dependency.
func forkReplaces(name string, f *modfile.File) []modfile.Replace {
	var lines modfile.FileSyntax
	for _, stmt := range f.Syntax.Stmt {
		switch stmt := stmt.(type) {
		case *modfile.Line:
			if len(stmt.Token) > 0 && stmt.Token[0] == "replace" {
				lines.Stmt = append(lines.Stmt, stmt)
			}
		case *modfile.LineBlock:
			if len(stmt.Token) > 0 && stmt.Token[0] == "replace" {
				lines.Stmt = append(lines.Stmt, stmt)
			}
		}
	}
	if len(lines.Stmt) == 0 {
		return nil
	}
	parsed, err := modfile.Parse(name, modfile.Format(&lines), nil)
	if err != nil {
		// The author of the module sees this error when building it.
		return nil
	}
	var forks []modfile.Replace
	for _, r := range parsed.Replace {
		if r.New.Version != "" && r.New.Path != r.Old.Path {
			forks = append(forks, modfile.Replace{Old: r.Old, New: r.New})
		}
	}
	return forks
}

// SetOrgForks takes over the forks that the org modules among required build
// with, and those of each org module below them. A fork is part of what the org
// vetted, so its users need no line of their own. A dependency outside the org
// cannot swap a module of the whole build: its replace lines stay its own.
func (ld *Loader) SetOrgForks(ctx context.Context, required []module.Version) error {
	ld.orgForks = nil
	if !orgResolvable() {
		return nil
	}
	forks := map[module.Version]module.Version{}
	namedBy := map[module.Version]string{}
	add := func(by string, old, new module.Version) error {
		if ld.MainModules.Contains(old.Path) || Replacement(ld, old).Path != "" {
			return nil
		}
		if prev, ok := forks[old]; ok {
			if prev.Path != new.Path {
				return fmt.Errorf("%s builds %s from %s, and %s builds it from %s\n\tto pick one: go mod edit -replace=%s=PLACE@VERSION",
					namedBy[old], old.Path, prev.Path, by, new.Path, old.Path)
			}
			if gover.ModCompare(new.Path, prev.Version, new.Version) >= 0 {
				return nil
			}
		}
		forks[old], namedBy[old] = new, by
		return nil
	}

	seen := map[string]bool{}
	for queue := slices.Clone(required); len(queue) > 0; queue = queue[1:] {
		m := queue[0]
		if !orgmod.IsOrg(m.Path) || seen[m.Path] || ld.MainModules.Contains(m.Path) {
			continue
		}
		seen[m.Path] = true
		m, err := resolveOrgRequire(ld, ctx, m)
		if err != nil {
			// The graph load reports this error, and the one below.
			continue
		}
		summary, err := rawGoModSummary(ld, resolveReplacement(ld, m))
		if summary == nil || err != nil {
			continue
		}
		for _, r := range summary.forks {
			if err := add(m.Path, r.Old, r.New); err != nil {
				return err
			}
		}
		for _, r := range summary.require {
			if !orgmod.IsOrg(r.Path) {
				continue
			}
			if name := ForkName(ld, ctx, r); name != "" {
				if err := add(m.Path, module.Version{Path: name}, r); err != nil {
					return err
				}
			}
		}
		queue = append(queue, summary.require...)
	}
	if len(forks) > 0 {
		ld.orgForks = forks
	}
	return nil
}

// forkAt returns the name of the fork that this build has at place, or "".
func forkAt(ld *Loader, place string) string {
	find := func(replace map[module.Version]module.Version) string {
		for old, new := range replace {
			if isPlace(new.Path, place) && new.Version != "" && old.Path != place && ForkName(ld, context.TODO(), new) == old.Path {
				return old.Path
			}
		}
		return ""
	}
	if name := find(ld.outsideModuleReplace); name != "" {
		return name
	}
	if ld.MainModules != nil {
		for _, v := range ld.MainModules.Versions() {
			if index := ld.MainModules.Index(v); index != nil {
				if name := find(index.replace); name != "" {
					return name
				}
			}
		}
	}
	return find(ld.orgForks)
}

// nameForks returns summary with each requirement on the place of a fork made
// one on its name. It does not modify the cached summary.
func nameForks(ld *Loader, summary *modFileSummary) *modFileSummary {
	if cfg.BuildMod == "vendor" {
		return summary
	}
	named := summary
	for i, r := range summary.require {
		name := forkAt(ld, r.Path)
		if name == "" {
			continue
		}
		if named == summary {
			named = new(modFileSummary)
			*named = *summary
			named.require = slices.Clone(summary.require)
		}
		named.require[i] = module.Version{Path: name, Version: ZeroVersion(name)}
	}
	return named
}

// A ForkRequiredError says that a module outside the org requires a fork by its
// place, which only the main module can settle.
type ForkRequiredError struct {
	Fork     Fork
	Required string // the path of the requirement
}

func (e *ForkRequiredError) Error() string {
	msg := fmt.Sprintf("parsing go.mod:\n"+
		"\tmodule declares its path as: %s\n"+
		"\t        but was required as: %s", e.Fork.Name, e.Required)
	if e.Required == e.Fork.Place.Path {
		msg += fmt.Sprintf("\n\tto build %s from this fork: go mod edit -replace=%s=%s", e.Fork.Name, e.Fork.Name, e.Fork.Place)
	}
	return msg
}

// A ForkImportError reports an import of a package at the place of its fork.
type ForkImportError struct {
	Path string // the path in the import
	Fork Fork
	Used bool // go.mod already names the fork
}

func (e *ForkImportError) ImportPath() string { return e.Path }

func (e *ForkImportError) Error() string {
	msg := fmt.Sprintf("%s is a fork of %s, whose packages keep their names: import %s", e.Fork.Place.Path, e.Fork.Name, e.Fork.Rename(e.Path))
	if !e.Used {
		msg += "\n\tto build with the fork: go get " + e.Fork.Place.Path
	}
	return msg
}

// Rename returns path with the place of the fork at its start made its name.
func (f Fork) Rename(path string) string {
	return f.Name + strings.TrimPrefix(path, f.Place.Path)
}

// checkForkImport returns an error when a fork explains why the build has no
// package at path. Either the path is below the place of a fork, or a
// dependency requires a fork that has the package by its place.
func checkForkImport(ld *Loader, ctx context.Context, path string, rs *Requirements) error {
	for place := path; place != ""; place = place[:max(strings.LastIndexByte(place, '/'), 0)] {
		if name := forkAt(ld, place); name != "" {
			return &ForkImportError{Path: path, Fork: Fork{Name: name, Place: module.Version{Path: place}}, Used: true}
		}
	}
	mg, err := rs.Graph(ld, ctx)
	if err != nil {
		return err
	}
	for _, m := range mg.BuildList() {
		if m.Version == "" || Replacement(ld, m).Path != "" ||
			mustHaveSums(ld) && !modfetch.HaveSum(ld.Fetcher(), module.Version{Path: m.Path, Version: m.Version + "/go.mod"}) {
			continue
		}
		if name := forkName(ld, m); name != "" && maybeInModule(path, name) {
			return module.VersionError(m, &ForkRequiredError{Fork: Fork{Name: name, Place: m}, Required: m.Path})
		}
	}
	return nil
}
