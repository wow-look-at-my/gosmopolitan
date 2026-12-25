// Copyright 2015 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func cmdtest() {
	gogcflags = os.Getenv("GO_GCFLAGS")
	setNoOpt()

	var t tester

	t.asmflags = os.Getenv("GO_TEST_ASMFLAGS")

	// There is no -rebuild or -no-rebuild. Both existed to drive a
	// `go install -a` of the whole toolchain, and -a is gone: a build ID
	// already rebuilds whatever changed, so forcing the rest is pure cost.
	flag.BoolVar(&t.listMode, "list", false, "list available tests")
	flag.BoolVar(&t.keepGoing, "k", false, "keep going even when error occurred")
	flag.BoolVar(&t.race, "race", false, "run in race builder mode (different set of tests)")
	flag.BoolVar(&t.compileOnly, "compile-only", false, "compile tests, but don't run them")
	flag.StringVar(&t.banner, "banner", "##### ", "banner prefix; blank means no section banners")
	flag.StringVar(&t.runRxStr, "run", "",
		"run only those tests matching the regular expression; empty means to run all. "+
			"Special exception: if the string begins with '!', the match is inverted.")
	flag.BoolVar(&t.msan, "msan", false, "run in memory sanitizer builder mode")
	flag.BoolVar(&t.asan, "asan", false, "run in address sanitizer builder mode")
	flag.BoolVar(&t.json, "json", false, "report test results in JSON")
	flag.StringVar(&t.shardStr, "shard", "",
		"run part K of N, written K/N. Part 0 is the package tests; the other parts divide the rest. "+
			"With -list, list only that part.")

	xflagparse(-1) // any number of args

	testEnv(goroot)
	t.run()
}

// testEnv sets the environment that every test of the suite runs in. The
// caller picks GOOS and GOARCH: the go command that starts dist always
// reports one, so dist cannot tell a default from a choice.
func testEnv(root string) {
	// An empty GOPATH of its own keeps the suite off the user's packages.
	// Every test shares its module cache, so a module downloads once per run.
	gopath := pathf("%s/pkg/gopath", root)
	xmkdirall(gopath)
	os.Setenv("GOPATH", gopath)

	// cmd/go runs a cross-GOOS test binary through go_<GOOS>_<GOARCH>_exec,
	// which misc/cosmo holds for the cosmo port.
	os.Setenv("PATH", fmt.Sprintf("%s%c%s", pathf("%s/misc/cosmo", root), os.PathListSeparator, os.Getenv("PATH")))

	setTestLimits()
}

// tester executes cmdtest.
type tester struct {
	race        bool
	msan        bool
	asan        bool
	listMode    bool
	failed      bool
	keepGoing   bool
	compileOnly bool // just try to compile all tests, but no need to run
	cgoEnabled  bool
	asmflags    string
	json        bool
	runRxStr    string
	runRx       *regexp.Regexp
	runRxWant   bool     // want runRx to match (true) or not match (false)
	runNames    []string // tests to run, exclusive with runRx; empty means all
	banner      string   // prefix, or "" for none
	lastHeading string   // last dir heading printed

	tests        []distTest // use addTest to extend
	testNames    map[string]bool
	timeoutScale int // a non-negative integer factor to scale test timeout by; defaults to 1

	// short runs every test binary's short paths: -short goes on every go
	// test command line, and -test.short on every shared test binary it
	// starts. $GO_TEST_SHORT sets it.
	short bool

	// timings collects every test's duration, which names the slow test
	// inside a slow package. progress writes that while the run continues.
	timings  testTimings
	progress *testProgress

	worklist []*work

	// started holds the works of each early dist test, which run from the
	// start of the run and join the worklist at the test's own turn.
	started map[string]*earlyTest

	shardStr string          // the -shard flag, K/N
	shardSet map[string]bool // the tests in part K; nil means every test

	// oneBinaries holds the binary that every package's tests compile into,
	// for the target and for the host, once one is written. sharedPkgs holds
	// the packages of the shared tests that start each.
	oneBinaries [2]oneBinary
	sharedPkgs  [2][]string
}

// work tracks command execution for a test.
type work struct {
	dt      *distTest     // unique test name, etc.
	cmd     *exec.Cmd     // must write stdout/stderr to out
	began   time.Time     // when cmd started
	elapsed time.Duration // what cmd cost, build of its test binary included
	flush   func()        // if non-nil, called after cmd.Run
	start   chan bool     // a true means to start, a false means to skip
	out     bytes.Buffer  // combined stdout/stderr from cmd
	err     error         // work result
	end     chan struct{} // a value means cmd ended (or was skipped)
	ended   chan struct{} // closed when cmd ends (or is skipped), for the works that wait on it

	// after is the work whose command must end before this one starts. Their
	// builds are the same, and the cache hands this one what that one built.
	after *work

	// first starts this work ahead of the rest of its worklist. Its deadline
	// bounds a run that takes most of it, and beside the compiles that fill the
	// machine later in the list, the run gets too little of the CPU to finish.
	first bool

	// early is set when the command started ahead of the run's loop. Such a
	// work holds no slot, and runPending waits for its ended.
	early bool

	yield bool // see goTest.yield
}

// runCmd runs cmd, at a lower priority than dist's own when yield is set.
func runCmd(cmd *exec.Cmd, yield bool) error {
	if !yield {
		return cmd.Run()
	}
	if err := startYielding(cmd); err != nil {
		return err
	}
	return cmd.Wait()
}

// earlyTest is what an early dist test queued when the run started it.
type earlyTest struct {
	works []*work
	err   error
}

// execute runs w's command and records what it cost.
func (w *work) execute(t *tester) {
	timelog("start", w.dt.name)
	w.began = time.Now()
	w.err = runCmd(w.cmd, w.yield)
	w.elapsed = time.Since(w.began)
	if w.flush != nil {
		w.flush()
	}
	if w.err != nil && isUnsupportedVMASize(w) {
		timelog("skip", w.dt.name)
		w.out.Reset()
		w.printSkip(t, "skipped due to unsupported VMA")
		w.err = nil
	}
}

// startEarly starts the command of each early dist test. A long run that
// uses one CPU then overlaps the package tests in front of it, rather than
// running at the end of the suite beside little else.
func (t *tester) startEarly() {
	var names []string
	var marks []int
	for idx := range t.tests {
		dt := &t.tests[idx]
		if !dt.early || !t.shouldRunTest(dt.name) {
			continue
		}
		marks = append(marks, len(t.worklist))
		names = append(names, dt.name)
		err := dt.fn(dt)
		if t.started == nil {
			t.started = map[string]*earlyTest{}
		}
		t.started[dt.name] = &earlyTest{err: err}
	}
	// Every early test queues before any starts, so a test that waits on
	// another one finds its work.
	marks = append(marks, len(t.worklist))
	queued := t.worklist[marks[0]:]
	for idx, name := range names {
		t.started[name].works = slices.Clone(t.worklist[marks[idx]:marks[idx+1]])
	}
	t.worklist = slices.Clip(t.worklist[:marks[0]])
	for _, w := range queued {
		w.early = true
		w.ended = make(chan struct{})
		go func(w *work) {
			if w.after != nil {
				<-w.after.ended
			}
			w.execute(t)
			timelog("end", w.dt.name)
			close(w.ended)
		}(w)
	}
}

// printSkip prints a skip message for all of work.
func (w *work) printSkip(t *tester, msg string) {
	if t.json {
		synthesizeSkipEvent(json.NewEncoder(&w.out), w.dt.name, msg)
		return
	}
	fmt.Fprintln(&w.out, msg)
}

// A distTest is a test run by dist test.
// Each test has a unique name and belongs to a group (heading)
type distTest struct {
	name    string // unique test name; may be filtered with -run flag
	heading string // group section; this header is printed before the test is run.
	fn      func(*distTest) error
	early   bool // fn runs when the run starts (see tester.startEarly)
}

