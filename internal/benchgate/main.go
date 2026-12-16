// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

// Usage: go run ./internal/benchgate [-allocs-pct 1] [-bytes-pct 2] main.txt pr.txt
// Exit 0 pass, 1 regression, 2 bad input.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	tol := DefaultTolerances
	fs := flag.NewFlagSet("benchgate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Float64Var(&tol.AllocsPct, "allocs-pct", tol.AllocsPct, "allowed allocs/op growth, percent")
	fs.Float64Var(&tol.BytesPct, "bytes-pct", tol.BytesPct, "allowed B/op growth, percent")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		_, _ = fmt.Fprintln(stderr, "usage: benchgate [flags] main.txt pr.txt")
		return 2
	}
	base, err := load(fs.Arg(0))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "benchgate:", err)
		return 2
	}
	pr, err := load(fs.Arg(1))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "benchgate:", err)
		return 2
	}
	fails, err := Compare(base, pr, tol)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "benchgate:", err)
		return 2
	}
	if len(fails) > 0 {
		_, _ = fmt.Fprintf(stdout, "FAIL: %d regression(s) over main\n", len(fails))
		for _, f := range fails {
			_, _ = fmt.Fprintln(stdout, "  "+f)
		}
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "PASS: %d benchmarks, no gated metric rose over main\n", len(base))
	return 0
}

func load(path string) (Results, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return Parse(f)
}
