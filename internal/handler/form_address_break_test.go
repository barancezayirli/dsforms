package handler

import (
	"fmt"
	"testing"
)

// TestAnAddressMayGoOnAfterASlash, and after its "@", so that the name of its server stays whole.
// What was typed stays text.
func TestAnAddressMayGoOnAfterASlash(t *testing.T) { // TAG-AC9
	t.Parallel()
	const want = "https:/<wbr>/<wbr>a@<wbr>hooks.example/<wbr>&lt;b&gt;"
	if got := string(breakAddress("https://a@hooks.example/<b>")); got != want {
		t.Errorf("TAG-AC9 breakAddress = %q, want %q", got, want)
	}
}

// TestAnAddressGoesOnAfterItsAtAndItsDots, and nothing else of the text around it does.
func TestAnAddressGoesOnAfterItsAtAndItsDots(t *testing.T) { // LCH-R17
	t.Parallel()
	for typed, want := range map[string]string{
		"ada.b@mail.boxworks.example":                  "ada.<wbr>b@<wbr>mail.<wbr>boxworks.<wbr>example",
		"Write to ada@box.example. Version 1.2 is it.": "Write to ada@<wbr>box.<wbr>example. Version 1.2 is it.",
		"ada@box.example, b.c@d.example":               "ada@<wbr>box.<wbr>example, b.<wbr>c@<wbr>d.<wbr>example",
		"<b>a.b</b> ada@box.example":                   "&lt;b&gt;a.b&lt;/b&gt; ada@<wbr>box.<wbr>example",
		"hooks.example, version 1.2":                   "hooks.example, version 1.2",
	} {
		if got := fmt.Sprint(breakable(typed)); got != want {
			t.Errorf("LCH-R17 %q is %q on the page, want %q", typed, got, want)
		}
	}
}
