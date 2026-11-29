// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// linkedToolIDs answers the tool IDs of the tools linked into root's binary, as "name=id" pairs sorted by name and joined by commas.

package work

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"cmd/go/internal/cache"
	"cmd/go/internal/fsys"
	"cmd/go/internal/imports"
	"cmd/go/internal/load"
	"cmd/internal/buildid"
)

// toolIDScheme names how a tool ID is derived. An ID of another scheme never equals one of this scheme.
const toolIDScheme = "tool source v1"

// linkedToolIDs answers the tool IDs of the tools linked into root's binary,
// as "name=id" pairs sorted by name and joined by commas. Otherwise, "" when
// root links no tool. A tool is a GOROOT package directly under cmd.
//
// The ID hashes the platform-independent source of the tool: see toolSourceID.
// A binary that links the go command and its tools is rebuilt whenever any of
// its own code changes, and the tool ID must not. A compiler that is the same
// code reads the same cache entries from whichever binary carries it, on
// whichever host that binary runs.
func linkedToolIDs(root *Action) string {
	var tools []*Action
	seen := map[*Action]bool{}
	var walk func(act *Action)
	walk = func(act *Action) {
		if seen[act] {
			return
		}
		seen[act] = true
		if isBuiltPackage(act) && isToolPackage(act.Package.ImportPath) && act.Package.Goroot {
			tools = append(tools, act)
		}
		for _, dep := range act.Deps {
			walk(dep)
		}
	}
	walk(root)
	if len(tools) == 0 {
		return ""
	}

	var pairs []string
	for _, tool := range tools {
		name := strings.TrimPrefix(tool.Package.ImportPath, "cmd/")
		pairs = append(pairs, name+"="+toolSourceID(tool))
	}
	sort.Strings(pairs)
	return strings.Join(pairs, ",")
}

// toolSourceIDs holds the ID of each tool action. The link action ID and the link itself both ask for it.
var toolSourceIDs sync.Map // *Action -> string

// toolSourceID answers the ID of the tool that the action tool compiles. The
// ID hashes the source files that decide what the tool writes. The walk
// starts at the tool's main package. It reads each file this build selects
// that names no operating system, no architecture and no cgo. It follows the
// imports of those files only. So a file for one platform is not in the ID,
// and neither is a package that only such files import. The compiler writes
// the same object on every host: Go builds are reproducible across hosts. The
// code of one host therefore cannot decide the output, and a change to it
// must not empty every build cache. The compiler that built the tool is not
// in the ID for the same reason.
func toolSourceID(tool *Action) string {
	if id, ok := toolSourceIDs.Load(tool); ok {
		return id.(string)
	}
	packages := packageActions(tool)
	visited := map[string]bool{}
	queue := []string{tool.Package.ImportPath}
	var blocks []string
	for len(queue) > 0 {
		path := queue[0]
		queue = queue[1:]
		act := packages[path]
		// A package whose import map is not filled in names a vendored import as its source spells it.
		for _, vendor := range []string{"vendor/", "cmd/vendor/"} {
			if act == nil && packages[vendor+path] != nil {
				path = vendor + path
				act = packages[path]
			}
		}
		if act == nil || visited[path] {
			continue
		}
		visited[path] = true
		block, next := toolPackageSource(act)
		blocks = append(blocks, block)
		queue = append(queue, next...)
	}
	sort.Strings(blocks)
	// GODEBUG=gocachehash=1 prints each line this hash reads, as for a cache key.
	hash := cache.NewHash("tool " + tool.Package.ImportPath)
	fmt.Fprintf(hash, "%s\n", toolIDScheme)
	for _, block := range blocks {
		hash.Write([]byte(block))
	}
	id := buildid.HashToString(hash.Sum())
	toolSourceIDs.Store(tool, id)
	return id
}

