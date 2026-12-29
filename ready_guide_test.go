package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-AC28, E36 (T39): where a site forbids our script or our frame, nothing shows there and nothing can say why, so a
// guide does: which two lines of its policy let the ready-made form in.
func TestAGuideSaysWhatASiteHasToAllowForAReadyMadeForm(t *testing.T) {
	guides, err := filepath.Glob("docs/*.md")
	if err != nil || len(guides) == 0 {
		t.Fatalf("no guide found: %v", err)
	}
	for _, guide := range guides {
		text, err := os.ReadFile(guide)
		if err != nil {
			t.Fatal(err)
		}
		says := func(word string) bool { return strings.Contains(string(text), word) }
		if says("embed.js") && says("script-src") && says("frame-src") && says("Content-Security-Policy") {
			return
		}
	}
	t.Errorf("none of %q says that a site with a Content-Security-Policy has to allow embed.js in script-src and the form in frame-src", guides)
}
