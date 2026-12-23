package access

import (
	"strings"
	"testing"
)

// TestASecretThatIsMadeHasTheShapeOfALink, and a text of another shape has not.
func TestASecretThatIsMadeHasTheShapeOfALink(t *testing.T) { // C2
	t.Parallel()
	raw, _, err := NewLink()
	if err != nil {
		t.Fatal(err)
	}
	if !IsLink(raw) {
		t.Errorf("%q is made and is no link", raw)
	}
	for _, other := range []string{"", raw[1:], raw + "0", strings.ToUpper(raw), raw[1:] + "g", raw[1:] + "\x00"} {
		if IsLink(other) {
			t.Errorf("%q is taken as a link", other)
		}
	}
}
