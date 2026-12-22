package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/emmansun/golt/internal/buildinfo"
)

// TestVersionFlag: -version answers without reading a corpus and prints the
// command name and build version to stdout.
func TestVersionFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	want := "goltdiff " + buildinfo.String() + "\n"
	if stdout.String() != want {
		t.Errorf("stdout is %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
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
