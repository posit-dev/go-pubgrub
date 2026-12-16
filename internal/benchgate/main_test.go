// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, name, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunExitCodes(t *testing.T) {
	base := writeFile(t, "base.txt", mainOut)
	worse := writeFile(t, "pr.txt", strings.ReplaceAll(mainOut, "4.000 backtracks/op", "5.000 backtracks/op"))
	empty := writeFile(t, "empty.txt", "PASS\n")
	cases := []struct {
		name string
		args []string
		want int
		out  string
	}{
		{"pass", []string{base, base}, 0, "PASS"},
		{"regression", []string{base, worse}, 1, "FAIL"},
		{"empty baseline", []string{empty, base}, 2, ""},
		{"missing file", []string{base, filepath.Join(t.TempDir(), "nope")}, 2, ""},
		{"wrong arg count", []string{base}, 2, ""},
		{"bad flag", []string{"-nope", base, base}, 2, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if got := run(c.args, &out, &errOut); got != c.want {
				t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", got, c.want, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), c.out) {
				t.Errorf("stdout %q lacks %q", out.String(), c.out)
			}
			if c.want == 2 && errOut.Len() == 0 {
				t.Error("exit 2 should explain itself on stderr")
			}
		})
	}
}
