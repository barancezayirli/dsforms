package mcpserver

import (
	"strings"
	"testing"
)

// TestAFormMadeAgainWithOtherContentsSaysSo: the form of the first call is given back, so an
// agent has to hear that what differs in the second was not taken.
func TestAFormMadeAgainWithOtherContentsSaysSo(t *testing.T) { // G5 of the check of phase 5, TAG-R5
	t.Parallel()
	h := newHarnessOpts(t, Options{}, "test-token", "setup")
	s := h.connect(t)
	list := []map[string]any{{"name": "email", "kind": "email"}}
	first := map[string]any{"name": "Table", "title": "Ask us", "fields": list}
	call(t, s, "create_form", first)
	for _, tt := range []struct {
		args    map[string]any
		differs bool
	}{
		{first, false},
		{map[string]any{"name": "Table", "title": "Ask us", "fields": list, "only_these_fields": true}, false},
		{map[string]any{"name": "Table", "title": "Ask them", "fields": list}, true},
		{map[string]any{"name": "Table", "fields": list}, true},
		{map[string]any{"name": "Table", "title": "Ask us"}, true},
		{map[string]any{"name": "Table", "title": "Ask us", "fields": list, "button": "Go"}, true},
		{map[string]any{"name": "Table", "title": "Ask us", "fields": list, "thanks": "Soon"}, true},
		{map[string]any{"name": "Table", "title": "Ask us", "fields": list, "colours": "dark"}, true},
		{map[string]any{"name": "Table", "title": "Ask us", "fields": list, "spam_threshold": 3}, true},
		{map[string]any{"name": "Table", "title": "Ask us", "fields": []map[string]any{{"name": "other"}}}, true},
	} {
		res := call(t, s, "create_form", tt.args)
		if got := resultText(res); res.IsError || strings.Contains(got, "was not taken") != tt.differs {
			t.Errorf("G5 %v is answered %q; want it to say that something was not taken: %v", tt.args, got, tt.differs)
		}
	}
}
