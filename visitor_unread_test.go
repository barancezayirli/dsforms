package main

import (
	"net/http"
	"strings"
	"testing"
)

// A post with nothing that can be read may well be the website's doing, so the
// page never says that the visitor left a field empty.
func TestASignUpThatCannotBeReadIsNotTheVisitorsMistake(t *testing.T) { // T14-4
	t.Parallel()
	r, _, places := public(t, nil)
	list := places[1]
	for what, sent := range map[string]struct{ kind, body string }{
		"sent as plain text":           {"text/plain", "email=ada@example.org"},
		"sent as JSON of another kind": {"application/ld+json", `{"email":"ada@example.org"}`},
		"with no fields":               {urlencoded, ""},
	} {
		a := newVisitor(t, r).sends(list.path, chrome, sent.kind, sent.body)
		ownPage(t, what, a, http.StatusBadRequest, notSent(list.noun), `(?i)\bnothing could be read\b`, `was not sent\. Please tell the owner of the website\.$`)
		if strings.Contains(a.words, "fill in") {
			t.Errorf("%s: the page asks the visitor to fill in: %q", what, a.words)
		}
		a = newVisitor(t, r).sends(list.path, asJSON, sent.kind, sent.body)
		if a.status != http.StatusBadRequest || a.body != "email is required\n" {
			t.Errorf("%s, by a program: %d %q, want 400 and the answer of before", what, a.status, a.body)
		}
	}
}
