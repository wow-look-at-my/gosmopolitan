// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package work

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cmd/go/internal/load"
)

// sourceTree is a GOROOT-shaped tree of a tool: cmd/compile imports its ssa
// package and runtime. The runtime package has a file for every platform, a
// file one operating system owns by name, and a file one owns by constraint.
// Only that last file imports internal/onlycosmo.
var sourceTree = map[string]string{
	"cmd/compile/main.go":              "package main\n\nimport (\n\t\"cmd/compile/internal/ssa\"\n\t\"runtime\"\n)\n\nfunc main() { ssa.Compile(); runtime.GC() }\n",
	"cmd/compile/internal/ssa/ssa.go":  "package ssa\n\nfunc Compile() {}\n",
	"runtime/proc.go":                  "package runtime\n\nfunc GC() {}\n",
	"runtime/os_cosmo.go":              "package runtime\n\nconst host = 1\n",
	"runtime/thread.go":                "//go:build cosmo && arm64\n\npackage runtime\n\nimport \"internal/onlycosmo\"\n\nconst threads = onlycosmo.Threads\n",
	"runtime/proc_test.go":             "package runtime\n",
	"internal/onlycosmo/onlycosmo.go":  "package onlycosmo\n\nconst Threads = 2\n",
	"cmd/compile/internal/ssa/doc.txt": "not source\n",
}