func (t *tester) run() {
	timelog("start", "dist test")

	os.Setenv("PATH", fmt.Sprintf("%s%c%s", gorootBin, os.PathListSeparator, os.Getenv("PATH")))
	t.routeCacheNotices()

	cmd := exec.Command(gorootBinGo, "env", "CGO_ENABLED")
	cmd.Stderr = new(bytes.Buffer)
	slurp, err := cmd.Output()
	if err != nil {
		fatalf("Error running %s: %v\n%s", cmd, err, cmd.Stderr)
	}
	parts := strings.Split(string(slurp), "\n")
	if nlines := len(parts) - 1; nlines < 1 {
		fatalf("Error running %s: output contains <1 lines\n%s", cmd, cmd.Stderr)
	}
	t.cgoEnabled, _ = strconv.ParseBool(parts[0])

	if flag.NArg() > 0 && t.runRxStr != "" {
		fatalf("the -run regular expression flag is mutually exclusive with test name arguments")
	}

	t.runNames = flag.Args()

	shardIdx, shardCount := -1, 0
	if t.shardStr != "" {
		if len(t.runNames) > 0 {
			fatalf("the -shard flag divides the whole suite and is mutually exclusive with test name arguments")
		}
		shardIdx, shardCount = parseShard(t.shardStr)
	}

	// Set GOTRACEBACK to system if the user didn't set a level explicitly.
	// Since we're running tests for Go, we want as much detail as possible
	// if something goes wrong.
	//
	// Set it before running any commands just in case something goes wrong.
	if ok := isEnvSet("GOTRACEBACK"); !ok {
		if err := os.Setenv("GOTRACEBACK", "system"); err != nil {
			if t.keepGoing {
				log.Printf("Failed to set GOTRACEBACK: %v", err)
			} else {
				fatalf("Failed to set GOTRACEBACK: %v", err)
			}
		}
	}

	if !t.listMode {
		if builder := os.Getenv("GO_BUILDER_NAME"); builder == "" {
			// Ensure that installed commands are up to date, so that tests that
			// run commands end up testing what's actually on disk.
			// If everything is up-to-date, this is a no-op.
			// We first build the toolchain twice to allow it to converge,
			// as when we first bootstrap.
			// See cmdbootstrap for a description of the overall process.
			//
			// On the builders, we skip this step: we assume that 'dist test' is
			// already using the result of a clean build, and because of test sharding
			// and virtualization we usually start with a clean GOCACHE, so we would
			// end up rebuilding large parts of the standard library that aren't
			// otherwise relevant to the actual set of packages under test.
			goInstall(toolenv(), gorootBinGo, toolchain...)
			goInstall(toolenv(), gorootBinGo, toolchain...)
			goInstall(toolenv(), gorootBinGo, toolsToInstall...)
			linkTools()
		}
	}

	t.timeoutScale = 1
	if s := os.Getenv("GO_TEST_TIMEOUT_SCALE"); s != "" {
		t.timeoutScale, err = strconv.Atoi(s)
		if err != nil {
			fatalf("failed to parse $GO_TEST_TIMEOUT_SCALE = %q as integer: %v", s, err)
		}
	}

	// $GO_TEST_SHORT runs every test binary's short paths, as `go test
	// -short` does. A runner has neither the time, the network nor the second
	// host a package's long paths ask for, so the suite the runners run is
	// the short one, and every command line says so instead of leaving
	// testing.Short() to answer for it.
	t.short = isEnvSet("GO_TEST_SHORT")

	if t.runRxStr != "" {
		if t.runRxStr[0] == '!' {
			t.runRxWant = false
			t.runRxStr = t.runRxStr[1:]
		} else {
			t.runRxWant = true
		}
		t.runRx = regexp.MustCompile(t.runRxStr)
	}

	t.registerTests()
	if shardCount > 0 {
		t.shardSet = t.shardTests(shardIdx, shardCount)
	}
	if t.listMode {
		for _, tt := range t.tests {
			if t.shardSet == nil || t.shardSet[tt.name] {
				fmt.Println(tt.name)
			}
		}
		return
	}

	for _, name := range t.runNames {
		if !t.testNames[name] {
			fatalf("unknown test %q", name)
		}
	}

	// On a few builders, make GOROOT unwritable to catch tests writing to it.
	if strings.HasPrefix(os.Getenv("GO_BUILDER_NAME"), "linux-") {
		if os.Getuid() == 0 {
			// Don't bother making GOROOT unwritable:
			// we're running as root, so permissions would have no effect.
		} else {
			xatexit(t.makeGOROOTUnwritable())
		}
	}

	if !t.json {
		if err := t.maybeLogMetadata(); err != nil {
			t.failed = true
			if t.keepGoing {
				log.Printf("Failed logging metadata: %v", err)
			} else {
				fatalf("Failed logging metadata: %v", err)
			}
		}
	}

	var anyIncluded, someExcluded bool
	selected := 0
	for _, dt := range t.tests {
		if t.shouldRunTest(dt.name) {
			selected++
		}
	}
	if !t.json {
		// A reader watching the run wants to know how far it has come and
		// which test is spending the time.
		t.progress = newTestProgress(os.Stdout, &t.timings, selected)
		t.progress.start()
	}

	t.startEarly()
	for _, dt := range t.tests {
		if !t.shouldRunTest(dt.name) {
			someExcluded = true
			continue
		}
		anyIncluded = true
		dt := dt // dt used in background after this iteration
		queued := len(t.worklist)
		var err error
		if early, ok := t.started[dt.name]; ok {
			t.worklist = append(t.worklist, early.works...)
			err = early.err
		} else {
			err = dt.fn(&dt)
		}
		if len(t.worklist) == queued {
			// The test ran here and is finished. A queued one counts when its command ends.
			t.markTestDone(dt.name)
		}
		if err != nil {
			t.runPending(&dt) // in case that hasn't been done yet
			t.failed = true
			if t.keepGoing {
				log.Printf("Failed: %v", err)
			} else {
				fatalf("Failed: %v", err)
			}
		}
	}
	t.runPending(nil)
	timelog("end", "dist test")

	if t.progress != nil {
		t.progress.finish()
	}

	if !t.json {
		t.timings.report(os.Stdout, 25)
		if len(t.runNames) == 0 {
			var tags []string
			if t.race {
				tags = []string{"-tags=race"}
			}
			cov, err := measureCoverage(gorootBinGo, tags)
			if err != nil {
				t.failed = true
				log.Printf("Failed measuring test coverage: %v", err)
			} else {
				fmt.Printf("\n%s", cov.format())
			}
		}
		if t.failed {
			fmt.Println("\nFAILED")
		} else if !anyIncluded {
			fmt.Println()
			errprintf("go tool dist: warning: %q matched no tests; use the -list flag to list available tests\n", t.runRxStr)
			fmt.Println("NO TESTS TO RUN")
		} else if someExcluded {
			fmt.Println("\nALL TESTS PASSED (some were excluded)")
		} else {
			fmt.Println("\nALL TESTS PASSED")
		}
	}
	if t.failed {
		xexit(1)
	}
}

// routeCacheNotices points every go command of the run at one file for the
// shared build cache's notices (cmd/go reads GOCACHELOG). A test compares the
// stderr of the go command it runs, so a cache outage on that stream is a
// test failure. This process relays the file to its own stderr as the
// notices arrive, and drains it once more at exit.
func (t *tester) routeCacheNotices() {
	if os.Getenv("GOCACHELOG") != "" {
		return // an outer build owns the file
	}
	f, err := os.CreateTemp("", "gocachelog-*.txt")
	if err != nil {
		fatalf("cannot create the cache notice file: %v", err)
	}
	os.Setenv("GOCACHELOG", f.Name())
	var mu sync.Mutex
	relay := func() {
		mu.Lock()
		defer mu.Unlock()
		// f's offset is where the last relay stopped; the writers append.
		data, err := io.ReadAll(f)
		if err != nil {
			errprintf("cannot read the cache notice file %s: %v\n", f.Name(), err)
			return
		}
		if len(data) > 0 {
			os.Stderr.Write(data)
		}
	}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
				relay()
			}
		}
	}()
	xatexit(func() {
		close(stop)
		relay()
		f.Close()
		os.Remove(f.Name())
	})
}

// parseShard reads a -shard value, K/N, into its part and its part count.
func parseShard(spec string) (idx, count int) {
	before, after, found := strings.Cut(spec, "/")
	idx, idxErr := strconv.Atoi(before)
	count, countErr := strconv.Atoi(after)
	if !found || idxErr != nil || countErr != nil || count < 1 || idx < 0 || idx >= count {
		fatalf("invalid -shard %q: want K/N with 0 <= K < N", spec)
	}
	return idx, count
}

// shardTests divides the registered tests into count parts and returns the
// names in part idx. The package tests all go to part 0: they run as one go
// test invocation, which builds their shared test binaries once, so splitting
// them would build those binaries again in every part. Each other test goes
// to parts 1 through count-1 in turn, in registration order. Every test lands
// in exactly one part, so the parts together are the whole suite, whatever
// gets registered.
func (t *tester) shardTests(idx, count int) map[string]bool {
	set := make(map[string]bool)
	rest := 0
	for _, each := range t.tests {
		part := 0
		if count > 1 && each.heading != stdTestHeading && each.heading != raceBenchHeading {
			part = 1 + rest%(count-1)
			rest++
		}
		if part == idx {
			set[each.name] = true
		}
	}
	return set
}

func (t *tester) shouldRunTest(name string) bool {
	if t.shardSet != nil && !t.shardSet[name] {
		return false
	}
	if t.runRx != nil {
		return t.runRx.MatchString(name) == t.runRxWant
	}
	if len(t.runNames) == 0 {
		return true
	}
	return slices.Contains(t.runNames, name)
}

func (t *tester) maybeLogMetadata() error {
	if t.compileOnly {
		// We need to run a subprocess to log metadata. Don't do that
		// on compile-only runs.
		return nil
	}
	t.out("Test execution environment.")
	// Helper binary to print system metadata (CPU model, etc). This is a
	// separate binary from dist so it need not build with the bootstrap
	// toolchain.
	//
	// TODO(prattmic): If we split dist bootstrap and dist test then this
	// could be simplified to directly use internal/sysinfo here.
	cmd := t.dirCmd(filepath.Join(goroot, "src/cmd/internal/metadata"), gorootBinGo, []string{"run", "main.go"})
	// This helper reports THIS machine, so build it for this machine. The default
	// target is cosmo, and a mac cannot exec an APE: the loader reads a shell
	// header that execve does not.
	cmd.Env = append(os.Environ(), "GOOS="+gohostos, "GOARCH="+gohostarch)
	return cmd.Run()
}

// testName returns the dist test name for a given package and variant.
func testName(pkg, variant string) string {
	name := pkg
	if variant != "" {
		name += ":" + variant
	}
	return name
}

// goTest represents all options to a "go test" command. The final command will
// combine configuration from goTest and tester flags.
type goTest struct {
	timeout  time.Duration // If non-zero, override timeout
	tags     []string      // Build tags
	race     bool          // Force -race
	bench    bool          // Run benchmarks (briefly), not tests.
	runTests string        // Regexp of tests to run
	cpu      string        // If non-empty, -cpu flag
	skip     string        // If non-empty, -skip flag

	gcflags   string // If non-empty, build with -gcflags=all=X
	ldflags   string // If non-empty, build with -ldflags=X
	buildmode string // If non-empty, -buildmode flag
	pgo       string // If non-empty, -pgo flag

	env []string // Environment variables to add, as KEY=VAL. KEY= unsets a variable

	runOnHost bool // When cross-compiling, run this test on the host instead of guest

	// variant, if non-empty, is a name used to distinguish different
	// configurations of the same test package(s). If set and omitVariant is false,
	// the Package field in test2json output is rewritten to pkg:variant.
	variant string
	// omitVariant indicates that variant is used solely for the dist test name and
	// that the set of test names run by each variant (including empty) of a package
	// is non-overlapping.
	//
	// TODO(mknyszek): Consider removing omitVariant as it is no longer set to true
	// by any test. It's too valuable to have timing information in ResultDB that
	// corresponds directly with dist names for tests.
	omitVariant bool

	// We have both pkg and pkgs as a convenience. Both may be set, in which
	// case they will be combined. At least one must be set.
	pkgs []string // Multiple packages to test
	pkg  string   // A single package to test

	testFlags []string // Additional flags accepted by this test

	vet string // The -vet list for go test; empty keeps go test's default

	// keep, if non-empty, is where go test writes the one binary its
	// packages' tests share (-keepbinary).
	keep string

	// actionGraph, if non-empty, is where go test writes its action graph
	// with timings (-debug-actiongraph). reportSlowActions reads it.
	actionGraph string

	// shared says this test differs from the package's run only in the
	// flags its binary starts with. It starts the binary every package's
	// tests compile into, with those flags, and builds nothing of its own.
	shared bool

	// after names the dist test that builds what this one builds. This one
	// starts once that one's command ends, so the cache answers its build and
	// every test result whose inputs match. Started together, both compile it.
	after string

	// first starts this test ahead of the rest of its worklist (see work.first).
	first bool

	// early starts this test when the run starts (see tester.startEarly).
	early bool

	// yield runs this test at a lower priority than dist's. A test that fills
	// the machine yields, so an early test that runs on one CPU keeps it and
	// ends inside its deadline.
	yield bool

	// alone starts this test once every test queued before it has ended. Its
	// command fills the machine, so a test beside it gets too little of the
	// CPU to finish inside its deadline.
	alone bool
}

// upstreamTestVet is the analyzer list upstream's go test runs, which is this
// fork's default list without testglobals (cmd/go/internal/test defaultVetFlags).
const upstreamTestVet = "atomic,bools,buildtag,directive,errorsas,ifaceassert,nilfunc,printf,slog,stdversion,stringintconv,tests"

// compileOnly reports whether this test is only for compiling,
// indicated by runTests being set to '^$' and bench being false.
func (opts *goTest) compileOnly() bool {
	return opts.runTests == "^$" && !opts.bench
}

