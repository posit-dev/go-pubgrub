// SPDX-License-Identifier: Apache-2.0 OR MIT

package solver

import (
	"slices"
	"testing"

	"github.com/posit-dev/go-pubgrub/versionset"
)

func spareRequested(s *Solver[string, set]) {
	s.ClashThreshold, s.ClashFirst, s.ClashDeferInvolved = 2, true, true
	s.ClashSpareRequested = true
}

// solveSpare solves u with the given settings and returns the solution and the
// packages that left the default tier.
func solveSpare(t *testing.T, u *universe, configure func(*Solver[string, set])) (*Solution[string, set], []string) {
	t.Helper()
	s := New("root", versionset.Exactly(1), u)
	configure(s)
	var moved []string
	s.pickHook = func(pkg string, tier int) {
		if tier != tierDefault && !slices.Contains(moved, pkg) {
			moved = append(moved, pkg)
		}
	}
	sol, err := s.Solve()
	if err != nil {
		t.Fatalf("Solve: %v", err)
	}
	slices.Sort(moved)
	return sol, moved
}

// fixtureTwoRequested: s and t are both requested. s has fewer versions, so it
// is decided first at its newest, and t's three newest versions each pin the
// older s. (lm-eval: sympy and torch.)
func fixtureTwoRequested() *universe {
	u := newUniverse().
		with("root", 1, requirement("s", ge(0)), requirement("t", ge(0))).
		with("s", 13).with("s", 14).
		with("t", 41, requirement("s", ge(0)))
	for v := int64(50); v < 53; v++ {
		u.with("t", v, requirement("s", versionset.Exactly(13)))
	}
	return u
}

// Without the setting, s is deferred as the involved package and walked down
// so t can take its newest. With it, the clash counts for nothing and t gives
// way, as it does with the clash order off.
func TestClashSpareRequestedKeepsARequestedPackage(t *testing.T) {
	sol, moved := solveSpare(t, fixtureTwoRequested(), deferInvolved(2))
	assertSelected(t, sol, map[string]int64{"root": 1, "s": 13, "t": 52})
	if !slices.Equal(moved, []string{"s", "t"}) {
		t.Errorf("moved = %v, want s and t", moved)
	}

	sol, moved = solveSpare(t, fixtureTwoRequested(), spareRequested)
	assertSelected(t, sol, map[string]int64{"root": 1, "s": 14, "t": 41})
	if len(moved) != 0 {
		t.Errorf("moved = %v, want none", moved)
	}

	off, _ := solveSpare(t, fixtureTwoRequested(), func(*Solver[string, set]) {})
	assertSelected(t, off, map[string]int64{"root": 1, "s": 14, "t": 41})
}

// fixtureFixedDependency: py is requested with one version, like a target
// interpreter. m is decided before d and holds n below 3; d's two newest want n
// from 3. Then x's two newest are turned down by py. (cheminf: mordred, datamol,
// networkx, and packages that do not support the interpreter.)
func fixtureFixedDependency() *universe {
	return newUniverse().
		with("root", 1,
			requirement("py", versionset.Exactly(1)),
			requirement("m", ge(0)), requirement("d", ge(0)), requirement("x", ge(0))).
		with("py", 1).
		with("m", 6).
		with("m", 12, requirement("n", lt(3))).
		with("d", 125).
		with("d", 129, requirement("n", ge(3))).
		with("d", 130, requirement("n", ge(3))).
		with("n", 1).with("n", 2).with("n", 3).with("n", 4).with("n", 5).
		with("x", 1).with("x", 2).
		with("x", 3, requirement("py", ge(2))).
		with("x", 4, requirement("py", ge(2)))
}

// Without the setting, deferring py undoes every decision, and d (first tier by
// then) goes before m and walks it down. With it, py and m stay decided.
func TestClashSpareRequestedDoesNotUndoAFixedDependency(t *testing.T) {
	sol, moved := solveSpare(t, fixtureFixedDependency(), deferInvolved(2))
	assertSelected(t, sol, map[string]int64{"root": 1, "py": 1, "m": 6, "d": 130, "n": 5, "x": 2})
	if !slices.Contains(moved, "py") {
		t.Errorf("moved = %v, want py among them", moved)
	}

	sol, moved = solveSpare(t, fixtureFixedDependency(), spareRequested)
	assertSelected(t, sol, map[string]int64{"root": 1, "py": 1, "m": 12, "d": 125, "n": 2, "x": 2})
	if !slices.Equal(moved, []string{"n"}) {
		t.Errorf("moved = %v, want only n", moved)
	}
}

// fixtureNotRequested is fixtureInvolvedOnly with d reached through e instead
// of requested. (flask-appbuilder: python-dateutil.)
func fixtureNotRequested() *universe {
	u := newUniverse().
		with("root", 1, requirement("a", ge(0)), requirement("e", ge(0))).
		with("e", 1, requirement("d", ge(0))).
		with("d", 2).with("d", 4).
		with("a", 0, requirement("c", versionset.Exactly(0))).
		with("c", 0)
	for v := int64(10); v < 30; v++ {
		u.with("a", v, requirement("c", versionset.Exactly(v))).
			with("c", v, requirement("d", lt(3)))
	}
	return u
}

// A package that is not requested is still deferred, so the requested a keeps
// its newest version.
func TestClashSpareRequestedStillDefersOtherPackages(t *testing.T) {
	want := map[string]int64{"root": 1, "a": 29, "c": 29, "d": 2, "e": 1}
	sol, moved := solveSpare(t, fixtureNotRequested(), spareRequested)
	assertSelected(t, sol, want)
	if !slices.Contains(moved, "d") {
		t.Errorf("moved = %v, want d among them", moved)
	}
}

// The setting does nothing without a threshold.
func TestClashSpareRequestedNeedsAThreshold(t *testing.T) {
	sol, moved := solveSpare(t, fixtureFixedDependency(), func(s *Solver[string, set]) {
		s.ClashSpareRequested = true
	})
	assertSelected(t, sol, map[string]int64{"root": 1, "py": 1, "m": 12, "d": 125, "n": 2, "x": 2})
	if len(moved) != 0 {
		t.Errorf("moved = %v, want none", moved)
	}
}
