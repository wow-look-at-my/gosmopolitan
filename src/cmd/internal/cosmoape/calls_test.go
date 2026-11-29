// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package cosmoape

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestDarwinUnansweredIsTheList holds the table equal to the list the
// runtime's own test holds equal to the dispatch. A call that gets a case
// leaves both in one change.
func TestDarwinUnansweredIsTheList(t *testing.T) {
	src := filepath.Join("..", "..", "..")
	list, err := os.ReadFile(filepath.Join(src, "internal", "runtime", "syscall", "cosmo", "testdata", "darwin-unanswered.txt"))
	if err != nil {
		t.Fatal(err)
	}
	table, err := os.ReadFile(filepath.Join(src, "syscall", "zsysnum_cosmo_arm64.go"))
	if err != nil {
		t.Fatal(err)
	}
	numbers := map[string]int64{}
	for _, match := range regexp.MustCompile(`(?m)^\s+SYS_(\w+)\s+=\s+(\d+)`).FindAllSubmatch(table, -1) {
		number, _ := strconv.ParseInt(string(match[2]), 10, 64)
		numbers[strings.ToLower(string(match[1]))] = number
	}

	want := map[int64]string{}
	for _, line := range strings.Split(string(list), "\n") {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		number, known := numbers[name]
		if !known {
			t.Fatalf("the list names %s, and the Linux table has no such call", name)
		}
		want[number] = name
	}
	if len(want) == 0 {
		t.Fatal("the list names no call, so the test reads it wrong")
	}

	var problems []string
	for number, name := range want {
		if got := DarwinUnanswered[number]; got != name {
			problems = append(problems, "the list has "+name+" as call "+strconv.FormatInt(number, 10)+", and the table has "+strconv.Quote(got))
		}
	}
	for number, name := range DarwinUnanswered {
		if want[number] == "" {
			problems = append(problems, "the table has "+name+" as call "+strconv.FormatInt(number, 10)+", and the list does not name it")
		}
	}
	slices.Sort(problems)
	for _, problem := range problems {
		t.Error(problem)
	}
}
