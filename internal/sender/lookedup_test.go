package sender

import "testing"

func TestADomainIsLookedUpByOneName(t *testing.T) { // LCH-R19
	t.Parallel()
	for typed, want := range map[string]string{
		"": "", "gmail.com": "gmail.com", "GMail.com": "gmail.com", "\uff27mail\u3002com": "gmail.com", "g\ufe0fmail.com": "gmail.com",
		"BÜCHER.example": "xn--bcher-kva.example", "XN--BCHER-KVA.example": "xn--bcher-kva.example", "müller.example": "xn--mller-kva.example",
		"[::1]": "[::1]", "no name.example": "no name.example",
	} {
		if got := LookedUp(typed); got != want {
			t.Errorf("LCH-R19 %+q is looked up as %q, want %q", typed, got, want)
		}
	}
	for _, none := range []string{"ü ü.example", "\u00ad", "a\xffb.example", "ü%.example", "ü/x.example", "ü:80"} { // whatever it gives, two of them stay two
		if got := LookedUp(none); got == "" {
			t.Errorf("LCH-R19 %+q, which can't be looked up, gives nothing", none)
		}
	}
}