// bgCommand returns a go test Cmd and a post-Run flush function. The result
// will write its output to stdout and stderr. If stdout==stderr, bgCommand
// ensures Writes are serialized. The caller should call flush() after Cmd exits.
func (opts *goTest) bgCommand(t *tester, stdout, stderr io.Writer) (cmd *exec.Cmd, flush func()) {
	if opts.shared {
		cmd = opts.sharedCommand(t)
	} else {
		build, run, pkgs, testFlags, setupCmd := opts.buildArgs(t)

		// Combine the flags.
		args := append([]string{"test"}, build...)
		if t.compileOnly || opts.compileOnly() {
			args = append(args, "-c", "-o", os.DevNull)
		} else {
			args = append(args, run...)
		}
		args = append(args, pkgs...)
		if !t.compileOnly && !opts.compileOnly() {
			args = append(args, testFlags...)
		}

		cmd = exec.Command(gorootBinGo, args...)
		setupCmd(cmd)
	}
	if t.json && opts.variant != "" && !opts.omitVariant {
		// Rewrite Package in the JSON output to be pkg:variant. When omitVariant
		// is true, pkg.TestName is already unambiguous, so we don't need to
		// rewrite the Package field.
		//
		// We only want to process JSON on the child's stdout. Ideally if
		// stdout==stderr, we would also use the same testJSONFilter for
		// cmd.Stdout and cmd.Stderr in order to keep the underlying
		// interleaving of writes, but then it would see even partial writes
		// interleaved, which would corrupt the JSON. So, we only process
		// cmd.Stdout. This has another consequence though: if stdout==stderr,
		// we have to serialize Writes in case the Writer is not concurrent
		// safe. If we were just passing stdout/stderr through to exec, it would
		// do this for us, but since we're wrapping stdout, we have to do it
		// ourselves.
		if stdout == stderr {
			stdout = &lockedWriter{w: stdout}
			stderr = stdout
		}
		f := &testJSONFilter{w: stdout, variant: opts.variant}
		cmd.Stdout = f
		flush = f.Flush
	} else if t.json {
		cmd.Stdout = stdout
		flush = func() {}
	} else {
		// The command reports events. A reader wants the failures and the
		// durations out of them, not a line for every subtest.
		cmd.Stdout, cmd.Stderr, flush = t.reportTo(stdout, stderr)
		return cmd, flush
	}
	cmd.Stderr = stderr

	return cmd, flush
}

// reportTo answers the writers of a command whose stdout carries test events,
// and the flush to call once it exits. The report and stderr can share one
// writer.
func (t *tester) reportTo(stdout, stderr io.Writer) (out, errOut io.Writer, flush func()) {
	if stdout == stderr {
		// Not the bare buffer: its ReadFrom on stderr cuts off what the report writes.
		stdout = &lockedWriter{w: stdout}
		stderr = stdout
	}
	rep := newTestReport(stdout, &t.timings, t.markPkgDone)
	return rep, stderr, rep.Flush
}

// run runs a go test and returns an error if it does not succeed.
func (opts *goTest) run(t *tester) error {
	_, err := opts.runState(t)
	return err
}

// runState is run, and also answers what the command cost the machine.
func (opts *goTest) runState(t *tester) (*os.ProcessState, error) {
	cmd, flush := opts.bgCommand(t, os.Stdout, os.Stderr)
	err := runCmd(cmd, opts.yield)
	flush()
	return cmd.ProcessState, err
}

// oneBinary is a test binary that the tests of several packages compile
// into, and the packages it holds.
type oneBinary struct {
	file string
	has  map[string]bool
}

// oneBinaryTest is the go test that builds the one binary of pkgs for target.
// The run of every package and each shared test start what it builds, so they
// agree on everything that shapes the binary.
func oneBinaryTest(pkgs []string, target string) *goTest {
	// A binary holds one PGO profile: cmd/compile's default.pgo would give
	// its tests a binary of their own. The profile changes how fast code
	// runs, not what it does, and the compiler the tests run is built by
	// make.bash.
	test := &goTest{
		gcflags: gogcflags,
		pgo:     "off",
		pkgs:    pkgs,
	}
	if target == "windows" {
		// Holding every package's tests puts a cgo package in here, so the
		// link goes through gcc, and gcc names libwinpthread-1.dll. That DLL
		// sits in mingw's own directory, which only PATH reaches. The suite
		// starts this binary again under PATH set to a dot, to nothing, and
		// under a bare environment, and NT answers STATUS_DLL_NOT_FOUND each
		// time. A static mingw runtime leaves kernel32 and the CRT API sets,
		// which the loader finds without PATH.
		test.ldflags = "-extldflags=-static"
	}
	return test
}

// recordOneBinary notes that file holds the tests of pkgs, once go test has
// written it.
func (t *tester) recordOneBinary(host bool, file string, pkgs []string) {
	if _, err := os.Stat(file); err != nil {
		return
	}
	has := make(map[string]bool, len(pkgs))
	for _, pkg := range pkgs {
		has[pkg] = true
	}
	t.oneBinaries[hostIndex(host)] = oneBinary{file: file, has: has}
}

func hostIndex(host bool) int {
	if host {
		return 1
	}
	return 0
}

// sharedBinary answers the one binary holding the tests of opts's package,
// and whether it holds any other package's. The run of every package writes
// one. A test run without that, or of a package it does not hold, builds one
// here for every shared test's package, once.
func (t *tester) sharedBinary(opts *goTest, host bool) (file string, several bool) {
	one := t.oneBinaries[hostIndex(host)]
	if !one.has[opts.pkg] {
		pkgs := t.sharedPkgs[hostIndex(host)]
		name := "shared.test"
		if host {
			name = "shared-host.test"
		}
		file = filepath.Join(workdir, name)
		target := goos
		if host {
			target = gohostos
		}
		build := oneBinaryTest(pkgs, target)
		build.keep = file
		build.runTests = "^$"
		build.runOnHost = opts.runOnHost
		// The one binary is the largest compile the suite does, and it runs no
		// test, so nothing else in the output accounts for what it cost.
		started := time.Now()
		err := build.run(t)
		if !t.json {
			reportStep("build", name, time.Since(started))
		}
		if err != nil {
			errprintf("building the test binary of %s: %v\n", strings.Join(pkgs, " "), err)
		}
		t.recordOneBinary(host, file, pkgs)
		one = t.oneBinaries[hostIndex(host)]
		if !one.has[opts.pkg] {
			return file, len(pkgs) > 1
		}
	}
	return one.file, len(one.has) > 1
}

// sharedCommand starts the binary every package's tests compile into, for
// this test's package and with this test's flags, the way go test would
// start it.
func (opts *goTest) sharedCommand(t *tester) *exec.Cmd {
	host := opts.runOnHost && (goarch != gohostarch || goos != gohostos)
	binary, several := t.sharedBinary(opts, host)

	var args []string
	if several {
		args = append(args, "-test.unit="+opts.pkg)
	}
	timeout := opts.timeout
	if timeout == 0 {
		timeout = 10 * time.Minute // Default value of go test -timeout flag.
	}
	args = append(args, "-test.paniconexit0", "-test.timeout="+(timeout*time.Duration(t.timeoutScale)).String())
	// A shared binary is started the way go test would start it, so a short
	// run has to hand it -test.short itself.
	if t.short {
		args = append(args, "-test.short")
	}
	// A per-test duration exists only in verbose output, and test2json is the
	// form both readers of this stream take.
	args = append(args, "-test.v=test2json")
	if opts.runTests != "" {
		args = append(args, "-test.run="+opts.runTests)
	}
	if opts.cpu != "" {
		args = append(args, "-test.cpu="+opts.cpu)
	}
	if opts.skip != "" {
		args = append(args, "-test.skip="+opts.skip)
	}
	args = append(args, opts.testFlags...)
	if host {
		// -target is a special flag understood by tests that can run on the host
		args = append(args, "-target="+goos+"/"+goarch)
	}

	argv := append([]string{binary}, args...)
	if !host && (goos != gohostos || goarch != gohostarch) {
		// go test starts a binary for another port through the exec
		// wrapper on PATH, and so does this.
		if wrapper, err := exec.LookPath(fmt.Sprintf("go_%s_%s_exec", goos, goarch)); err == nil {
			argv = append([]string{wrapper}, argv...)
		}
	}
	argv = append([]string{gorootBinGo, "tool", "test2json", "-t", "-p", opts.pkg}, argv...)

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = os.Environ()
	setDir(cmd, filepath.Join(goroot, "src", opts.pkg))
	for _, kv := range opts.env {
		if idx := strings.Index(kv, "="); idx < 0 {
			unsetEnv(cmd, kv[:len(kv)-1])
		} else {
			setEnv(cmd, kv[:idx], kv[idx+1:])
		}
	}
	if host {
		setEnv(cmd, "GOARCH", gohostarch)
		setEnv(cmd, "GOOS", gohostos)
	}
	return cmd
}

// summarize writes the line go test ends a package's run with, for a test that
// started its binary itself.
func (opts *goTest) summarize(t *tester, out io.Writer, cmd *exec.Cmd, elapsed time.Duration) {
	if t.json {
		return // test2json reports the run's end
	}
	result := "ok  "
	if cmd.ProcessState == nil || !cmd.ProcessState.Success() {
		result = "FAIL"
	}
	fmt.Fprintf(out, "%s\t%s\t%.3fs\n", result, opts.pkg, elapsed.Seconds())
}

