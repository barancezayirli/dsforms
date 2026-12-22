package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestBlankIsTheSameWhereverSomethingIsNeeded(t *testing.T) { // GRD-AC27, GRD-AC28, decided for T13: N4
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 1)
	v := admin(t, r)
	const long = "a new long password"
	letter := func(subject, text string) url.Values {
		return merged(filled(t, v.get(writeTo), writeTo), url.Values{"subject": {subject}, "body": {text}})
	}
	// Beside what every program calls blank: a next line, which a browser's own
	// check lets through, and a mark of the byte order, which Go's does.
	for _, blank := range []string{" ", "\u0085", "\uFEFF", "\u00A0", "\u3000", "\u2028", " \uFEFF\u0085\t"} {
		for _, tt := range []struct {
			path string
			sent url.Values
			says string
		}{
			{"/admin/waitlists/new", url.Values{"name": {blank}}, "Type a name."},
			{"/admin/waitlists/w1/edit", merged(typedList(), url.Values{"name": {blank}}), "Type a name."},
			{addToken, url.Values{"name": {blank}, "scopes": {"read"}, "reach": {"all"}}, "Type a name."},
			{"/admin/users/new", url.Values{"username": {blank}, "password": {long}, "confirm_password": {long}}, "Type a user name."},
			{writeTo, letter(blank, "We open soon."), "Type a subject."},
			{writeTo, letter("News", blank), "Type a text."},
		} {
			if a := v.post(tt.path, tt.sent); a.to != "" || !strings.Contains(a.words, tt.says) {
				t.Errorf("%s with %+q where something is needed: status %d, on to %q, want %q", tt.path, blank, a.status, a.to, tt.says)
			}
		}
	}
	if all := broadcastsOf(t, s); len(all) != 0 {
		t.Errorf("GRD-AC27 %d emails were sent", len(all))
	}
}
