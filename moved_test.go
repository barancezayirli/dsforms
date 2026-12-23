package main

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestNoPageIsLeftToMove is T16-AC1: the list of pages that are not made from
// the shared parts is empty and stays so, and a new page made without them is
// a problem at once.
func TestNoPageIsLeftToMove(t *testing.T) {
	t.Parallel()
	l := shipped(t)
	if len(notMoved) != 0 {
		t.Errorf("T16-AC1 not yet made from the shared parts: %q", slices.Sorted(maps.Keys(notMoved)))
	}

	l.templates = maps.Clone(l.templates)
	l.templates["templates/invoices.html"] = `{{define "content"}}<div class="invoice-box" style="color: #123456">Invoices</div>{{end}}`
	var said []string
	for _, p := range l.problems() {
		if strings.Contains(p, "invoices.html") {
			said = append(said, p)
		}
	}
	for _, want := range []string{"invoice-box", "a colour belongs in the stylesheet"} {
		if !strings.Contains(strings.Join(said, "\n"), want) {
			t.Errorf("T16-AC1 a new page made without the shared parts: nothing is said of %s: %q", want, said)
		}
	}
}