// buildArgs is in internal helper for goTest that constructs the elements of
// the "go test" command line. build is the flags for building the test. run is
// the flags for running the test. pkgs is the list of packages to build and
// run. testFlags is the list of flags to pass to the test package.
//
// The caller must call setupCmd on the resulting exec.Cmd to set its directory
// and environment.
func (opts *goTest) buildArgs(t *tester) (build, run, pkgs, testFlags []string, setupCmd func(*exec.Cmd)) {
	// No -count=1 here. Defeating the test cache is only ever needed when the
	// cache is wrong, and a cache that is wrong is the defect to fix. Forcing
	// every run to repeat work hides that defect and pays for it on each run.
	if opts.timeout != 0 {
		d := opts.timeout * time.Duration(t.timeoutScale)
		run = append(run, "-timeout="+d.String())
	} else if t.timeoutScale != 1 {
		const goTestDefaultTimeout = 10 * time.Minute // Default value of go test -timeout flag.
		run = append(run, "-timeout="+(goTestDefaultTimeout*time.Duration(t.timeoutScale)).String())
	}
	// A short run is a flag of go test itself, so it goes with the other run
	// flags and ahead of the packages. A benchmark test measures the same
	// work either way.
	if t.short && !opts.bench {
		run = append(run, "-short")
	}
	var tags []string
	if noOpt {
		tags = append(tags, "noopt")
	}
	tags = append(tags, opts.tags...)
	if len(tags) > 0 {
		build = append(build, "-tags="+strings.Join(tags, ","))
	}
	if t.race || opts.race {
		build = append(build, "-race")
	}
	if t.msan {
		build = append(build, "-msan")
	}
	if t.asan {
		build = append(build, "-asan")
	}
	if opts.bench {
		// Run no tests.
		run = append(run, "-run=^$")
		// Run benchmarks briefly as a smoke test.
		run = append(run, "-bench=.*", "-benchtime=.1s")
	} else if opts.runTests != "" {
		run = append(run, "-run="+opts.runTests)
	}
	if opts.cpu != "" {
		run = append(run, "-cpu="+opts.cpu)
	}
	if opts.skip != "" {
		run = append(run, "-skip="+opts.skip)
	}
	if opts.vet != "" {
		// A build flag, so a compile-only test (go test -c) vets with it too.
		build = append(build, "-vet="+opts.vet)
	}
	// The events carry each test's duration, and a reader of this log needs
	// the failures out of them. testReport writes those and drops the rest.
	run = append(run, "-json")

	if opts.gcflags != "" {
		build = append(build, "-gcflags=all="+opts.gcflags)
	}
	if opts.ldflags != "" {
		build = append(build, "-ldflags="+opts.ldflags)
	}
	if t.asmflags != "" {
		build = append(build, "-asmflags="+t.asmflags)
	}
	if opts.buildmode != "" {
		build = append(build, "-buildmode="+opts.buildmode)
	}
	if opts.pgo != "" {
		build = append(build, "-pgo="+opts.pgo)
	}
	if opts.actionGraph != "" {
		build = append(build, "-debug-actiongraph="+opts.actionGraph)
	}
	if opts.keep != "" {
		build = append(build, "-keepbinary="+opts.keep)
	}

	pkgs = opts.packages()

	runOnHost := opts.runOnHost && (goarch != gohostarch || goos != gohostos)
	needTestFlags := len(opts.testFlags) > 0 || runOnHost
	if needTestFlags {
		testFlags = append([]string{"-args"}, opts.testFlags...)
	}
	if runOnHost {
		// -target is a special flag understood by tests that can run on the host
		testFlags = append(testFlags, "-target="+goos+"/"+goarch)
	}

	setupCmd = func(cmd *exec.Cmd) {
		setDir(cmd, filepath.Join(goroot, "src"))
		if len(opts.env) != 0 {
			for _, kv := range opts.env {
				if i := strings.Index(kv, "="); i < 0 {
					unsetEnv(cmd, kv[:len(kv)-1])
				} else {
					setEnv(cmd, kv[:i], kv[i+1:])
				}
			}
		}
		if runOnHost {
			setEnv(cmd, "GOARCH", gohostarch)
			setEnv(cmd, "GOOS", gohostos)
		}
	}

	return
}

// packages returns the full list of packages to be run by this goTest. This
// will always include at least one package.
func (opts *goTest) packages() []string {
	pkgs := opts.pkgs
	if opts.pkg != "" {
		pkgs = append(pkgs[:len(pkgs):len(pkgs)], opts.pkg)
	}
	if len(pkgs) == 0 {
		panic("no packages")
	}
	return pkgs
}

// printSkip prints a skip message for all of goTest.
func (opts *goTest) printSkip(t *tester, msg string) {
	if t.json {
		enc := json.NewEncoder(os.Stdout)
		for _, pkg := range opts.packages() {
			synthesizeSkipEvent(enc, pkg, msg)
		}
		return
	}
	fmt.Println(msg)
}

// ranGoTest and stdMatches are state closed over by the stdlib
// testing func in registerStdTest below. The tests are run
// sequentially, so there's no need for locks.
//
// ranGoBench and benchMatches are the same, but are only used
// in -race mode.
var (
	ranGoTest  bool
	stdMatches []string

	ranGoBench   bool
	benchMatches []string
)

const (
	stdTestHeading   = "Testing packages."           // known to addTest for a safety check
	raceBenchHeading = "Running benchmarks briefly." // known to addTest for a safety check
)

func (t *tester) registerStdTest(pkg string) {
	name := testName(pkg, "")
	if t.runRx == nil || t.runRx.MatchString(name) == t.runRxWant {
		stdMatches = append(stdMatches, pkg)
	}
	t.addTest(name, stdTestHeading, func(dt *distTest) error {
		if ranGoTest {
			return nil
		}
		t.runPending(dt)
		timelog("start", dt.name)
		defer timelog("end", dt.name)
		ranGoTest = true

		timeoutSec := 180 * time.Second
		for _, pkg := range stdMatches {
			switch pkg {
			case "cmd/go":
				timeoutSec *= 3
			case "cmd/cgo/internal/testshared":
				// This package can take 2-3 minutes to test, so 3 min timeout causes
				// flaky failures, like https://ci.chromium.org/b/8679277370961616529.
				// Use the default timeout for it rather than the custom 3 minute one.
				timeoutSec = 0
			case "internal/godebugs":
				// This package can take 5-6 minutes to test when the asan mode is on.
				// The asan modifier scales the timeout by 2, but even 3*2 minutes is
				// sometimes not enough. See go.dev/issue/78392.
				// Use the default timeout for it rather than the custom 3 minute one.
				timeoutSec = 0
			}
		}
		// cmd/go is a binary of its own, because its scripts each build with -p and fill the machine.
		rest, alone := withoutCmdGo(stdMatches)

		// One binary holds the tests of every package, is kept, and starts again for the tests that differ from a package's run only in flags.
		test := oneBinaryTest(rest, goos)
		test.timeout = timeoutSec
		test.yield = true
		test.keep = filepath.Join(workdir, "std.test")

		// One step builds and runs every package here, so its own line is the only thing that accounts for the compile.
		var err error
		if len(rest) > 0 {
			if !t.json {
				test.actionGraph = filepath.Join(workdir, "std.test.actions.json")
			}
			started := time.Now()
			var state *os.ProcessState
			state, err = test.runState(t)
			if !t.json {
				reportTestStep("std.test", time.Since(started), state)
				reportSlowActions(os.Stdout, "std.test", test.actionGraph)
			}
			t.recordOneBinary(false, test.keep, rest)
		}

		// cmd/go has one binary and one deadline, and its scripts each build
		// with -p and fill the machine. Beside std.test's packages, its
		// compile and vet actions waited a minute at a time for a worker, and
		// the run reached its deadline without ending. So it runs after them,
		// alone, the way its own `alone` flag says a machine-filling test
		// must.
		if alone {
			cmdGo := oneBinaryTest([]string{"cmd/go"}, goos)
			cmdGo.timeout = timeoutSec
			if !t.json {
				cmdGo.actionGraph = filepath.Join(workdir, "cmd-go.test.actions.json")
			}
			started := time.Now()
			var state *os.ProcessState
			state, errCmdGo := cmdGo.runState(t)
			if !t.json {
				reportTestStep("cmd-go.test", time.Since(started), state)
				reportSlowActions(os.Stdout, "cmd-go.test", cmdGo.actionGraph)
			}
			if err == nil {
				err = errCmdGo
			}
		}
		return err
	})
}

// withoutCmdGo answers pkgs without cmd/go, and whether cmd/go was there.
func withoutCmdGo(pkgs []string) (rest []string, alone bool) {
	for _, pkg := range pkgs {
		if pkg == "cmd/go" {
			alone = true
			continue
		}
		rest = append(rest, pkg)
	}
	return rest, alone
}

func (t *tester) registerRaceBenchTest(pkg string) {
	name := testName(pkg, "racebench")
	if t.runRx == nil || t.runRx.MatchString(name) == t.runRxWant {
		benchMatches = append(benchMatches, pkg)
	}
	t.addTest(name, raceBenchHeading, func(dt *distTest) error {
		if ranGoBench {
			return nil
		}
		t.runPending(dt)
		timelog("start", dt.name)
		defer timelog("end", dt.name)
		ranGoBench = true
		started := time.Now()
		defer func() {
			if !t.json {
				reportStep("test", "racebench", time.Since(started))
			}
		}()
		return (&goTest{
			variant: "racebench",
			// Include the variant even though there's no overlap in test names.
			// This makes the test targets distinct, allowing our build system to record
			// elapsed time for each one, which is useful for load-balancing test shards.
			omitVariant: false,
			timeout:     1200 * time.Second, // longer timeout for race with benchmarks
			race:        true,
			bench:       true,
			cpu:         "4",
			pkgs:        benchMatches,
		}).run(t)
	})
}

