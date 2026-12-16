// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"strings"
	"testing"
)

const mainOut = `goos: linux
goarch: amd64
pkg: example
BenchmarkSolve/size=50-16     100  23000 ns/op  1.000 decisions/op  4.000 backtracks/op  1000 B/op  100 allocs/op
BenchmarkSolve/size=50-16     100  24000 ns/op  1.000 decisions/op  4.000 backtracks/op  1010 B/op  100 allocs/op
BenchmarkSolve/size=50-16     100  25000 ns/op  1.000 decisions/op  4.000 backtracks/op  1020 B/op  101 allocs/op
PASS
ok  	example	1.2s
`

func cmp(t *testing.T, mainText, prText string) []string {
	t.Helper()
	b, err := Parse(strings.NewReader(mainText))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(strings.NewReader(prText))
	if err != nil {
		t.Fatal(err)
	}
	fails, err := Compare(b, p, DefaultTolerances)
	if err != nil {
		t.Fatal(err)
	}
	return fails
}

func wantFail(t *testing.T, fails []string, parts ...string) {
	t.Helper()
	if len(fails) == 0 {
		t.Fatal("expected a failure, got a pass")
	}
	for _, p := range parts {
		if !strings.Contains(strings.Join(fails, "\n"), p) {
			t.Errorf("failure does not mention %q:\n%s", p, strings.Join(fails, "\n"))
		}
	}
}

func TestUnchangedPasses(t *testing.T) {
	if f := cmp(t, mainOut, mainOut); len(f) != 0 {
		t.Fatalf("unchanged should pass: %v", f)
	}
}

func TestImprovedPasses(t *testing.T) {
	pr := strings.NewReplacer("100 allocs/op", "50 allocs/op", "1010 B/op", "500 B/op",
		"4.000 backtracks/op", "2.000 backtracks/op").Replace(mainOut)
	if f := cmp(t, mainOut, pr); len(f) != 0 {
		t.Fatalf("improvement should pass: %v", f)
	}
}

func TestWallTimeOnlyPasses(t *testing.T) {
	pr := strings.NewReplacer("23000 ns/op", "99000 ns/op", "24000 ns/op", "99000 ns/op",
		"25000 ns/op", "99000 ns/op").Replace(mainOut)
	if f := cmp(t, mainOut, pr); len(f) != 0 {
		t.Fatalf("wall-time change must not gate: %v", f)
	}
}

func TestSmallAllocJitterWithinTolerancePasses(t *testing.T) {
	pr := strings.ReplaceAll(mainOut, "100 allocs/op", "101 allocs/op")
	if f := cmp(t, mainOut, pr); len(f) != 0 {
		t.Fatalf("+1%% allocs is inside the tolerance: %v", f)
	}
}

func TestExtraAllocsFail(t *testing.T) {
	pr := strings.NewReplacer("100 allocs/op", "150 allocs/op", "101 allocs/op", "151 allocs/op").Replace(mainOut)
	wantFail(t, cmp(t, mainOut, pr), "BenchmarkSolve/size=50", "allocs/op")
}

func TestBiggerBytesFail(t *testing.T) {
	pr := strings.NewReplacer("1000 B/op", "2000 B/op", "1010 B/op", "2010 B/op", "1020 B/op", "2020 B/op").Replace(mainOut)
	wantFail(t, cmp(t, mainOut, pr), "BenchmarkSolve/size=50", "B/op")
}

func TestCountMetricGrowthFails(t *testing.T) {
	pr := strings.ReplaceAll(mainOut, "4.000 backtracks/op", "5.000 backtracks/op")
	wantFail(t, cmp(t, mainOut, pr), "BenchmarkSolve/size=50", "backtracks/op")
}

func TestDroppedMetricFails(t *testing.T) {
	pr := strings.ReplaceAll(mainOut, "  4.000 backtracks/op", "")
	wantFail(t, cmp(t, mainOut, pr), "backtracks/op", "missing on the PR")
}

func TestDroppedBenchmarkFails(t *testing.T) {
	wantFail(t, cmp(t, mainOut, "PASS\n"), "BenchmarkSolve/size=50", "missing on the PR")
}

func TestNewBenchmarkOnPRPasses(t *testing.T) {
	pr := mainOut + "BenchmarkNew-16  10  5 ns/op  9 B/op  9 allocs/op\n"
	if f := cmp(t, mainOut, pr); len(f) != 0 {
		t.Fatalf("a new benchmark has no baseline: %v", f)
	}
}

