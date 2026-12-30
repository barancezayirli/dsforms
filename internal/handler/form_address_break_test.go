package handler

import "testing"

// TestAnAddressMayGoOnAfterASlash, and after its "@", so that the name of its server stays whole.
// What was typed stays text.
func TestAnAddressMayGoOnAfterASlash(t *testing.T) { // TAG-AC9
	t.Parallel()
	const want = "https:/<wbr>/<wbr>a@<wbr>hooks.example/<wbr>&lt;b&gt;"
	if got := string(breakAddress("https://a@hooks.example/<b>")); got != want {
		t.Errorf("TAG-AC9 breakAddress = %q, want %q", got, want)
	}
}