func (t *tester) registerTests() {
	// registerStdTestSpecially tracks import paths in the standard library
	// whose test registration happens in a special way.
	//
	// These tests *must* be able to run normally as part of "go test std cmd",
	// even if they are also registered separately by dist, because users often
	// run go test directly. Use skips or build tags in preference to expanding
	// this list.
	registerStdTestSpecially := map[string]bool{
		// testdir can run normally as part of "go test std cmd", but because
		// it's a very large test, we register is specially as several shards to
		// enable better load balancing on sharded builders. Ideally the build
		// system would know how to shard any large test package.
		"cmd/internal/testdir": true,
	}

	// Fast path to avoid the ~1 second of `go list std cmd` when
	// the caller lists specific tests to run. (as the continuous
	// build coordinator does).
	if len(t.runNames) > 0 {
		for _, name := range t.runNames {
			if !strings.Contains(name, ":") {
				t.registerStdTest(name)
			} else if strings.HasSuffix(name, ":racebench") {
				t.registerRaceBenchTest(strings.TrimSuffix(name, ":racebench"))
			}
		}
	} else {
		// Use 'go list std cmd' to get a list of all Go packages
		// that running 'go test std cmd' could find problems in.
		// (In race test mode, also set -tags=race.)
		// This includes vendored packages and other
		// packages without tests so that 'dist test' finds if any of
		// them don't build, have a problem reported by high-confidence
		// vet checks that come with 'go test', and anything else it
		// may check in the future. See go.dev/issue/60463.
		// Most packages have tests, so there is not much saved
		// by skipping non-test packages.
		// For the packages without any test files,
		// 'go test' knows not to actually build a test binary,
		// so the only cost is the vet, and we still want to run vet.
		cmd := exec.Command(gorootBinGo, "list")
		if t.race {
			cmd.Args = append(cmd.Args, "-tags=race")
		}
		cmd.Args = append(cmd.Args, "std", "cmd")
		cmd.Stderr = new(bytes.Buffer)
		all, err := cmd.Output()
		if err != nil {
			fatalf("Error running go list std cmd: %v:\n%s", err, cmd.Stderr)
		}
		pkgs := strings.Fields(string(all))
		for _, pkg := range pkgs {
			if registerStdTestSpecially[pkg] {
				continue
			}
			t.registerStdTest(pkg)
		}
		if t.race {
			for _, pkg := range pkgs {
				if t.packageHasBenchmarks(pkg) {
					t.registerRaceBenchTest(pkg)
				}
			}
		}
	}

	if t.race {
		return
	}

	// Test the os/user package in the pure-Go mode too.
	if !t.compileOnly {
		t.registerTest("os/user with tag osusergo",
			&goTest{
				variant: "osusergo",
				timeout: 300 * time.Second,
				tags:    []string{"osusergo"},
				pkg:     "os/user",
			})
	}

	// Tests that the nethttpomithttp2 build tag doesn't rot too much,
	// even if there's not a regular builder on it.
	t.registerTest("net/http with tag nethttpomithttp2", &goTest{
		variant: "nethttpomithttp2",
		tags:    []string{"nethttpomithttp2"},
		pkg:     "net/http",
	})

	// Check that all crypto packages compile with the purego build tag.
	t.registerTest("crypto with tag purego (build and vet only)", &goTest{
		variant:  "purego",
		tags:     []string{"purego"},
		pkg:      "crypto/...",
		runTests: "^$", // only ensure they compile
	})

	// Check that all crypto packages compile (and test correctly, in longmode) with fips.
	if t.fips140Supported() {
		// Test standard crypto packages with fips140=on.
		t.registerTest("GOFIPS140=latest go test crypto/...", &goTest{
			variant: "gofips140",
			env:     []string{"GOFIPS140=latest"},
			pkg:     "crypto/...",
		})

		// Test that earlier FIPS snapshots work.
		fipsDir := filepath.Join(goroot, "lib/fips140")
		for _, version := range fips140Versions() {
			// An alias such as certified builds the very snapshot it names: the
			// same packages, the same binary, the same results. It shares that
			// snapshot's module cache, so a test that reads a file there reads
			// it at the same path, and runs once the snapshot's own run ends.
			//
			// The module cache is also where the crypto tests download their
			// test vectors (cryptotest.FetchModule), and a test result's key
			// names each file the test opened. A result comes from the cache
			// only where that path is the same on every run, which a path
			// under GOROOT is and one under the per-run workdir is not.
			module := fipsModule(fipsDir, version)
			snapshot := &goTest{
				variant: "gofips140-" + version,
				pkg:     "crypto/...",
				env: []string{
					"GOFIPS140=" + version,
					"GOMODCACHE=" + filepath.Join(goroot, "pkg/obj/fips140", module),
					// Writable, so the tree a checkout keeps can be deleted.
					"GOFLAGS=" + strings.TrimSpace(os.Getenv("GOFLAGS")+" -modcacherw"),
				},
				// A snapshot is upstream's frozen module. Nobody can add a
				// t.Serial to its tests, so it is vetted with upstream's list.
				vet: upstreamTestVet,
			}
			if module != version {
				snapshot.after = testName(snapshot.pkg, "gofips140-"+module)
			}
			t.registerTest("GOFIPS140="+version+" go test crypto/...", snapshot)
		}
	}

	// Test GOEXPERIMENT=nojsonv2.
	if !strings.Contains(goexperiment, "nojsonv2") {
		t.registerTest("GOEXPERIMENT=nojsonv2 go test encoding/json/...", &goTest{
			variant: "nojsonv2",
			env:     []string{"GOEXPERIMENT=" + goexperiments("nojsonv2")},
			pkg:     "encoding/json/...",
		})
	}

	// Test GOEXPERIMENT=runtimesecret.
	if !strings.Contains(goexperiment, "runtimesecret") {
		t.registerTest("GOEXPERIMENT=runtimesecret go test runtime/secret/...", &goTest{
			variant: "runtimesecret",
			env:     []string{"GOEXPERIMENT=" + goexperiments("runtimesecret")},
			pkg:     "runtime/secret/...",
		})
	}

	// Test GOEXPERIMENT=simd.
	if !strings.Contains(goexperiment, "simd") {
		// simd package is portable.
		t.registerTest("GOEXPERIMENT=simd go test simd", &goTest{
			variant: "simd",
			env:     []string{"GOEXPERIMENT=" + goexperiments("simd")},
			pkg:     "simd",
		})
		// simd/archsimd supports amd64, arm64, and wasm.
		archsimdSupported := goarch == "amd64" || goarch == "arm64" || goarch == "wasm"
		if archsimdSupported {
			t.registerTest("GOEXPERIMENT=simd go test simd/archsimd/...", &goTest{
				variant: "simd",
				env:     []string{"GOEXPERIMENT=" + goexperiments("simd")},
				pkg:     "simd/archsimd/...",
			})
		}
	}

	// Test ios/amd64 for the iOS simulator.
	if goos == "darwin" && goarch == "amd64" && t.cgoEnabled {
		t.registerTest("GOOS=ios on darwin/amd64",
			&goTest{
				variant:  "amd64ios",
				timeout:  300 * time.Second,
				runTests: "SystemRoots",
				env:      []string{"GOOS=ios", "CGO_ENABLED=1"},
				pkg:      "crypto/x509",
			})
	}

	// GC debug mode tests.
	if !t.compileOnly {
		t.registerTest("GODEBUG=gcstoptheworld=2 archive/zip",
			&goTest{
				variant: "gcstoptheworld2",
				timeout: 300 * time.Second,
				env:     []string{"GODEBUG=gcstoptheworld=2"},
				pkg:     "archive/zip",
			})
		t.registerTest("GODEBUG=gccheckmark=1 runtime",
			&goTest{
				variant: "gccheckmark",
				timeout: 300 * time.Second,
				env:     []string{"GODEBUG=gccheckmark=1"},
				pkg:     "runtime",
				first:   true,
			})
	}

	// Spectre mitigation smoke test.
	if goos == "linux" && goarch == "amd64" && !(gogcflags == "-spectre=all" && t.asmflags == "all=-spectre=all") {
		// Pick a bunch of packages known to have some assembly.
		pkgs := []string{"internal/runtime/...", "reflect", "crypto/...", "runtime"}
		t.registerTest("spectre",
			&goTest{
				variant: "spectre",
				env:     []string{"GOFLAGS=-gcflags=all=-spectre=all -asmflags=all=-spectre=all"},
				pkgs:    pkgs,
			})
	}

	// morestack tests.
	if !t.compileOnly {
		// hooks is the set of maymorestack hooks to test with.
		hooks := []string{"mayMoreStackPreempt", "mayMoreStackMove"}
		// hookPkgs is the set of package patterns to apply
		// the maymorestack hook to.
		hookPkgs := []string{"runtime/...", "reflect", "sync"}
		// unhookPkgs is the set of package patterns to
		// exclude from hookPkgs.
		unhookPkgs := []string{"runtime/testdata/..."}
		for _, hook := range hooks {
			// Construct the build flags to use the
			// maymorestack hook in the compiler and
			// assembler. We pass this via the GOFLAGS
			// environment variable so that it applies to
			// both the test itself and to binaries built
			// by the test.
			goFlagsList := []string{}
			for _, flag := range []string{"-gcflags", "-asmflags"} {
				for _, hookPkg := range hookPkgs {
					goFlagsList = append(goFlagsList, flag+"="+hookPkg+"=-d=maymorestack=runtime."+hook)
				}
				for _, unhookPkg := range unhookPkgs {
					goFlagsList = append(goFlagsList, flag+"="+unhookPkg+"=")
				}
			}
			goFlags := strings.Join(goFlagsList, " ")

			t.registerTest("maymorestack="+hook,
				&goTest{
					variant: hook,
					timeout: 600 * time.Second,
					env:     []string{"GOFLAGS=" + goFlags},
					pkgs:    []string{"runtime", "reflect", "sync"},
					// The hook makes runtime's tests the longest run of the suite, on about one CPU.
					early: true,
				})
		}
	}

	// Test that internal linking of standard packages does not
	// require libgcc. This ensures that we can install a Go
	// release on a system that does not have a C compiler
	// installed and still build Go programs (that don't use cgo).
	for _, pkg := range cgoPackages {
		if !t.internalLink() {
			break
		}

		// ARM libgcc may be Thumb, which internal linking does not support.
		if goarch == "arm" {
			break
		}

		// What matters is that the tests build and start up.
		// Skip expensive tests, especially x509 TestSystemRoots.
		run := "^Test[^CS]"
		if pkg == "net" {
			run = "TestTCPStress"
		}
		t.registerTest("Testing without libgcc.",
			&goTest{
				variant:  "nolibgcc",
				ldflags:  "-linkmode=internal -libgcc=none",
				runTests: run,
				pkg:      pkg,
			})
	}

	// Stub out following test on alpine until 54354 resolved.
	builderName := os.Getenv("GO_BUILDER_NAME")
	disablePIE := strings.HasSuffix(builderName, "-alpine")

	// Test internal linking of PIE binaries where it is supported.
	if t.internalLinkPIE() && !disablePIE {
		t.registerTest("internal linking, -buildmode=pie",
			&goTest{
				variant:   "pie_internal",
				timeout:   60 * time.Second,
				buildmode: "pie",
				ldflags:   "-linkmode=internal",
				env:       []string{"CGO_ENABLED=0"},
				pkg:       "reflect",
			})
		t.registerTest("internal linking, -buildmode=pie",
			&goTest{
				variant:   "pie_internal",
				timeout:   60 * time.Second,
				buildmode: "pie",
				ldflags:   "-linkmode=internal",
				env:       []string{"CGO_ENABLED=0"},
				pkg:       "crypto/internal/fips140test",
				runTests:  "TestFIPSCheck",
			})
		// Also test a cgo package.
		if t.cgoEnabled && t.internalLink() && !disablePIE {
			t.registerTest("internal linking, -buildmode=pie",
				&goTest{
					variant:   "pie_internal",
					timeout:   60 * time.Second,
					buildmode: "pie",
					ldflags:   "-linkmode=internal",
					pkg:       "os/user",
				})
		}
	}

	if t.extLink() && !t.compileOnly {
		if goos != "android" { // Android does not support non-PIE linking
			t.registerTest("external linking, -buildmode=exe",
				&goTest{
					variant:   "exe_external",
					timeout:   60 * time.Second,
					buildmode: "exe",
					ldflags:   "-linkmode=external",
					env:       []string{"CGO_ENABLED=1"},
					pkg:       "crypto/internal/fips140test",
					runTests:  "TestFIPSCheck",
				})
		}
		if t.externalLinkPIE() && !disablePIE {
			t.registerTest("external linking, -buildmode=pie",
				&goTest{
					variant:   "pie_external",
					timeout:   60 * time.Second,
					buildmode: "pie",
					ldflags:   "-linkmode=external",
					env:       []string{"CGO_ENABLED=1"},
					pkg:       "crypto/internal/fips140test",
					runTests:  "TestFIPSCheck",
				})
		}
	}

	// sync tests
	if t.hasParallelism() {
		t.registerTest("sync -cpu=10",
			&goTest{
				variant: "cpu10",
				timeout: 120 * time.Second,
				cpu:     "10",
				pkg:     "sync",
			})
	}

	const cgoHeading = "Testing cgo"
	if t.cgoEnabled {
		t.registerCgoTests(cgoHeading)
	}

	if goos == "wasip1" {
		t.registerTest("wasip1 host tests",
			&goTest{
				variant:   "host",
				pkg:       "internal/runtime/wasitest",
				timeout:   1 * time.Minute,
				runOnHost: true,
			})
	}

	// Runtime CPU tests.
	if !t.compileOnly && t.hasParallelism() {
		for i := 1; i <= 4; i *= 2 {
			t.registerTest(fmt.Sprintf("GOMAXPROCS=2 runtime -cpu=%d", i),
				&goTest{
					variant: "cpu" + strconv.Itoa(i),
					timeout: 300 * time.Second,
					cpu:     strconv.Itoa(i),
					gcflags: gogcflags,
					// We set GOMAXPROCS=2 in addition to -cpu=1,2,4 in order to test runtime bootstrap code,
					// creation of first goroutines and first garbage collections in the parallel setting.
					env: []string{"GOMAXPROCS=2"},
					pkg: "runtime",
				})
		}
	}

	if t.raceDetectorSupported() && !t.msan && !t.asan {
		// N.B. -race is incompatible with -msan and -asan.
		t.registerRaceTests()
	}

	if goos != "android" && !t.iOS() {
		// Only start multiple test dir shards on builders,
		// where they get distributed to multiple machines.
		// See issues 20141 and 31834.
		nShards := 1
		if os.Getenv("GO_BUILDER_NAME") != "" {
			nShards = 10
		}
		if n, err := strconv.Atoi(os.Getenv("GO_TEST_SHARDS")); err == nil {
			nShards = n
		}
		for shard := 0; shard < nShards; shard++ {
			id := fmt.Sprintf("%d_%d", shard, nShards)
			// A flag that is not -test.* turns off go test's result cache, and
			// one shard is the whole corpus, which is what no flag runs.
			var shardFlags []string
			if nShards > 1 {
				shardFlags = []string{fmt.Sprintf("-shard=%d", shard), fmt.Sprintf("-shards=%d", nShards)}
			}
			t.registerTest("../test",
				&goTest{
					variant: id,
					// Include the variant even though there's no overlap in test names.
					// This makes the test target more clearly distinct in our build
					// results and is important for load-balancing test shards.
					omitVariant: false,
					pkg:         "cmd/internal/testdir",
					testFlags:   shardFlags,
					runOnHost:   true,
					// The corpus runs as cosmo binaries through the exec
					// wrapper on a hosted runner, past go test's 10 minutes.
					timeout: 30 * time.Minute,
					// It runs through go test, not as a shared binary, so
					// go test caches its result.
					// The corpus waits on the cache and on single long programs, and the package tests fill those gaps.
					early: true,
					yield: true,
				},
			)
		}
	}
}

