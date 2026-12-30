package access

import (
	"fmt"
	"reflect"
	"testing"
)

// TestNamesForPeopleAndForms: what a page and the log call a person and a set of forms.
func TestNamesForPeopleAndForms(t *testing.T) { // T15-AC2
	t.Parallel()
	for name, want := range map[string]string{
		"ada": "AD", "a": "A", "ada lovelace": "AL", "ada.lovelace.king": "AL", "\u00e9mile": "\u00c9M", "\u4f60": "\u4f60", "": "?", " . ": "?",
		// T58: a sign is what a reader sees as one, however many it is made of.
		"e\u0301mile": "E\u0301M", "e\u0301mile zola": "E\u0301Z", "👩\u200d👩\u200d👧 ada": "👩\u200d👩\u200d👧A", "🇩🇪 🇩🇪": "🇩🇪🇩🇪", "🇩🇪ada": "🇩🇪A", "e\u0301": "E\u0301",
	} {
		if got := (User{Username: name}).Initials(); got != want {
			t.Errorf("T15-AC2 the initials of %q are %q, want %q", name, got, want)
		}
	}
	for _, c := range []struct {
		scope FormScope
		says  string
		ids   []string
	}{{AllForms(), "all forms", nil}, {FormScope{}, "no forms", nil}, {OnlyForms(nil), "no forms", nil}, {OnlyForms([]string{" f1", "", "f2"}), "f1,f2", []string{"f1", "f2"}}} {
		if got := fmt.Sprint(c.scope); got != c.says || len(c.scope.IDs()) != len(c.ids) || len(c.ids) > 0 && !reflect.DeepEqual(c.scope.IDs(), c.ids) {
			t.Errorf("T15-AC2 a scope is called %q with %q, want %q with %q", got, c.scope.IDs(), c.says, c.ids)
		}
	}
}