// writeSourceTree writes the tree under a new directory, with edits applied.
func writeSourceTree(t *testing.T, edits map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range sourceTree {
		if edit, ok := edits[name]; ok {
			content = edit
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// sourceGraph links a main package that imports cmd/compile from the tree at
// root. archive is the content ID of every archive: the compiler that built
// the tool decides it.
func sourceGraph(root, archive string) *Action {
	pkg := func(path string) *load.Package {
		p := &load.Package{}
		p.ImportPath = path
		p.Goroot = true
		p.Dir = filepath.Join(root, filepath.FromSlash(path))
		return p
	}
	built := func(path string, deps ...*Action) *Action {
		return &Action{Mode: "build", Package: pkg(path), buildID: "action/" + archive, Deps: deps}
	}
	only := built("internal/onlycosmo")
	runtime := built("runtime", only)
	ssa := built("cmd/compile/internal/ssa", runtime)
	compile := built("cmd/compile", ssa, runtime)
	main := &Action{Mode: "build", Package: &load.Package{}, buildID: "action/main", Deps: []*Action{compile}}
	main.Package.ImportPath = "example.com/tool"
	return &Action{Mode: "link", Package: main.Package, Deps: []*Action{main}}
}

// treeToolIDs answers the tool IDs of the tree with edits applied.
func treeToolIDs(t *testing.T, edits map[string]string, archive string) string {
	t.Helper()
	ids := linkedToolIDs(sourceGraph(writeSourceTree(t, edits), archive))
	if !strings.HasPrefix(ids, "compile=") || strings.Contains(ids, ",") {
		t.Fatalf("linkedToolIDs = %q, want a single compile entry", ids)
	}
	return ids
}

// The ID names the source of the tool. The directory the tree sits in and
// the compiler that built the archives are not in it.
func TestToolIDIsTheSameForEveryCheckoutAndCompiler(t *testing.T) {
	first := treeToolIDs(t, nil, "compiler1")
	if again := treeToolIDs(t, nil, "compiler2"); again != first {
		t.Errorf("another compiler built the same source and the tool ID moved: %q became %q", first, again)
	}
}

// A change to a file of one platform leaves the ID alone, by name or by
// constraint. So does a package that only such a file imports, and a file
// that is not source.
func TestToolIDIgnoresPlatformSource(t *testing.T) {
	first := treeToolIDs(t, nil, "compiler1")
	for name, edit := range map[string]string{
		"runtime/os_cosmo.go":              "package runtime\n\nconst host = 2\n",
		"runtime/thread.go":                "//go:build cosmo && arm64\n\npackage runtime\n\nimport \"internal/onlycosmo\"\n\nconst threads = onlycosmo.Threads + 1\n",
		"internal/onlycosmo/onlycosmo.go":  "package onlycosmo\n\nconst Threads = 3\n",
		"runtime/proc_test.go":             "package runtime\n\nconst inTest = true\n",
		"cmd/compile/internal/ssa/doc.txt": "still not source\n",
	} {
		if moved := treeToolIDs(t, map[string]string{name: edit}, "compiler1"); moved != first {
			t.Errorf("%s changed and the tool ID moved: %q became %q", name, first, moved)
		}
	}
}

// A change to a file every platform builds moves the ID, in the tool's own
// package and in a package it imports.
func TestToolIDFollowsSharedSource(t *testing.T) {
	first := treeToolIDs(t, nil, "compiler1")
	for name, edit := range map[string]string{
		"cmd/compile/main.go":             sourceTree["cmd/compile/main.go"] + "\nconst changed = true\n",
		"cmd/compile/internal/ssa/ssa.go": "package ssa\n\nfunc Compile() { println() }\n",
		"runtime/proc.go":                 "package runtime\n\nfunc GC() { println() }\n",
	} {
		if moved := treeToolIDs(t, map[string]string{name: edit}, "compiler1"); moved == first {
			t.Errorf("%s changed and the tool ID stayed %q", name, first)
		}
	}
}

// A vendored package is read under its vendor path when the importer carries
// no import map for it.
func TestToolIDReadsAVendoredImport(t *testing.T) {
	vendored := func(body string) string {
		root := writeSourceTree(t, map[string]string{
			"cmd/compile/main.go": "package main\n\nimport \"golang.org/x/arch\"\n\nfunc main() { arch.Use() }\n",
		})
		dir := filepath.Join(root, "cmd", "vendor", "golang.org", "x", "arch")
		if err := os.MkdirAll(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "arch.go"), []byte(body), 0o666); err != nil {
			t.Fatal(err)
		}
		graph := sourceGraph(root, "compiler1")
		compile := graph.Deps[0].Deps[0]
		arch := &Action{Mode: "build", Package: &load.Package{}, buildID: "action/compiler1"}
		arch.Package.ImportPath = "cmd/vendor/golang.org/x/arch"
		arch.Package.Goroot = true
		arch.Package.Dir = dir
		compile.Deps = append(compile.Deps, arch)
		return linkedToolIDs(graph)
	}
	first := vendored("package arch\n\nfunc Use() {}\n")
	if moved := vendored("package arch\n\nfunc Use() { println() }\n"); moved == first {
		t.Errorf("a vendored package changed and the tool ID stayed %q", first)
	}
}

// The table of calls is data the compile keys carry, so no tool ID reads its
// file. Every other file of that package is in the ID.
func TestToolIDLeavesOutAKeyedSourceFile(t *testing.T) {
	const pkgPath = "cmd/internal/cosmoape"
	if keyedSources[pkgPath] != "calls.go" {
		t.Fatalf("keyedSources[%q] = %q, and this test edits calls.go", pkgPath, keyedSources[pkgPath])
	}
	withTable := func(table, mark string) string {
		root := writeSourceTree(t, map[string]string{
			"cmd/compile/main.go": "package main\n\nimport \"cmd/internal/cosmoape\"\n\nfunc main() { _ = cosmoape.Mark }\n",
		})
		dir := filepath.Join(root, filepath.FromSlash(pkgPath))
		if err := os.MkdirAll(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"calls.go": table, "callmark.go": mark} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		graph := sourceGraph(root, "compiler1")
		compile := graph.Deps[0].Deps[0]
		cosmoape := &Action{Mode: "build", Package: &load.Package{}, buildID: "action/compiler1"}
		cosmoape.Package.ImportPath = pkgPath
		cosmoape.Package.Goroot = true
		cosmoape.Package.Dir = dir
		compile.Deps = append(compile.Deps, cosmoape)
		return linkedToolIDs(graph)
	}
	const table = "package cosmoape\n\nvar Calls = map[int64]string{1: \"one\"}\n"
	const mark = "package cosmoape\n\nconst Mark = \"mark.\"\n"
	first := withTable(table, mark)
	if moved := withTable("package cosmoape\n\nvar Calls = map[int64]string{}\n", mark); moved != first {
		t.Errorf("the table changed and the tool ID moved: %q became %q", first, moved)
	}
	if moved := withTable(table, "package cosmoape\n\nconst Mark = \"other.\"\n"); moved == first {
		t.Errorf("another file of the package changed and the tool ID stayed %q", first)
	}
}

// A file that stops naming a platform enters the ID, and so does the package
// it imports.
func TestToolIDReadsAFileOnceNoPlatformConstrainsIt(t *testing.T) {
	shared := map[string]string{"runtime/thread.go": "package runtime\n\nimport \"internal/onlycosmo\"\n\nconst threads = onlycosmo.Threads\n"}
	first := treeToolIDs(t, shared, "compiler1")
	if first == treeToolIDs(t, nil, "compiler1") {
		t.Errorf("runtime/thread.go lost its constraint and the tool ID stayed %q", first)
	}
	edited := map[string]string{"runtime/thread.go": shared["runtime/thread.go"], "internal/onlycosmo/onlycosmo.go": "package onlycosmo\n\nconst Threads = 3\n"}
	if moved := treeToolIDs(t, edited, "compiler1"); moved == first {
		t.Errorf("a package that a shared file imports changed and the tool ID stayed %q", first)
	}
}