// addTest adds an arbitrary test callback to the test list.
//
// name must uniquely identify the test and heading must be non-empty.
func (t *tester) addTest(name, heading string, fn func(*distTest) error) {
	if t.testNames[name] {
		panic("duplicate registered test name " + name)
	}
	if heading == "" {
		panic("empty heading")
	}
	// Two simple checks for cases that would conflict with the fast path in registerTests.
	if !strings.Contains(name, ":") && heading != "Testing packages." {
		panic("empty variant is reserved exclusively for registerStdTest")
	} else if strings.HasSuffix(name, ":racebench") && heading != "Running benchmarks briefly." {
		panic("racebench variant is reserved exclusively for registerRaceBenchTest")
	}
	if t.testNames == nil {
		t.testNames = make(map[string]bool)
	}
	t.testNames[name] = true
	t.tests = append(t.tests, distTest{
		name:    name,
		heading: heading,
		fn:      fn,
	})
}

type registerTestOpt interface {
	isRegisterTestOpt()
}

// rtSkipFunc is a registerTest option that runs a skip check function before
// running the test.
type rtSkipFunc struct {
	skip func(*distTest) (string, bool) // Return message, true to skip the test
}

func (rtSkipFunc) isRegisterTestOpt() {}

// registerTest registers a test that runs the given goTest.
//
// Each Go package in goTest will have a corresponding test
// "<pkg>:<variant>", which must uniquely identify the test.
//
// heading and test.variant must be non-empty.
func (t *tester) registerTest(heading string, test *goTest, opts ...registerTestOpt) {
	var skipFunc func(*distTest) (string, bool)
	for _, opt := range opts {
		switch opt := opt.(type) {
		case rtSkipFunc:
			skipFunc = opt.skip
		}
	}
	// Register each test package as a separate test.
	register1 := func(test *goTest) {
		if test.variant == "" {
			panic("empty variant")
		}
		name := testName(test.pkg, test.variant)
		if test.shared {
			host := test.runOnHost && (goarch != gohostarch || goos != gohostos)
			pkgs := &t.sharedPkgs[hostIndex(host)]
			if !slices.Contains(*pkgs, test.pkg) {
				*pkgs = append(*pkgs, test.pkg)
			}
		}
		t.addTest(name, heading, func(dt *distTest) error {
			if skipFunc != nil {
				msg, skip := skipFunc(dt)
				if skip {
					test.printSkip(t, msg)
					return nil
				}
			}
			if test.shared && t.compileOnly {
				// The package's own run compiles what this test would start.
				return nil
			}
			w := &work{dt: dt, first: test.first, after: t.queued(test.after), yield: test.yield}
			w.cmd, w.flush = test.bgCommand(t, &w.out, &w.out)
			if test.shared {
				flush := w.flush
				w.flush = func() {
					flush()
					test.summarize(t, &w.out, w.cmd, time.Since(w.began))
				}
			}
			t.queue(w, test.alone)
			return nil
		})
		t.tests[len(t.tests)-1].early = test.early
	}
	if test.pkg != "" && len(test.pkgs) == 0 {
		// Common case. Avoid copying.
		register1(test)
		return
	}
	// TODO(dmitshur,austin): It might be better to unify the execution of 'go test pkg'
	// invocations for the same variant to be done with a single 'go test pkg1 pkg2 pkg3'
	// command, just like it's already done in registerStdTest and registerRaceBenchTest.
	// Those methods accumulate matched packages in stdMatches and benchMatches slices,
	// and we can extend that mechanism to work for all other equal variant registrations.
	// Do the simple thing to start with.
	//
	// Each package after the first builds with the first one's flags, so it
	// waits for the first one's command and takes its compiles from the cache.
	pkgs := test.packages()
	for idx, pkg := range pkgs {
		test1 := *test
		test1.pkg, test1.pkgs = pkg, nil
		if idx > 0 && test1.after == "" {
			test1.after = testName(pkgs[0], test.variant)
		}
		register1(&test1)
	}
}

// queued answers the work for the dist test named name that waits in the
// worklist, or nil when that test is not queued: it ran already, or this run
// leaves it out.
// queue adds w to the worklist. If alone is set, the works queued before w
// run to their end first.
func (t *tester) queue(w *work, alone bool) {
	if alone {
		t.runPending(w.dt)
	}
	t.worklist = append(t.worklist, w)
}

func (t *tester) queued(name string) *work {
	if name == "" {
		return nil
	}
	for _, pending := range t.worklist {
		if pending.dt.name == name {
			return pending
		}
	}
	return nil
}

