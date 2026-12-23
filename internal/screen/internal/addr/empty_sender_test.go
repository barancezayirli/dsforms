package addr

import (
	"maps"
	"testing"
)

// An address field sent empty is taken out, unless it was sent twice, and no
// other field is touched.
func TestAnEmptyAddressFieldIsTakenOut(t *testing.T) { // GRD-D27
	t.Parallel()
	for _, tt := range []struct {
		name         string
		fields, want map[string]string
		posted       map[string][]string
		ok           bool
	}{
		{"empty once", map[string]string{"Email": " \t", "note": ""}, map[string]string{"note": ""},
			map[string][]string{"Email": {" \t"}, "note": {""}}, true},
		{"empty, then sent again", map[string]string{"email": "", "note": "hi"}, map[string]string{"email": "", "note": "hi"},
			map[string][]string{"email": {"", "ada@example.com"}, "note": {"hi"}}, false},
		{"filled in", map[string]string{"email": "ada@example.com"}, map[string]string{"email": "ada@example.com"},
			map[string][]string{"email": {"ada@example.com", ""}}, true},
		{"no such field", map[string]string{"note": ""}, map[string]string{"note": ""},
			map[string][]string{"note": {""}}, true},
	} {
		fields := maps.Clone(tt.fields)
		if ok := DropEmptySender(fields, tt.posted); ok != tt.ok || !maps.Equal(fields, tt.want) {
			t.Errorf("GRD-D27 %s: %v with %q, want %v with %q", tt.name, ok, fields, tt.ok, tt.want)
		}
	}
}
