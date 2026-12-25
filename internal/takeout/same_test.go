package takeout

import (
	"strings"
	"testing"
)

func TestTheTableOfFoldsReads(t *testing.T) {
	t.Parallel()
	if got, want := len(folds()), strings.Count(folded, "\n"); got != want || got < 2000 {
		t.Fatalf("%d signs of %d lines", got, want)
	}
	for one, two := range map[string]string{"Å": "A\u030a", "ﬁle": "FILE", "ΣΟΦΟΣ": "σοφος", "각": "\u1100\u1161\u11a8", "İ": "i\u0307", "Ꭰ": "ꭰ", "が": "か\u3099"} {
		if asCompared(one) != asCompared(two) {
			t.Errorf("%+q and %+q are two: %+q and %+q", one, two, asCompared(one), asCompared(two))
		}
	}
	for one, two := range map[string]string{"Café": "Cafe", "Cafè": "Café", "Дом": "Кот", "문의": "문"} {
		if asCompared(one) == asCompared(two) {
			t.Errorf("%q and %q are one", one, two)
		}
	}
}
