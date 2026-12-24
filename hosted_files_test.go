package main

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/orgs"
)

// TestAStartSaysWhenItsOpenFilesAreTooFew for as many databases as it may come to open.
func TestAStartSaysWhenItsOpenFilesAreTooFew(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	for _, tc := range []struct {
		files uint64
		says  bool
	}{{1024, true}, {6999, true}, {7000, false}, {1 << 20, false}} {
		said := fewFiles(tc.files, orgs.Usual.Most)
		if (said != "") != tc.says {
			t.Errorf("E12 with %d open files it says %q; want a line: %v", tc.files, said, tc.says)
		}
		if tc.says && (strings.Contains(said, "\n") || !strings.Contains(said, "files")) {
			t.Errorf("E12 it says %q, want one line about the files", said)
		}
	}
}