// toolPackageSource answers the lines that describe one package of a tool,
// and the import paths the walk reads next.
func toolPackageSource(act *Action) (block string, next []string) {
	pkg := act.Package
	files, imported, ok := independentSources(pkg)
	if !ok {
		// There is no source to read, so the archive stands for it.
		block = fmt.Sprintf("package %s content %s\n", pkg.ImportPath, contentID(act.buildID))
		for _, dep := range act.Deps {
			if dep.Package != nil {
				next = append(next, dep.Package.ImportPath)
			}
		}
		return block, next
	}
	var text strings.Builder
	fmt.Fprintf(&text, "package %s\n", pkg.ImportPath)
	for _, file := range files {
		fmt.Fprintf(&text, "file %s %s\n", file.name, file.hash)
	}
	for _, path := range imported {
		if resolved, ok := pkg.ImportMap[path]; ok {
			path = resolved
		}
		next = append(next, path)
	}
	return text.String(), next
}

// keyedSources names, by package, a source file that no tool ID reads.
var keyedSources = map[string]string{
	"cmd/internal/cosmoape": "calls.go",
}

// sourceFile is one hashed source file of a package.
type sourceFile struct {
	name string
	hash string
}

// independentSources answers the source files of pkg that this build selects
// and that no platform constrains, sorted by name, and the imports those
// files name. It answers false when the directory of pkg cannot be read.
//
// A file that imports "C" is a cgo file, which is in the build only where cgo
// is. An embedded file is data of the package, so it is hashed too.
func independentSources(pkg *load.Package) (files []sourceFile, imported []string, ok bool) {
	if pkg.Dir == "" {
		return nil, nil, false
	}
	entries, err := fsys.ReadDir(pkg.Dir)
	if err != nil {
		return nil, nil, false
	}
	tags := imports.Tags()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		ext := filepath.Ext(name)
		if ext != ".go" && ext != ".s" && ext != ".h" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if keyedSources[pkg.ImportPath] == name {
			continue
		}
		content, err := fsys.ReadFile(filepath.Join(pkg.Dir, name))
		if err != nil {
			return nil, nil, false
		}
		if imports.PlatformConstrained(name, content) || !imports.ShouldBuild(content, tags) {
			continue
		}
		if ext == ".go" {
			var quoted []string
			if _, err := imports.ReadImports(bytes.NewReader(content), false, &quoted); err != nil {
				continue
			}
			paths := unquoteImports(quoted)
			if slices.Contains(paths, "C") {
				continue
			}
			imported = append(imported, paths...)
		}
		files = append(files, sourceFile{name: name, hash: contentHash(content)})
	}
	for _, name := range pkg.EmbedFiles {
		content, err := fsys.ReadFile(filepath.Join(pkg.Dir, name))
		if err != nil {
			return nil, nil, false
		}
		files = append(files, sourceFile{name: "embed " + filepath.ToSlash(name), hash: contentHash(content)})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	sort.Strings(imported)
	return files, slices.Compact(imported), true
}

// unquoteImports answers the import paths ReadImports found, without their
// quotes.
func unquoteImports(quoted []string) []string {
	paths := make([]string, 0, len(quoted))
	for _, text := range quoted {
		if path, err := strconv.Unquote(text); err == nil {
			paths = append(paths, path)
		}
	}
	return paths
}

// contentHash answers the hash of a file's bytes, in the form of a build ID
// half.
func contentHash(content []byte) string {
	return buildid.HashToString(sha256.Sum256(content))
}

// packageActions answers the action of each package reachable from top in the
// action graph, by import path. It reads the action graph, because go build
// leaves Package.Deps empty. Only go list fills that field.
func packageActions(top *Action) map[string]*Action {
	actions := map[string]*Action{}
	seen := map[*Action]bool{}
	var walk func(act *Action)
	walk = func(act *Action) {
		if seen[act] {
			return
		}
		seen[act] = true
		if isBuiltPackage(act) || (act.Mode == "embedded std" && act.Package != nil && act.buildID != "") {
			actions[act.Package.ImportPath] = act
		}
		for _, dep := range act.Deps {
			walk(dep)
		}
	}
	walk(top)
	return actions
}

// isBuiltPackage reports whether act compiled a package and knows its build ID.
func isBuiltPackage(act *Action) bool {
	return act.Mode == "build" && act.Package != nil && act.buildID != ""
}

// isToolPackage reports whether path names a tool: cmd/<name> and nothing
// deeper.
func isToolPackage(path string) bool {
	rest, ok := strings.CutPrefix(path, "cmd/")
	return ok && rest != "" && !strings.Contains(rest, "/")
}
