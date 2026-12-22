package main

import (
	"slices"
	"strings"
	"testing"
)

// What the tests of waitlists, users, tokens and backups share (T13).

// focusOn fails unless one field of the page takes the focus when it opens, and
// it is this one.
func focusOn(t *testing.T, where string, a answer, field string) {
	t.Helper()
	var has []string
	for _, el := range mainOf(a).elements {
		if el.has("autofocus") {
			has = append(has, el.attr("name"))
		}
	}
	if !slices.Equal(has, []string{field}) {
		t.Errorf("%s: the focus is on %q, want %q alone", where, has, field)
	}
}

// questionBefore is what is asked before a form is sent: its title and its text,
// on the form or on its button.
func questionBefore(a answer, action string) (title, text string) {
	form := 0
	for _, el := range a.elements {
		if el.name == "form" && el.attr("action") == action {
			form = el.form
		}
		if form == 0 || el.form != form {
			continue
		}
		if el.has("data-confirm") {
			title, text = bare(el.attr("data-confirm-title")), bare(el.attr("data-confirm"))
		}
	}
	return title, text
}

// bare is a text without the two characters that nobody sees, which give what
// stands between them a direction of its own. An attribute can have no <bdi>.
func bare(text string) string { return strings.NewReplacer("\u2068", "", "\u2069", "").Replace(text) }

// notDone fails unless the answer to something that could not be done says so,
// in the look, there or on the page it leads to.
func notDone(t *testing.T, where string, v *visitor, a answer) {
	t.Helper()
	if a.to != "" {
		if a = v.get(a.to); a.status != 200 || !strings.Contains(a.body, "notice-error") {
			t.Errorf("%s: it leads to %s (%d), which does not say that it failed: %.200q", where, a.path, a.status, mainOf(a).words)
		}
		return
	}
	if a.status != 500 || !strings.Contains(a.body, "</html>") {
		t.Errorf("%s: %d %.120q, want 500 and a page", where, a.status, a.body)
		return
	}
	if !wentWrong(a) && !strings.Contains(a.body, "notice-error") {
		t.Errorf("%s: the page does not say that it failed: %.200q", where, mainOf(a).words)
	}
}
