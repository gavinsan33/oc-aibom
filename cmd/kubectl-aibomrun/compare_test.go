package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gavinsan33/oc-aibomrun/internal/aibom"
)

// Differing libraries print one per line, aligned across runs, instead of
// one joined list per column.
func TestPrintCompareLibrariesOnePerLine(t *testing.T) {
	run := func(name string, libs map[string]string) aibom.AIBOM {
		a := aibom.AIBOM{}
		a.Name = name
		a.Data.Environment.Libraries = libs
		return a
	}
	var b bytes.Buffer
	printCompare(&b, []aibom.AIBOM{
		run("a", map[string]string{"torch": "2.11.0", "peft": "0.21.2", "trl": "1.17.1"}),
		run("b", map[string]string{"torch": "2.11.0", "peft": "0.21.3", "trl": "1.18.1"}),
	}, true)
	var lines []string
	for _, l := range strings.Split(b.String(), "\n") {
		if strings.Contains(l, "peft") || strings.Contains(l, "trl") {
			lines = append(lines, strings.Join(strings.Fields(l), " "))
		}
	}
	want := []string{"Libraries * peft 0.21.2 peft 0.21.3", "trl 1.17.1 (+1 identical) trl 1.18.1 (+1 identical)"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", lines, want)
	}
}