// dirCmd constructs a Cmd intended to be run in the foreground.
// The command will be run in dir, and Stdout and Stderr will go to os.Stdout
// and os.Stderr.
func (t *tester) dirCmd(dir string, cmdline ...any) *exec.Cmd {
	bin, args := flattenCmdline(cmdline)
	cmd := exec.Command(bin, args...)
	if filepath.IsAbs(dir) {
		setDir(cmd, dir)
	} else {
		setDir(cmd, filepath.Join(goroot, dir))
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if vflag > 1 {
		errprintf("%#q\n", cmd)
	}
	return cmd
}

// flattenCmdline flattens a mixture of string and []string as single list
// and then interprets it as a command line: first element is binary, then args.
func flattenCmdline(cmdline []any) (bin string, args []string) {
	var list []string
	for _, x := range cmdline {
		switch x := x.(type) {
		case string:
			list = append(list, x)
		case []string:
			list = append(list, x...)
		default:
			panic("invalid dirCmd argument type: " + reflect.TypeOf(x).String())
		}
	}

	bin = list[0]
	if !filepath.IsAbs(bin) {
		panic("command is not absolute: " + bin)
	}
	return bin, list[1:]
}

func (t *tester) iOS() bool {
	return goos == "ios"
}

func (t *tester) out(v string) {
	if t.json {
		return
	}
	if t.banner == "" {
		return
	}
	fmt.Println("\n" + t.banner + v)
}

// extLink reports whether the current goos/goarch supports
// external linking.
func (t *tester) extLink() bool {
	if !cgoEnabled[goos+"/"+goarch] {
		return false
	}
	if goarch == "ppc64" && goos != "aix" && goos != "linux" {
		return false
	}
	return true
}

func (t *tester) internalLink() bool {
	if gohostos == "dragonfly" {
		// linkmode=internal fails on dragonfly since errno is a TLS relocation.
		return false
	}
	if goos == "android" {
		return false
	}
	if goos == "ios" {
		return false
	}
	// Internally linking cgo is incomplete on some architectures.
	// https://golang.org/issue/10373
	// https://golang.org/issue/14449
	if goarch == "mips64" || goarch == "mips64le" || goarch == "mips" || goarch == "mipsle" || goarch == "riscv64" {
		return false
	}
	if goos == "aix" {
		// linkmode=internal isn't supported.
		return false
	}
	if t.msan || t.asan {
		// linkmode=internal isn't supported by msan or asan.
		return false
	}
	return true
}

func (t *tester) internalLinkPIE() bool {
	if t.msan || t.asan {
		// linkmode=internal isn't supported by msan or asan.
		return false
	}
	switch goos + "-" + goarch {
	case "darwin-amd64", "darwin-arm64",
		"linux-amd64", "linux-arm64", "linux-loong64", "linux-ppc64", "linux-ppc64le", "linux-s390x",
		"android-arm64",
		"windows-amd64", "windows-386", "windows-arm64":
		return true
	}
	return false
}

func (t *tester) externalLinkPIE() bool {
	// General rule is if -buildmode=pie and -linkmode=external both work, then they work together.
	return t.internalLinkPIE() && t.extLink()
}

// supportedBuildmode reports whether the given build mode is supported.
func (t *tester) supportedBuildmode(mode string) bool {
	switch mode {
	case "c-archive", "c-shared", "shared", "plugin", "pie":
	default:
		fatalf("internal error: unknown buildmode %s", mode)
		return false
	}

	return buildModeSupported("gc", mode, goos, goarch)
}

func (t *tester) registerCgoTests(heading string) {
	cgoTest := func(variant string, subdir, linkmode, buildmode string, opts ...registerTestOpt) *goTest {
		gt := &goTest{
			variant:   variant,
			pkg:       "cmd/cgo/internal/" + subdir,
			buildmode: buildmode,
		}
		var ldflags []string
		if linkmode != "auto" {
			// "auto" is the default, so avoid cluttering the command line for "auto"
			ldflags = append(ldflags, "-linkmode="+linkmode)
		}

		if linkmode == "internal" {
			gt.tags = append(gt.tags, "internal")
			if buildmode == "pie" {
				gt.tags = append(gt.tags, "internal_pie")
			}
		}
		if buildmode == "static" {
			// This isn't actually a Go buildmode, just a convenient way to tell
			// cgoTest we want static linking.
			gt.buildmode = ""
			switch linkmode {
			case "external":
				ldflags = append(ldflags, `-extldflags "-static -pthread"`)
			case "auto":
				gt.env = append(gt.env, "CGO_LDFLAGS=-static -pthread")
			default:
				panic("unknown linkmode with static build: " + linkmode)
			}
			gt.tags = append(gt.tags, "static")
		}
		gt.ldflags = strings.Join(ldflags, " ")

		t.registerTest(heading, gt, opts...)
		return gt
	}

	// test, testtls, and testnocgo are run with linkmode="auto", buildmode=""
	// as part of go test cmd. Here we only have to register the non-default
	// build modes of these tests.

	// Stub out various buildmode=pie tests  on alpine until 54354 resolved.
	builderName := os.Getenv("GO_BUILDER_NAME")
	disablePIE := strings.HasSuffix(builderName, "-alpine")

	if t.internalLink() {
		cgoTest("internal", "test", "internal", "")
	}

	os := gohostos
	p := gohostos + "/" + goarch
	switch os {
	case "darwin", "windows":
		if !t.extLink() {
			break
		}
		// test linkmode=external, but __thread not supported, so skip testtls.
		cgoTest("external", "test", "external", "")

		gt := cgoTest("external-s", "test", "external", "")
		gt.ldflags += " -s"

		if t.supportedBuildmode("pie") && !disablePIE {
			cgoTest("auto-pie", "test", "auto", "pie")
			if t.internalLink() && t.internalLinkPIE() {
				cgoTest("internal-pie", "test", "internal", "pie")
			}
		}

	case "aix", "android", "dragonfly", "freebsd", "linux", "netbsd", "openbsd":
		gt := cgoTest("external-g0", "test", "external", "")
		gt.env = append(gt.env, "CGO_CFLAGS=-g0 -fdiagnostics-color")

		cgoTest("external", "testtls", "external", "")
		switch {
		case os == "aix":
			// no static linking
		case p == "freebsd/arm":
			// -fPIC compiled tls code will use __tls_get_addr instead
			// of __aeabi_read_tp, however, on FreeBSD/ARM, __tls_get_addr
			// is implemented in rtld-elf, so -fPIC isn't compatible with
			// static linking on FreeBSD/ARM with clang. (cgo depends on
			// -fPIC fundamentally.)
		default:
			// Check for static linking support
			var staticCheck rtSkipFunc
			ccName := compilerEnvLookup("CC", defaultcc, goos, goarch)
			cc, err := exec.LookPath(ccName)
			if err != nil {
				staticCheck.skip = func(*distTest) (string, bool) {
					return fmt.Sprintf("$CC (%q) not found, skip cgo static linking test.", ccName), true
				}
			} else {
				cmd := t.dirCmd("src/cmd/cgo/internal/test", cc, "-xc", "-o", "/dev/null", "-static", "-")
				cmd.Stdin = strings.NewReader("int main() {}")
				cmd.Stdout, cmd.Stderr = nil, nil // Discard output
				if err := cmd.Run(); err != nil {
					// Skip these tests
					staticCheck.skip = func(*distTest) (string, bool) {
						return "No support for static linking found (lacks libc.a?), skip cgo static linking test.", true
					}
				}
			}

			// Doing a static link with boringcrypto gets
			// a C linker warning on Linux.
			// in function `bio_ip_and_port_to_socket_and_addr':
			// warning: Using 'getaddrinfo' in statically linked applications requires at runtime the shared libraries from the glibc version used for linking
			if staticCheck.skip == nil && goos == "linux" && strings.Contains(goexperiment, "boringcrypto") {
				staticCheck.skip = func(*distTest) (string, bool) {
					return "skipping static linking check on Linux when using boringcrypto to avoid C linker warning about getaddrinfo", true
				}
			}

			// Static linking tests
			if goos != "android" && p != "netbsd/arm" && !t.msan && !t.asan {
				// TODO(#56629): Why does this fail on netbsd-arm?
				// TODO(#70080): Why does this fail with msan?
				// asan doesn't support static linking (this is an explicit build error on the C side).
				cgoTest("static", "testtls", "external", "static", staticCheck)
			}
			cgoTest("external", "testnocgo", "external", "", staticCheck)
			if goos != "android" && !t.msan && !t.asan {
				// TODO(#70080): Why does this fail with msan?
				// asan doesn't support static linking (this is an explicit build error on the C side).
				cgoTest("static", "testnocgo", "external", "static", staticCheck)
				cgoTest("static", "test", "external", "static", staticCheck)
				// -static in CGO_LDFLAGS triggers a different code path
				// than -static in -extldflags, so test both.
				// See issue #16651.
				if goarch != "loong64" && !t.msan && !t.asan {
					// TODO(#56623): Why does this fail on loong64?
					cgoTest("auto-static", "test", "auto", "static", staticCheck)
				}
			}

			// PIE linking tests
			if t.supportedBuildmode("pie") && !disablePIE {
				cgoTest("auto-pie", "test", "auto", "pie")
				if t.internalLink() && t.internalLinkPIE() {
					cgoTest("internal-pie", "test", "internal", "pie")
				}
				cgoTest("auto-pie", "testtls", "auto", "pie")
				cgoTest("auto-pie", "testnocgo", "auto", "pie")
			}
		}
	}
}

// markPkgDone counts a package result toward the run's progress. The total
// counts dist tests, so a result counts only where the package is one: a std
// package's own test. A variant reports packages too, crypto/... dozens of
// them, and counts as its one test when its command ends.
func (t *tester) markPkgDone(pkg string) {
	if t.testNames[pkg] && t.shouldRunTest(pkg) {
		t.markTestDone(pkg)
	}
}

// markTestDone counts one dist test toward the run's progress. The commands
// run in parallel, and testProgress holds the lock.
func (t *tester) markTestDone(name string) {
	if t.progress != nil {
		t.progress.markDone(name)
	}
}

// runPending runs pending test commands, in parallel, emitting headers as appropriate.
// When finished, it emits header for nextTest, which is going to run after the
// pending commands are done (and runPending returns).
// A test should call runPending if it wants to make sure that it is not
// running in parallel with earlier tests, or if it has some other reason
// for needing the earlier tests to be done.
func (t *tester) runPending(nextTest *distTest) {
	worklist := t.worklist
	t.worklist = nil

	maxbg := maxbg
	// for runtime.NumCPU() < 4 ||  runtime.GOMAXPROCS(0) == 1, do not change maxbg.
	// Because there is not enough CPU to parallel the testing of multiple packages.
	if runtime.NumCPU() > 4 && runtime.GOMAXPROCS(0) != 1 {
		for _, w := range worklist {
			// See go.dev/issue/65164
			// because GOMAXPROCS=2 runtime CPU usage is low,
			// so increase maxbg to avoid slowing down execution with low CPU usage.
			// This makes testing a single package slower,
			// but testing multiple packages together faster.
			if strings.Contains(w.dt.heading, "GOMAXPROCS=2 runtime") {
				maxbg = runtime.NumCPU()
				break
			}
		}
	}
	slots := make(chan struct{}, maxbg)

	slices.SortStableFunc(worklist, func(left, right *work) int {
		switch {
		case left.first == right.first:
			return 0
		case left.first:
			return -1
		}
		return 1
	})

	for _, w := range worklist {
		w.end = make(chan struct{})
		if w.early {
			go func(w *work) {
				<-w.ended
				w.end <- struct{}{}
			}(w)
			continue
		}
		w.start = make(chan bool)
		w.ended = make(chan struct{})
		// w.cmd must be set up to write to w.out. We can't check that, but we
		// can check for easy mistakes.
		if w.cmd.Stdout == nil || w.cmd.Stdout == os.Stdout || w.cmd.Stderr == nil || w.cmd.Stderr == os.Stderr {
			panic("work.cmd.Stdout/Stderr must be redirected")
		}
		go func(w *work) {
			if !<-w.start {
				timelog("skip", w.dt.name)
				w.printSkip(t, "skipped due to earlier error")
			} else {
				w.execute(t)
			}
			timelog("end", w.dt.name)
			close(w.ended)
			<-slots
			w.end <- struct{}{}
		}(w)
	}

	// A command takes a slot when any command ends, not when the oldest one
	// ends. The output still prints in order, but a long command no longer
	// keeps the slots behind it idle.
	var failed atomic.Bool
	failed.Store(t.failed)
	keepGoing := t.keepGoing
	go func() {
		for _, w := range worklist {
			if w.early {
				continue
			}
			if w.after != nil && w.after.ended != nil {
				// The works behind this one start while it waits.
				go func(waiting *work) {
					<-waiting.after.ended
					slots <- struct{}{}
					waiting.start <- !failed.Load() || keepGoing
				}(w)
				continue
			}
			slots <- struct{}{}
			w.start <- !failed.Load() || keepGoing
		}
	}()

	ended := 0
	var last *distTest
	for ended < len(worklist) {
		w := worklist[ended]
		dt := w.dt
		if t.lastHeading != dt.heading {
			t.lastHeading = dt.heading
			t.out(dt.heading)
		}
		if dt != last {
			// Assumes all the entries for a single dt are in one worklist.
			last = w.dt
			if vflag > 0 {
				fmt.Printf("# go tool dist test -run=^%s$\n", dt.name)
			}
		}
		if vflag > 1 {
			errprintf("%#q\n", w.cmd)
		}
		ended++
		<-w.end
		t.markTestDone(dt.name)
		os.Stdout.Write(w.out.Bytes())
		if w.elapsed > 0 && !t.json {
			reportTestStep(dt.name, w.elapsed, w.cmd.ProcessState)
		}
		// We no longer need the output, so drop the buffer.
		w.out = bytes.Buffer{}
		if w.err != nil {
			log.Printf("Failed: %v", w.err)
			t.failed = true
			failed.Store(true)
		}
	}
	if t.failed && !t.keepGoing {
		fatalf("FAILED")
	}

	if dt := nextTest; dt != nil {
		if t.lastHeading != dt.heading {
			t.lastHeading = dt.heading
			t.out(dt.heading)
		}
		if vflag > 0 {
			fmt.Printf("# go tool dist test -run=^%s$\n", dt.name)
		}
	}
}

// hasParallelism is a copy of the function
// internal/testenv.HasParallelism, which can't be used here
// because cmd/dist can not import internal packages during bootstrap.
func (t *tester) hasParallelism() bool {
	switch goos {
	case "js", "wasip1":
		return false
	}
	return true
}

func (t *tester) raceDetectorSupported() bool {
	if gohostos != goos {
		return false
	}
	if !t.cgoEnabled {
		return false
	}
	if !raceDetectorSupported(goos, goarch) {
		return false
	}
	// The race detector doesn't work on Alpine Linux:
	// golang.org/issue/14481
	if isAlpineLinux() {
		return false
	}
	// NetBSD support is unfinished.
	// golang.org/issue/26403
	if goos == "netbsd" {
		return false
	}
	return true
}

func isAlpineLinux() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	fi, err := os.Lstat("/etc/alpine-release")
	return err == nil && fi.Mode().IsRegular()
}