func TestMedianNotMax(t *testing.T) {
	// One wild outlier among five runs must not fail the gate: the median
	// (100 allocs, 1000 B) sits well inside the limit; the max (900) would not.
	pr := mainOut +
		"BenchmarkSolve/size=50-16  100  23000 ns/op  1.000 decisions/op  4.000 backtracks/op  1000 B/op  100 allocs/op\n" +
		"BenchmarkSolve/size=50-16  100  23000 ns/op  1.000 decisions/op  4.000 backtracks/op  9000 B/op  900 allocs/op\n"
	if f := cmp(t, mainOut, pr); len(f) != 0 {
		t.Fatalf("one outlier in five runs must not move the median: %v", f)
	}
}

// The metrics the gate promises to check, listed independently of gatedMetrics
// so deleting an entry there fails the test below.
var wantGated = []string{
	"allocs/op", "B/op", "decisions/op", "backtracks/op",
	"propagate-visits/op", "dependencies-calls/op",
}

// Every gated metric must fail on growth and pass when equal.
func TestEveryGatedMetricIsGated(t *testing.T) {
	row := func(vals map[string]string) string {
		s := "pkg: p\nBenchmarkX-4  1  1 ns/op"
		for _, m := range wantGated {
			s += "  " + vals[m] + " " + m
		}
		return s + "\n"
	}
	same := map[string]string{}
	for _, m := range wantGated {
		same[m] = "100"
	}
	base := row(same)
	if f := cmp(t, base, base); len(f) != 0 {
		t.Fatalf("equal values must pass: %v", f)
	}
	for _, m := range wantGated {
		t.Run(m, func(t *testing.T) {
			grown := map[string]string{}
			for k, v := range same {
				grown[k] = v
			}
			grown[m] = "200"
			wantFail(t, cmp(t, base, row(grown)), "BenchmarkX", m+" rose")
		})
	}
}

func TestEmptyMainIsAnError(t *testing.T) {
	b, _ := Parse(strings.NewReader("PASS\n"))
	if _, err := Compare(b, b, DefaultTolerances); err == nil {
		t.Fatal("an empty baseline must be an error, not a pass")
	}
}

func TestBaselineWithoutGatedMetricsFails(t *testing.T) {
	// -benchmem dropped on both sides: nothing would be checked.
	out := "pkg: example\nBenchmarkX-16  100  5 ns/op\n"
	wantFail(t, cmp(t, out, out), "BenchmarkX", "no gated metric")
}

func TestSameNameInTwoPackagesKeptApart(t *testing.T) {
	base := "pkg: a\nBenchmarkX-4  1  1 ns/op  10 B/op  10 allocs/op\npkg: b\nBenchmarkX-4  1  1 ns/op  10 B/op  10 allocs/op\n"
	pr := "pkg: a\nBenchmarkX-4  1  1 ns/op  10 B/op  10 allocs/op\npkg: b\nBenchmarkX-4  1  1 ns/op  10 B/op  99 allocs/op\n"
	f := cmp(t, base, pr)
	wantFail(t, f, "b BenchmarkX", "allocs/op")
	if strings.Contains(strings.Join(f, "\n"), "a BenchmarkX") {
		t.Errorf("package a did not regress: %v", f)
	}
}

// The limit is inclusive: exactly at the limit passes, one step above fails.
func TestBoundaryIsInclusive(t *testing.T) {
	line := func(allocs, bytes, idx string) string {
		return "pkg: p\nBenchmarkX-4  1  1 ns/op  " + idx + " decisions/op  " + bytes + " B/op  " + allocs + " allocs/op\n"
	}
	base := line("100", "1000", "4")
	if f := cmp(t, base, line("101", "1020", "4")); len(f) != 0 {
		t.Fatalf("exactly at the limit (1%% allocs, 2%% B/op, 0%% count) must pass: %v", f)
	}
	wantFail(t, cmp(t, base, line("102", "1000", "4")), "allocs/op")
	wantFail(t, cmp(t, base, line("100", "1021", "4")), "B/op")
	wantFail(t, cmp(t, base, line("100", "1000", "4.001")), "decisions/op")
}

func TestProcSuffixIgnored(t *testing.T) {
	pr := strings.ReplaceAll(mainOut, "-16 ", "-4 ")
	if f := cmp(t, mainOut, pr); len(f) != 0 {
		t.Fatalf("GOMAXPROCS suffix must not matter: %v", f)
	}
}
