package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// Whose address a message has, on the hosted service (T50 of phase 5; TAG-R11, TAG-AC17, design E20). The
// rule and each place are tested in person_address_test.go.

// TestEachOrganizationHasThePersonOfItsOwnForm: two have a form that is sent the same, and only one of them
// gave the field the kind Email. Its messages can be answered and get the freebie; nobody hears of the
// other's.
func TestEachOrganizationHasThePersonOfItsOwnForm(t *testing.T) { // TAG-AC17, TAG-R11, ORG-AC12, E20
	t.Parallel()
	g := givesByEmail(t)
	g.in(g.acme, func(s *store.Store) { accepts(t, s, "f1", oneOf(aField(atWork, fields.Email))) })
	g.in(g.box2(), func(s *store.Store) { accepts(t, s, "f9", oneOf(aField(atWork, fields.Text))) })
	for n, form := range []string{"f1", "f9"} {
		must(t, writes(t, g, 500+n, "/f/"+form, chrome, url.Values{"name": {"Elif"}, atWork: {"elif@" + form + ".example"}, "message": {"The list, please"}}.Encode()), http.StatusFound)
	}
	g.settled()
	g.got("TAG-AC17", "elif@f1.example", 1)
	g.got("TAG-R11", "elif@f9.example", 0)
	lineFor(t, "TAG-AC17", g.lines(), "elif@f1.example")
	for _, tc := range []struct {
		id, form string
		v        *visitor
		want     []string
	}{
		{g.acme, "f1", g.as(g.ada, g.acme), []string{"mailto:elif@f1.example"}},
		{g.box2(), "f9", g.as(g.ben, g.box2()), nil},
	} {
		var message string
		g.in(tc.id, func(s *store.Store) {
			message = value(t, s.DB(), "SELECT id FROM submissions WHERE form_id = ? ORDER BY rowid DESC LIMIT 1", tc.form)
		})
		a := must(t, tc.v.get(fmt.Sprintf("%s/admin/forms/%s/submissions/%s", tc.v.root, tc.form, message)), http.StatusOK)
		if got := hrefs(a, "Reply"); !slices.Equal(got, tc.want) {
			t.Errorf("TAG-AC17 \"Reply\" in %s writes to %q, want %q", tc.form, got, tc.want)
		}
	}
}

// TestAnAgentIsToldOfNoAddressThatIsKeptBack: of a held message whose text is hidden not even which field
// has the address, and of one that is not hidden it is told.
func TestAnAgentIsToldOfNoAddressThatIsKeptBack(t *testing.T) { // TAG-AC17, ORG-AC21, E20
	t.Parallel()
	h := theService(t, withAgents)
	h.hides()
	h.in(h.acme, func(s *store.Store) {
		held(t, s, "zz-acme-f", "seen", 0, map[string]string{"email": "zz-seen@visitors.example", "message": "Offer"})
	})
	_, text, _ := strings.Cut(h.asks(h.token(h.ada, h.acme), "list_quarantine", nil), " ")
	var said struct{ Submissions []map[string]any }
	if err := json.Unmarshal([]byte(text), &said); err != nil {
		t.Fatalf("%.300s: %v", text, err)
	}
	found := map[any]any{}
	for _, one := range said.Submissions {
		found[one["id"]] = one["address_field"]
	}
	for id, want := range map[string]any{"dim-1": nil, "dim-2": nil, "seen": "email"} {
		if got, listed := found[id]; !listed || got != want {
			t.Errorf("TAG-AC17 of %s (listed: %v) an agent is told that the address is in %v, want %v", id, listed, got, want)
		}
	}
}
