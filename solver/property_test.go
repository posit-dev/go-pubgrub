// SPDX-License-Identifier: Apache-2.0 OR MIT

package solver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/posit-dev/go-pubgrub/versionset"
)

// propSeeds is how many seeds each property runs. PUBGRUB_PROP_SEEDS raises it
// for a longer sweep; -short lowers it.
func propSeeds(t *testing.T, def int) int {
	if v := os.Getenv("PUBGRUB_PROP_SEEDS"); v != "" {
		var n int
		if _, err := fmt.Sscan(v, &n); err != nil || n <= 0 {
			t.Fatalf("bad PUBGRUB_PROP_SEEDS %q", v)
		}
		return n
	}
	if testing.Short() {
		return def / 5
	}
	return def
}

// solveReg solves r. Each case is bounded by MaxRounds and a deadline, so a bad
// case ends with an error instead of hanging.
func solveReg(r *registry) (*Solution[string, set], error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := New("root", versionset.Exactly(1), r.universe())
	s.MaxRounds = 1_000_000
	s.Interrupt = ctx.Err
	return s.Solve()
}

// mustSolve returns (solution, true) or (nil, false) for Unsolvable; any other
// error fails the test with the seed and registry.
func mustSolve(t *testing.T, seed int64, r *registry) (*Solution[string, set], bool) {
	t.Helper()
	sol, err := solveReg(r)
	if err == nil {
		return sol, true
	}
	var un *Unsolvable[string, set]
	if errors.As(err, &un) {
		return nil, false
	}
	t.Fatalf("seed %d: solve failed: %v\n%s", seed, err, r)
	return nil, false
}

// chosen returns the version selected for package index p, or 0 if none, or -1
// if the selection is not a published version.
func chosen(sol *Solution[string, set], r *registry, p int) int64 {
	got, ok := sol.Selected[pkgName(p)]
	if !ok {
		return 0
	}
	for v := int64(1); v <= r.versions[p]; v++ {
		if got.Equal(versionset.Exactly(v)) {
			return v
		}
	}
	return -1
}

// checkSolution checks sol against the raw registry, not the solver's store.
func checkSolution(sol *Solution[string, set], r *registry) error {
	if got := sol.Selected["root"]; !got.Equal(versionset.Exactly(1)) {
		return fmt.Errorf("root selected as %v", got)
	}
	satisfied := func(es []edge, from string) error {
		for _, e := range es {
			v := chosen(sol, r, e.to)
			if v <= 0 {
				return fmt.Errorf("%s needs %s but it is not validly selected", from, pkgName(e.to))
			}
			if v < e.lo || v >= e.hi {
				return fmt.Errorf("%s needs %s[%d,%d) but got %d", from, pkgName(e.to), e.lo, e.hi, v)
			}
		}
		return nil
	}
	if err := satisfied(r.root, "root"); err != nil {
		return err
	}
	for p := range r.versions {
		v := chosen(sol, r, p)
		if v < 0 {
			return fmt.Errorf("%s selected as %v, not a published version", pkgName(p), sol.Selected[pkgName(p)])
		}
		if v == 0 {
			continue
		}
		if err := satisfied(r.deps[p][v-1], fmt.Sprintf("%s@%d", pkgName(p), v)); err != nil {
			return err
		}
	}
	return nil
}

// bruteSolvable tries every assignment (a version, or absent, per package).
// Leaving a package out only drops constraints, so a solution exists iff one
// exists in this space.
func bruteSolvable(r *registry) bool {
	n := len(r.versions)
	pick := make([]int64, n)
	ok := func(es []edge) bool {
		for _, e := range es {
			if v := pick[e.to]; v < e.lo || v >= e.hi {
				return false
			}
		}
		return true
	}
	var rec func(p int) bool
	rec = func(p int) bool {
		if p == n {
			if !ok(r.root) {
				return false
			}
			for q := range pick {
				if pick[q] != 0 && !ok(r.deps[q][pick[q]-1]) {
					return false
				}
			}
			return true
		}
		for v := int64(0); v <= r.versions[p]; v++ {
			pick[p] = v
			if rec(p + 1) {
				return true
			}
		}
		return false
	}
	return rec(0)
}

var (
	propParams  = genParams{pkgs: 8, maxVersions: 4, maxDeps: 3}
	smallParams = genParams{pkgs: 5, maxVersions: 4, maxDeps: 3}
)

func TestPropertySoundness(t *testing.T) {
	solved := 0
	for seed := range int64(propSeeds(t, 1500)) {
		r := genRegistry(seed, propParams)
		sol, ok := mustSolve(t, seed, r)
		if !ok {
			continue
		}
		solved++
		if err := checkSolution(sol, r); err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, r)
		}
	}
	if solved == 0 {
		t.Fatal("no generated registry was solvable; the property checked nothing")
	}
}

func TestPropertyExistenceMatchesBruteForce(t *testing.T) {
	var yes, no int
	for seed := range int64(propSeeds(t, 3000)) {
		r := genRegistry(seed, smallParams)
		_, got := mustSolve(t, seed, r)
		if want := bruteSolvable(r); got != want {
			t.Fatalf("seed %d: solver solvable=%v, brute force=%v\n%s", seed, got, want, r)
		}
		if got {
			yes++
		} else {
			no++
		}
	}
	if yes == 0 || no == 0 {
		t.Fatalf("generator is one-sided: %d solvable, %d not", yes, no)
	}
}

func TestPropertyDeterministic(t *testing.T) {
	for seed := range int64(propSeeds(t, 1000)) {
		r := genRegistry(seed, propParams)
		a, errA := solveReg(r)
		b, errB := solveReg(r)
		if (errA == nil) != (errB == nil) || (errA != nil && errA.Error() != errB.Error()) {
			t.Fatalf("seed %d: errors differ: %v vs %v\n%s", seed, errA, errB, r)
		}
		if errA == nil && (fmt.Sprint(a.Selected) != fmt.Sprint(b.Selected) || fmt.Sprint(a.Order) != fmt.Sprint(b.Order)) {
			t.Fatalf("seed %d: answers differ:\n%v %v\n%v %v\n%s", seed, a.Selected, a.Order, b.Selected, b.Order, r)
		}
	}
}

func TestPropertyRemovingDependencyKeepsSolvable(t *testing.T) {
	checked := 0
	for seed := range int64(propSeeds(t, 400)) {
		r := genRegistry(seed, propParams)
		if _, ok := mustSolve(t, seed, r); !ok {
			continue
		}
		for k := range r.edgeCount() {
			smaller := r.withoutEdge(k)
			if _, ok := mustSolve(t, seed, smaller); !ok {
				t.Fatalf("seed %d: removing requirement #%d made it unsolvable\nbefore:\n%s\nafter:\n%s", seed, k, r, smaller)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no solvable registry; the property checked nothing")
	}
}

// The trap registries force conflicts; the same properties must hold there.
func TestPropertyTrapRegistries(t *testing.T) {
	for depth := 1; depth <= 6; depth++ {
		for filler := 0; filler <= 4; filler += 2 {
			seed := int64(depth*10 + filler)
			r := genTrap(seed, depth, filler)
			sol, ok := mustSolve(t, seed, r)
			if !ok {
				t.Fatalf("depth %d filler %d: trap registry is solvable by construction\n%s", depth, filler, r)
			}
			if err := checkSolution(sol, r); err != nil {
				t.Fatalf("depth %d filler %d: %v\n%s", depth, filler, err, r)
			}
		}
	}
}
