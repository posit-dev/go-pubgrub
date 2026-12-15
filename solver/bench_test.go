// SPDX-License-Identifier: Apache-2.0 OR MIT

package solver

import (
	"fmt"
	"testing"

	"github.com/posit-dev/go-pubgrub/versionset"
)

// BenchmarkSolve solves fixed generated registries. The sub-benchmark names
// are stable: other tooling compares runs by name.
//
// Besides ns/op and allocs it reports the solver's own counts per solve, which
// do not depend on the machine.
func BenchmarkSolve(b *testing.B) {
	type shape struct {
		name string
		reg  *registry
	}
	var shapes []shape
	for _, n := range []int{50, 200, 1000} {
		shapes = append(shapes, shape{
			fmt.Sprintf("size=%d", n),
			genRegistry(1, genParams{pkgs: n, maxVersions: 5, maxDeps: 4, loose: true, rootDeps: n / 10}),
		})
	}
	for _, d := range []int{4, 16} {
		shapes = append(shapes, shape{fmt.Sprintf("backtrack=%d", d), genTrap(1, d, 20)})
	}
	for _, sh := range shapes {
		b.Run(sh.name, func(b *testing.B) {
			u := sh.reg.universe()
			var st Stats
			b.ReportAllocs()
			for b.Loop() {
				s := New("root", versionset.Exactly(1), u)
				if _, err := s.Solve(); err != nil {
					b.Fatal(err)
				}
				st = s.Stats
			}
			b.ReportMetric(float64(st.Decisions), "decisions/op")
			b.ReportMetric(float64(st.Backtracks), "backtracks/op")
			b.ReportMetric(float64(st.PropagateVisits), "propagate-visits/op")
			b.ReportMetric(float64(st.DependenciesCalls), "dependencies-calls/op")
		})
	}
}
