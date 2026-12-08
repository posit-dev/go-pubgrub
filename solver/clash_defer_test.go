// SPDX-License-Identifier: Apache-2.0 OR MIT

package solver

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/posit-dev/go-pubgrub/versionset"
)

// fixtureInvolvedOnly: d ranks first and its newest clashes with every c that
// a's 20 newest versions pin, so each conflict blames c and involves only d.
// The newest answer is a:29 c:29 d:2.
func fixtureInvolvedOnly() *universe {
	u := newUniverse().
		with("root", 1, requirement("a", ge(0)), requirement("d", ge(0))).
		with("d", 2).with("d", 4).
		with("a", 0, requirement("c", versionset.Exactly(0))).
		with("c", 0)
	for v := int64(10); v < 30; v++ {
		u.with("a", v, requirement("c", versionset.Exactly(v))).
			with("c", v, requirement("d", lt(3)))
	}
	return u
}

var (
	newestInvolvedOnly = map[string]int64{"root": 1, "a": 29, "c": 29, "d": 2}
	oldestInvolvedOnly = map[string]int64{"root": 1, "a": 0, "c": 0, "d": 4}
)

// runProvider wraps a universe the way a provider that widens Depender does:
// from a package's second Dependencies call on, each dependency names the run
// of adjacent published versions that carry the same one, ending at the next
// published version (open when the run reaches either end).
type runProvider struct{ *universe }

func (p runProvider) Dependencies(pkg string, version set) ([]Dependency[string, set], error) {
	deps, err := p.universe.Dependencies(pkg, version)
	if err != nil || p.calls[pkg] < 2 || len(deps) == 0 {
		return deps, err
	}
	asc := slices.Clone(p.versions[pkg])
	slices.Sort(asc)
	i := slices.IndexFunc(asc, func(v int64) bool { return versionset.Exactly(v).Equal(version) })
	has := func(j int, d Dependency[string, set]) bool {
		return slices.ContainsFunc(p.requires[pkg][asc[j]], func(x Dependency[string, set]) bool {
			return x.Package == d.Package && x.Allowed.Equal(d.Allowed)
		})
	}
	out := slices.Clone(deps)
	for k, d := range out {
		lo, hi := i, i
		for lo > 0 && has(lo-1, d) {
			lo--
		}
		for hi < len(asc)-1 && has(hi+1, d) {
			hi++
		}
		run := versionset.All()
		if lo > 0 {
			run = run.Intersect(versionset.AtLeast(asc[lo]))
		}
		if hi < len(asc)-1 {
			run = run.Intersect(versionset.LessThan(asc[hi+1]))
		}
		out[k].Depender = run
	}
	return out, nil
}

// involvedOnlyRun is one solve of fixtureInvolvedOnly.
type involvedOnlyRun struct {
	sol       *Solution[string, set]
	readA     int    // Dependencies calls for a
	picks     string // pkg/tier per pick
	involvedD int    // clashes with d among the involved
}

func solveInvolvedOnly(t *testing.T, runs bool, configure func(*Solver[string, set])) involvedOnlyRun {
	t.Helper()
	u := fixtureInvolvedOnly()
	var p Provider[string, set] = u
	if runs {
		p = runProvider{u}
	}
	s := New("root", versionset.Exactly(1), p)
	configure(s)
	var r involvedOnlyRun
	var picks []string
	s.pickHook = func(pkg string, tier int) { picks = append(picks, fmt.Sprintf("%s/%d", pkg, tier)) }
	s.clashHook = func(c clash[string]) {
		if slices.Contains(c.involved, "d") {
			r.involvedD++
		}
	}
	sol, err := s.Solve()
	if err != nil {
		t.Fatalf("Solve: %v", err)
	}
	r.sol, r.readA, r.picks = sol, u.calls["a"], strings.Join(picks, " ")
	return r
}

func deferInvolved(threshold int) func(*Solver[string, set]) {
	return func(s *Solver[string, set]) {
		s.ClashThreshold, s.ClashFirst, s.ClashDeferInvolved = threshold, true, true
	}
}

// d reaches the threshold only as an involved package. Deferred, its decision
// is undone and it is decided last (tier -1), after a and c.
func TestClashDeferInvolvedDecidesTheInvolvedPackageLast(t *testing.T) {
	r := solveInvolvedOnly(t, false, deferInvolved(1))
	assertSelected(t, r.sol, newestInvolvedOnly)
	if want := "root/0 d/0 a/0 c/0 a/0 c/2 d/-1"; r.picks != want {
		t.Errorf("picks = %q, want %q", r.picks, want)
	}
	if r.readA >= 11 {
		t.Errorf("read %d of a's 21 versions, want fewer than half", r.readA)
	}
}

// Without the new setting the tier rule is unchanged: d goes to the second
// tier, is decided again at once, and a walks down to its oldest version.
func TestClashDeferInvolvedOffKeepsTheSecondTier(t *testing.T) {
	r := solveInvolvedOnly(t, false, func(s *Solver[string, set]) {
		s.ClashThreshold, s.ClashFirst = 1, true
	})
	assertSelected(t, r.sol, oldestInvolvedOnly)
	if !strings.HasPrefix(r.picks, "root/0 d/0 a/0 c/0 d/1 a/0") {
		t.Errorf("picks = %q, want d decided again in the second tier", r.picks)
	}
	if r.readA != 21 {
		t.Errorf("read %d of a's versions, want 21", r.readA)
	}
}

// The tier only outranks the version count with ClashFirst; without it d,
// with two versions, is still decided before a.
func TestClashDeferInvolvedNeedsClashFirstToBeatRank(t *testing.T) {
	r := solveInvolvedOnly(t, false, func(s *Solver[string, set]) {
		s.ClashThreshold, s.ClashDeferInvolved = 1, true
	})
	assertSelected(t, r.sol, oldestInvolvedOnly)
}

// A provider that widens Depender (runProvider) hides d after its second
// Dependencies call for c: d=4 then rules out every c from 10 up during
// propagation, and each later conflict blames a with c involved. So d is
// involved in exactly 4 clashes (2 for each of the first two a versions), and
// a threshold above 4 never moves it.
func TestClashDeferInvolvedThresholdWithDependerRuns(t *testing.T) {
	for _, merge := range []bool{false, true} {
		for th := 1; th <= 5; th++ {
			t.Run(fmt.Sprintf("merge=%v/T=%d", merge, th), func(t *testing.T) {
				r := solveInvolvedOnly(t, true, func(s *Solver[string, set]) {
					deferInvolved(th)(s)
					s.MergeDependencies = merge
				})
				if th <= 4 {
					assertSelected(t, r.sol, newestInvolvedOnly)
					if !strings.HasSuffix(r.picks, " d/-1") {
						t.Errorf("picks = %q, want d decided last at tier -1", r.picks)
					}
					if r.readA >= 11 {
						t.Errorf("read %d of a's 21 versions, want fewer than half", r.readA)
					}
					return
				}
				assertSelected(t, r.sol, oldestInvolvedOnly)
				if r.involvedD != 4 {
					t.Errorf("d involved in %d clashes, want 4", r.involvedD)
				}
			})
		}
	}
}
