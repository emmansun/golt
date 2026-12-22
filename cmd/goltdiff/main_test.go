package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/emmansun/golt/internal/buildinfo"
)

// TestVersionFlag: -version answers without reading a corpus and prints the
// command name and build version to stdout, even when another argument would
// fail flag parsing.
func TestVersionFlag(t *testing.T) {
	for _, args := range [][]string{{"-version"}, {"--version"}, {"-bogus", "-version"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q exit is %d, want 0: %s", args, code, stderr.String())
		}
		want := "goltdiff " + buildinfo.String() + "\n"
		if stdout.String() != want {
			t.Errorf("%q stdout is %q, want %q", args, stdout.String(), want)
		}
		if stderr.Len() != 0 {
			t.Errorf("%q stderr is %q, want empty", args, stderr.String())
		}
	}
}

// TestUnexpectedArgumentExitsTwo: positional arguments are rejected as a usage
// error rather than silently ignored.
func TestUnexpectedArgumentExitsTwo(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"extra"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit is %d, want 2", code)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), `goltdiff: unexpected argument "extra"`) {
		t.Errorf("stderr is %q, want the unexpected argument message", stderr.String())
	}
}

// TestUnreadableCorpusExitsTwo: a missing corpus is an invocation problem, not a
// mismatch, so the command reports it on stderr and exits 2.
func TestUnreadableCorpusExitsTwo(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-golden", "does-not-exist.jsonl"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit is %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "goltdiff:") {
		t.Errorf("stderr is %q, want the goltdiff error prefix", stderr.String())
	}
}
