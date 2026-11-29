// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package cosmo_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The test below reads source. It runs on every host, because what a macOS
// host answers is decided by the cases of the dispatch, and those are text.

const (
	coverageSyscallDir = "../../../../syscall"
	coverageTable      = "zsysnum_cosmo_arm64.go"
	coverageList       = "testdata/darwin-unanswered.txt"
)

// coverageFiles parses the Go files of a directory that a darwin arm64 build
// of the cosmo target compiles.
func coverageFiles(t *testing.T, dir string) []*ast.File {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range names {
		base := filepath.Base(name)
		if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_amd64.go") || !strings.Contains(base, "cosmo") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		t.Fatalf("no source in %s", dir)
	}
	return files
}

// coverageConsts is the integer constants files declare with a plain value or
// with the name of another.
func coverageConsts(files []*ast.File) map[string]int {
	exprs := map[string]ast.Expr{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, isGen := decl.(*ast.GenDecl)
			if !isGen || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				for idx, name := range value.Names {
					if idx < len(value.Values) {
						exprs[name.Name] = value.Values[idx]
					}
				}
			}
		}
	}
	consts := map[string]int{}
	var resolve func(expr ast.Expr, depth int) (int, bool)
	resolve = func(expr ast.Expr, depth int) (int, bool) {
		switch expr := expr.(type) {
		case *ast.BasicLit:
			number, err := strconv.ParseInt(expr.Value, 0, 64)
			return int(number), err == nil && expr.Kind == token.INT
		case *ast.ParenExpr:
			return resolve(expr.X, depth)
		case *ast.Ident:
			if other, known := exprs[expr.Name]; known && depth < 8 {
				return resolve(other, depth+1)
			}
		}
		return 0, false
	}
	for name, expr := range exprs {
		if number, ok := resolve(expr, 0); ok {
			consts[name] = number
		}
	}
	return consts
}

// coverageCompared is the names that functions compare with the variable
// that holds a call's number. This covers the cases of a switch on it,
// and the other side of an equality with it.
func coverageCompared(files []*ast.File, variable string, wanted func(function string) bool) []string {
	var names []string
	isVariable := func(expr ast.Expr) bool {
		ident, isIdent := expr.(*ast.Ident)
		return isIdent && ident.Name == variable
	}
	add := func(expr ast.Expr) {
		if ident, isIdent := expr.(*ast.Ident); isIdent {
			names = append(names, ident.Name)
		}
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			function, isFunc := decl.(*ast.FuncDecl)
			if !isFunc || function.Body == nil || !wanted(function.Name.Name) {
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.SwitchStmt:
					if node.Tag == nil || !isVariable(node.Tag) {
						break
					}
					for _, clause := range node.Body.List {
						for _, expr := range clause.(*ast.CaseClause).List {
							add(expr)
						}
					}
				case *ast.BinaryExpr:
					if node.Op != token.EQL {
						break
					}
					if isVariable(node.X) {
						add(node.Y)
					}
					if isVariable(node.Y) {
						add(node.X)
					}
				}
				return true
			})
		}
	}
	return names
}

// TestEveryLinuxCallIsServedOrListed holds the list of the calls a macOS
// host answers ENOSYS to equal to the code. Consider a call of the Linux
// arm64 table. That call is served when the darwin dispatch. The assembly
// in front of it, or a trap of package syscall has a case for its number.
// Every other call is in the list. A new number in the table, or a case
// that goes away, fails here until somebody decides which of those it is.
func TestEveryLinuxCallIsServedOrListed(t *testing.T) {
	tableFile, err := parser.ParseFile(token.NewFileSet(), filepath.Join(coverageSyscallDir, coverageTable), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	table := map[string]int{}
	for name, number := range coverageConsts([]*ast.File{tableFile}) {
		if text, isCall := strings.CutPrefix(name, "SYS_"); isCall {
			table[strings.ToLower(text)] = number
		}
	}
	if len(table) < 200 {
		t.Fatalf("%s names %d calls, which is not the Linux table", coverageTable, len(table))
	}

	served := map[int]bool{}
	serve := func(where string, consts map[string]int, names []string) {
		found := 0
		for _, name := range names {
			if number, known := consts[name]; known {
				served[number] = true
				found++
			}
		}
		if found == 0 {
			t.Fatalf("%s has no case this test can read, so the test reads it wrong", where)
		}
	}

	dispatch := coverageFiles(t, ".")
	serve("the darwin dispatch", coverageConsts(dispatch), coverageCompared(dispatch, "num", func(function string) bool {
		return function == "syscall6SlowDarwin" || function == "darwinXsysCall" || function == "darwinEmulatedCall"
	}))

	assembly, err := os.ReadFile("asm_cosmo_arm64.s")
	if err != nil {
		t.Fatal(err)
	}
	defined := map[string]int{}
	for _, match := range regexp.MustCompile(`(?m)^#define\s+(SYS_\w+)\s+(\d+)`).FindAllSubmatch(assembly, -1) {
		number, _ := strconv.Atoi(string(match[2]))
		defined[string(match[1])] = number
	}
	var compared []string
	for _, match := range regexp.MustCompile(`CMPW\s+\$(SYS_\w+),`).FindAllSubmatch(assembly, -1) {
		compared = append(compared, string(match[1]))
	}
	serve("the assembly", defined, compared)

	traps := coverageFiles(t, coverageSyscallDir)
	trapConsts := coverageConsts(append(traps, tableFile))
	serve("the traps of package syscall", trapConsts, coverageCompared(traps, "trap", func(function string) bool {
		return strings.HasSuffix(function, "Trap") || function == "darwinLinuxStatfs"
	}))

	text, err := os.ReadFile(coverageList)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, line := range strings.Split(string(text), "\n") {
		if name := strings.TrimSpace(line); name != "" && !strings.HasPrefix(name, "#") {
			listed[name] = true
		}
	}

	var problems []string
	for name, number := range table {
		switch {
		case served[number] && listed[name]:
			problems = append(problems, name+" is served, and "+coverageList+" still lists it")
		case !served[number] && !listed[name]:
			problems = append(problems, name+" has no case on a macOS host, and "+coverageList+" does not list it")
		}
	}
	for name := range listed {
		if _, known := table[name]; !known {
			problems = append(problems, name+" is in "+coverageList+", and the Linux table has no such call")
		}
	}
	slices.Sort(problems)
	for _, problem := range problems {
		t.Error(problem)
	}
}