func (t *tester) registerRaceTests() {
	hdr := "Testing race detector"
	t.registerTest(hdr,
		&goTest{
			variant:  "race",
			race:     true,
			runTests: "Output",
			pkg:      "runtime/race",
		})
	t.registerTest(hdr,
		&goTest{
			variant:  "race",
			race:     true,
			runTests: "TestParse|TestEcho|TestStdinCloseRace|TestClosedPipeRace|TestTypeRace|TestFdRace|TestFdReadRace|TestFileCloseRace",
			pkgs:     []string{"flag", "net", "os", "os/exec", "encoding/gob"},
		})
	// We don't want the following line, because it
	// slows down all.bash (by 10 seconds on my laptop).
	// The race builder should catch any error here, but doesn't.
	// TODO(iant): Figure out how to catch this.
	// t.registerTest(hdr, &goTest{variant: "race", race: true, runTests: "TestParallelTest", pkg: "cmd/go"})
	if t.cgoEnabled {
		// Building cmd/cgo/internal/test takes a long time.
		// There are already cgo-enabled packages being tested with the race detector.
		// We shouldn't need to redo all of cmd/cgo/internal/test too.
		// The race builder will take care of this.
		// t.registerTest(hdr, &goTest{variant: "race", race: true, env: []string{"GOTRACEBACK=2"}, pkg: "cmd/cgo/internal/test"})
	}
	if t.extLink() {
		// Test with external linking; see issue 9133.
		t.registerTest(hdr,
			&goTest{
				variant:  "race-external",
				race:     true,
				ldflags:  "-linkmode=external",
				runTests: "TestParse|TestEcho|TestStdinCloseRace",
				pkgs:     []string{"flag", "os/exec"},
			})
	}
}

// cgoPackages is the standard packages that use cgo.
var cgoPackages = []string{
	"net",
	"os/user",
}

var funcBenchmark = []byte("\nfunc Benchmark")

// packageHasBenchmarks reports whether pkg has benchmarks.
// On any error, it conservatively returns true.
//
// This exists just to eliminate work on the builders, since compiling
// a test in race mode just to discover it has no benchmarks costs a
// second or two per package, and this function returns false for
// about 100 packages.
func (t *tester) packageHasBenchmarks(pkg string) bool {
	pkgDir := filepath.Join(goroot, "src", pkg)
	d, err := os.Open(pkgDir)
	if err != nil {
		return true // conservatively
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return true // conservatively
	}
	for _, name := range names {
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		slurp, err := os.ReadFile(filepath.Join(pkgDir, name))
		if err != nil {
			return true // conservatively
		}
		if bytes.Contains(slurp, funcBenchmark) {
			return true
		}
	}
	return false
}

// makeGOROOTUnwritable makes all $GOROOT files & directories non-writable to
// check that no tests accidentally write to $GOROOT.
func (t *tester) makeGOROOTUnwritable() (undo func()) {
	dir := os.Getenv("GOROOT")
	if dir == "" {
		panic("GOROOT not set")
	}

	type pathMode struct {
		path string
		mode os.FileMode
	}
	var dirs []pathMode // in lexical order

	undo = func() {
		for i := range dirs {
			os.Chmod(dirs[i].path, dirs[i].mode) // best effort
		}
	}

	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if suffix := strings.TrimPrefix(path, dir+string(filepath.Separator)); suffix != "" {
			if suffix == ".git" {
				// Leave Git metadata in whatever state it was in. It may contain a lot
				// of files, and it is highly unlikely that a test will try to modify
				// anything within that directory.
				return filepath.SkipDir
			}
		}
		if err != nil {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return nil
		}

		mode := info.Mode()
		if mode&0222 != 0 && (mode.IsDir() || mode.IsRegular()) {
			dirs = append(dirs, pathMode{path, mode})
		}
		return nil
	})

	// Run over list backward to chmod children before parents.
	for i := len(dirs) - 1; i >= 0; i-- {
		err := os.Chmod(dirs[i].path, dirs[i].mode&^0222)
		if err != nil {
			dirs = dirs[i:] // Only undo what we did so far.
			undo()
			fatalf("failed to make GOROOT read-only: %v", err)
		}
	}

	return undo
}

// raceDetectorSupported is a copy of the function
// internal/platform.RaceDetectorSupported, which can't be used here
// because cmd/dist can not import internal packages during bootstrap.
// The race detector only supports 48-bit VMA on arm64. But we don't have
// a good solution to check VMA size (see https://go.dev/issue/29948).
// raceDetectorSupported will always return true for arm64. But race
// detector tests may abort on non 48-bit VMA configuration, the tests
// will be marked as "skipped" in this case.
func raceDetectorSupported(goos, goarch string) bool {
	switch goos {
	case "linux":
		return goarch == "amd64" || goarch == "arm64" || goarch == "loong64" || goarch == "ppc64le" || goarch == "riscv64" || goarch == "s390x"
	case "darwin":
		return goarch == "amd64" || goarch == "arm64"
	case "freebsd", "netbsd", "windows":
		return goarch == "amd64"
	default:
		return false
	}
}

// fips140Supported is a copy of the function
// internal/platform.FIPS140Supported, which can't be used here
// because cmd/dist can not import internal packages during bootstrap.
func fips140Supported(goos, goarch string) bool {
	switch {
	case goarch == "wasm",
		goos == "windows" && goarch == "386",
		goos == "openbsd",
		goos == "aix":
		return false
	}
	return true
}

// buildModeSupported is a copy of the function
// internal/platform.BuildModeSupported, which can't be used here
// because cmd/dist can not import internal packages during bootstrap.
func buildModeSupported(compiler, buildmode, goos, goarch string) bool {
	if compiler == "gccgo" {
		return true
	}

	platform := goos + "/" + goarch

	switch buildmode {
	case "archive":
		return true

	case "c-archive":
		switch goos {
		case "aix", "darwin", "ios", "windows":
			return true
		case "linux":
			switch goarch {
			case "386", "amd64", "arm", "armbe", "arm64", "arm64be", "loong64", "ppc64", "ppc64le", "riscv64", "s390x":
				return true
			default:
				// Other targets do not support -shared,
				// per ParseFlags in
				// cmd/compile/internal/base/flag.go.
				// For c-archive the Go tool passes -shared,
				// so that the result is suitable for inclusion
				// in a PIE or shared library.
				return false
			}
		case "freebsd":
			return goarch == "amd64"
		}
		return false

	case "c-shared":
		switch platform {
		case "linux/amd64", "linux/arm", "linux/arm64", "linux/loong64", "linux/386", "linux/ppc64", "linux/ppc64le", "linux/riscv64", "linux/s390x",
			"android/amd64", "android/arm", "android/arm64", "android/386",
			"freebsd/amd64",
			"darwin/amd64", "darwin/arm64",
			"windows/amd64", "windows/386", "windows/arm64",
			"wasip1/wasm":
			return true
		}
		return false

	case "default":
		return true

	case "exe":
		return true

	case "pie":
		switch platform {
		case "linux/386", "linux/amd64", "linux/arm", "linux/arm64", "linux/loong64", "linux/ppc64", "linux/ppc64le", "linux/riscv64", "linux/s390x",
			"android/amd64", "android/arm", "android/arm64", "android/386",
			"freebsd/amd64",
			"darwin/amd64", "darwin/arm64",
			"ios/amd64", "ios/arm64",
			"aix/ppc64",
			"openbsd/arm64",
			"windows/386", "windows/amd64", "windows/arm64":
			return true
		}
		return false

	case "shared":
		switch platform {
		case "linux/386", "linux/amd64", "linux/arm", "linux/arm64", "linux/ppc64", "linux/ppc64le", "linux/s390x":
			return true
		}
		return false

	case "plugin":
		switch platform {
		case "linux/amd64", "linux/arm", "linux/arm64", "linux/386", "linux/loong64", "linux/riscv64", "linux/s390x", "linux/ppc64", "linux/ppc64le",
			"android/amd64", "android/386",
			"darwin/amd64", "darwin/arm64",
			"freebsd/amd64":
			return true
		}
		return false

	default:
		return false
	}
}

// isUnsupportedVMASize reports whether the failure is caused by an unsupported
// VMA for the race detector (for example, running the race detector on an
// arm64 machine configured with 39-bit VMA).
func isUnsupportedVMASize(w *work) bool {
	unsupportedVMA := []byte("unsupported VMA range")
	return strings.Contains(w.dt.name, ":race") && bytes.Contains(w.out.Bytes(), unsupportedVMA)
}

// isEnvSet reports whether the environment variable evar is
// set in the environment.
func isEnvSet(evar string) bool {
	evarEq := evar + "="
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, evarEq) {
			return true
		}
	}
	return false
}

func (t *tester) fips140Supported() bool {
	if !fips140Supported(goos, goarch) {
		return false
	}

	// Keep the platform checks below in sync with crypto/internal/fips140.Supported.
	// We don't test with the purego tag, so no need to check it.

	// Use GOFIPS140 or GOEXPERIMENT=boringcrypto, but not both.
	if strings.Contains(goexperiment, "boringcrypto") {
		return false
	}

	// For now, FIPS+ASAN doesn't need to work.
	// If this is made to work, also re-enable the test in check_test.go.
	if t.asan {
		return false
	}

	return true
}

// fips140Versions returns the list of versions available in lib/fips140.
func fips140Versions() []string {
	var versions []string
	zips, err := filepath.Glob(filepath.Join(goroot, "lib/fips140/*.zip"))
	if err != nil {
		fatalf("%v", err)
	}
	for _, zip := range zips {
		versions = append(versions, strings.TrimSuffix(filepath.Base(zip), ".zip"))
	}
	txts, err := filepath.Glob(filepath.Join(goroot, "lib/fips140/*.txt"))
	if err != nil {
		fatalf("%v", err)
	}
	for _, txt := range txts {
		versions = append(versions, strings.TrimSuffix(filepath.Base(txt), ".txt"))
	}
	return versions
}

// fipsModule answers the snapshot that GOFIPS140=version builds, out of dir
// (GOROOT/lib/fips140). A version with a .txt file there is an alias, and the
// file names the snapshot, which is how cmd/go resolves it. Any other version
// is a snapshot itself.
func fipsModule(dir, version string) string {
	data, err := os.ReadFile(filepath.Join(dir, version+".txt"))
	if errors.Is(err, fs.ErrNotExist) {
		return version
	}
	if err != nil {
		fatalf("reading the GOFIPS140 alias %s: %v", version, err)
	}
	module := strings.TrimSpace(string(data))
	if module == "" {
		fatalf("the GOFIPS140 alias %s names no snapshot", version)
	}
	return module
}

// goexperiments returns the GOEXPERIMENT value to use
// when running a test with the given experiments enabled.
//
// It preserves any existing GOEXPERIMENTs.
func goexperiments(exps ...string) string {
	if len(exps) == 0 {
		return goexperiment
	}
	existing := goexperiment
	if existing != "" {
		existing += ","
	}
	return existing + strings.Join(exps, ",")

}
