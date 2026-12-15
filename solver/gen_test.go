// SPDX-License-Identifier: Apache-2.0 OR MIT

package solver

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/posit-dev/go-pubgrub/versionset"
)

// edge is one requirement: package to, at versions in [lo, hi).
type edge struct {
	to     int
	lo, hi int64
}

// registry is generated test data kept in plain form, so a property can check
// a solution against it without asking the solver or the provider.
//
// Package p has versions 1..versions[p]. deps[p][v-1] is what version v needs.
// A package may only need packages with a higher index, so it is acyclic.
type registry struct {
	versions []int64
	deps     [][][]edge
	root     []edge
}

// genParams are the knobs of the random generator.
type genParams struct {
	pkgs        int // number of packages
	maxVersions int // each package gets 1..maxVersions versions
	maxDeps     int // each version gets 0..maxDeps requirements
	// loose makes every range open-ended upward (AtLeast), so choosing the
	// newest version of everything always works. Benchmarks use it to be
	// sure the registry is solvable.
	loose bool
	// rootDeps is how many requirements root has; 0 means up to maxDeps.
	rootDeps int
}

func pkgName(i int) string { return fmt.Sprintf("p%d", i) }

// genRegistry builds a random acyclic registry from seed.
func genRegistry(seed int64, gp genParams) *registry {
	rng := rand.New(rand.NewSource(seed))
	r := &registry{versions: make([]int64, gp.pkgs), deps: make([][][]edge, gp.pkgs)}
	for p := range r.versions {
		r.versions[p] = int64(1 + rng.Intn(gp.maxVersions))
	}
	pick := func(from, count int) []edge {
		var out []edge
		if from >= gp.pkgs-1 {
			return nil
		}
		seen := map[int]bool{}
		for range count {
			to := from + 1 + rng.Intn(gp.pkgs-from-1)
			if seen[to] {
				continue
			}
			seen[to] = true
			out = append(out, r.randomEdge(rng, to, gp.loose))
		}
		return out
	}
	for p := range r.deps {
		r.deps[p] = make([][]edge, r.versions[p])
		for v := range r.deps[p] {
			r.deps[p][v] = pick(p, rng.Intn(gp.maxDeps+1))
		}
	}
	rootN := gp.rootDeps
	if rootN == 0 {
		rootN = rng.Intn(gp.maxDeps + 1)
	}
	r.root = pick(-1, rootN)
	return r
}

func (r *registry) randomEdge(rng *rand.Rand, to int, loose bool) edge {
	top := r.versions[to]
	lo := int64(1 + rng.Intn(int(top)))
	if loose {
		return edge{to, lo, top + 1}
	}
	hi := lo + 1 + int64(rng.Intn(int(top-lo)+1))
	return edge{to, lo, hi}
}

// genTrap builds a registry that forces conflicts. Each of depth packages has
// a newest version that needs a middle package, whose only version needs a
// different version of one shared package. The clash shows only after the
// middle package is decided, so the solver has to backtrack. filler random
// packages sit behind them.
func genTrap(seed int64, depth, filler int) *registry {
	base := genRegistry(seed, genParams{pkgs: filler, maxVersions: 3, maxDeps: 3, loose: true})
	shared := 2 * depth
	off := shared + 1
	n := off + filler
	r := &registry{versions: make([]int64, n), deps: make([][][]edge, n)}
	for i := range depth {
		mid := depth + i
		r.versions[i] = 3
		r.deps[i] = [][]edge{
			nil,
			{{shared, 1, int64(depth) + 1}},
			{{mid, 1, 2}},
		}
		r.versions[mid] = 1
		r.deps[mid] = [][]edge{{{shared, int64(i) + 1, int64(i) + 2}}}
		r.root = append(r.root, edge{i, 1, 4})
	}
	r.versions[shared] = int64(depth)
	r.deps[shared] = make([][]edge, depth)
	r.root = append(r.root, edge{shared, 1, int64(depth) + 1})
	for p := range base.versions {
		q := off + p
		r.versions[q] = base.versions[p]
		r.deps[q] = make([][]edge, len(base.deps[p]))
		for v, es := range base.deps[p] {
			for _, e := range es {
				r.deps[q][v] = append(r.deps[q][v], edge{e.to + off, e.lo, e.hi})
			}
		}
	}
	for _, e := range base.root {
		r.root = append(r.root, edge{e.to + off, e.lo, e.hi})
	}
	return r
}

func toDeps(es []edge) []Dependency[string, set] {
	var out []Dependency[string, set]
	for _, e := range es {
		out = append(out, requirement(pkgName(e.to), versionset.Range(e.lo, e.hi)))
	}
	return out
}

// universe turns the registry into a Provider. Root is "root", version 1.
func (r *registry) universe() *universe {
	u := newUniverse()
	u.with("root", 1, toDeps(r.root)...)
	for p := range r.versions {
		for v := int64(1); v <= r.versions[p]; v++ {
			u.with(pkgName(p), v, toDeps(r.deps[p][v-1])...)
		}
	}
	return u
}

// clone copies the registry so a test can edit it.
func (r *registry) clone() *registry {
	c := &registry{
		versions: append([]int64(nil), r.versions...),
		deps:     make([][][]edge, len(r.deps)),
		root:     append([]edge(nil), r.root...),
	}
	for p := range r.deps {
		c.deps[p] = make([][]edge, len(r.deps[p]))
		for v := range r.deps[p] {
			c.deps[p][v] = append([]edge(nil), r.deps[p][v]...)
		}
	}
	return c
}

// edgeCount is the number of requirements, root's included.
func (r *registry) edgeCount() int {
	n := len(r.root)
	for p := range r.deps {
		for v := range r.deps[p] {
			n += len(r.deps[p][v])
		}
	}
	return n
}

// withoutEdge returns a copy with the k-th requirement removed.
func (r *registry) withoutEdge(k int) *registry {
	c := r.clone()
	if k < len(c.root) {
		c.root = append(c.root[:k], c.root[k+1:]...)
		return c
	}
	k -= len(c.root)
	for p := range c.deps {
		for v := range c.deps[p] {
			if k < len(c.deps[p][v]) {
				c.deps[p][v] = append(c.deps[p][v][:k], c.deps[p][v][k+1:]...)
				return c
			}
			k -= len(c.deps[p][v])
		}
	}
	panic("edge index out of range")
}

func (r *registry) String() string {
	var b strings.Builder
	show := func(es []edge) string {
		var parts []string
		for _, e := range es {
			parts = append(parts, fmt.Sprintf("%s[%d,%d)", pkgName(e.to), e.lo, e.hi))
		}
		return strings.Join(parts, " ")
	}
	fmt.Fprintf(&b, "root -> %s\n", show(r.root))
	for p := range r.versions {
		for v := int64(1); v <= r.versions[p]; v++ {
			fmt.Fprintf(&b, "%s@%d -> %s\n", pkgName(p), v, show(r.deps[p][v-1]))
		}
	}
	return b.String()
}
