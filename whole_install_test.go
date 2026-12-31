package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// The whole of phase 4 on an install (T46; ACT-AC50): each part is tested alone, here they work together.

// TestAMessageGoesAllTheWay: from the ready-made form on another site through each kind of step to the freebie,
// which is as large as one may be. The form has more messages of this month than any plan lets in.
func TestAMessageGoesAllTheWay(t *testing.T) { // ACT-AC50, R23
	t.Parallel()
	file := someBytes(tenMegabytes)
	o, c := wholeWay(t, true, file)
	many(t, c.s, "f1", 20_000)
	c.sql("UPDATE submissions SET created_at = datetime('now')")
	const who, asks = "elif@example.com", "the price list, please" // as typedBy has it
	v, page := fillsInThere(t, c.r, 1, "f1", typedBy("Elif Demir", who))
	id := value(t, c.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
	c.tries(id)

	o.has("ACT-AC50", who, theWholeWay...)
	for way, texts := range o.reached(who) {
		if told := way != "waitlist" && way != "freebie"; told && !strings.Contains(texts[0], asks) {
			t.Errorf("ACT-AC50 what came by %q has nothing of the message: %q", way, texts[0])
		}
	}
	c.hasPeople("ACT-AC50", "Elif Demir <"+who+">")
	if got := peopleOf(t, c.s, "w1"); !slices.Equal(got, []string{"1 " + who + " Elif Demir"}) {
		t.Errorf("ACT-AC50 on the waitlist there are %q", got)
	}
	saysTheWay(t, "ACT-AC50", c.opens(id), nil)

	if page = must(t, v.get(page.path), http.StatusOK); !strings.Contains(page.words, hereItIs) || !strings.Contains(page.words, alsoSent+who) {
		t.Errorf("ACT-AC50 the visitor lands on %s, which says %q", page.path, page.words)
	}
	isDownload(t, "ACT-AC50", v.get(page.path+"/file"), "Price list 2027.pdf", file)
	givesTheFile(t, c.r, "ACT-AC50", gotBy(t, o.box, "ACT-AC50", who, 2)[1], "Price list 2027.pdf", file)
}

// TestWithoutAMailServerAllButTheEmailsIsDone: what can't go out says what is missing, and nobody is promised it.
func TestWithoutAMailServerAllButTheEmailsIsDone(t *testing.T) { // ACT-AC50, form.freebie.nomail
	t.Parallel()
	o, c := wholeWay(t, false, priceList)
	const who = "elif@example.com"
	v, page := fillsInThere(t, c.r, 1, "f1", typedBy("Elif Demir", who))
	id := value(t, c.s.DB(), "SELECT id FROM submissions")
	c.tries(id)

	o.has("ACT-AC50", who, "slack", "discord", "webhook", "twenty")
	if n := len(o.box.Got()); n != 0 {
		t.Errorf("ACT-AC50 there is no mail server, and %d emails went out", n)
	}
	if got := peopleOf(t, c.s, "w1"); !slices.Equal(got, []string{"1 " + who + " Elif Demir"}) {
		t.Errorf("ACT-AC50 on the waitlist there are %q", got)
	}
	const missing = `(?i)\bemail is not set up\b|\bno mail server\b`
	h := c.opens(id)
	saysTheWay(t, "ACT-AC50", h, map[string]string{"email": missing, "freebie": missing})
	if one := h.lines[slices.Index(theWholeWay, "waitlist")]; !strings.Contains(one.words, unconfirmed) {
		t.Errorf("ACT-AC50 the line of the waitlist reads %q, want that there was no confirmation", one.words)
	}
	if page = must(t, v.get(page.path), http.StatusOK); !strings.Contains(page.words, hereItIs) || strings.Contains(page.words, "@") || strings.Contains(strings.ToLower(page.words), "email") {
		t.Errorf("ACT-AC50 without a mail server the visitor's page says %q, want the freebie and nothing of an email", page.words)
	}
	isDownload(t, "ACT-AC50", v.get(page.path+"/file"), "Price list 2027.pdf", priceList)
	if says := must(t, c.v.get(itsFreebie), http.StatusOK).words; !strings.Contains(says, "Email is not set up on this server") {
		t.Errorf("ACT-AC50 the page of the freebie says %q", says)
	}
}

// everyPage of an install is where whoever runs it can look, with a form that does everything and one message.
func everyPage(c *crm, message string) (all []string) {
	c.t.Helper()
	for _, path := range []string{
		"", "/forms", "/forms/new", "/forms/f1", "/forms/f1/edit", "/forms/f1/connect", "/forms/f1/fields", "/forms/f1/spam", "/forms/f1/after", "/forms/f1/after/new",
		"/forms/f1/freebie", "/forms/f1/freebie/email", "/forms/f1/freebie/recipients", "/forms/f1/ready", "/forms/f1/submissions/" + message, "/twenty",
		"/search?q=zz", "/quarantine", "/rules", "/waitlists", "/waitlists/new", "/waitlists/w1", "/waitlists/w1/edit", "/waitlists/w1/broadcast",
		"/tokens", "/tokens/new", "/skills", "/users", "/users/new", "/account", "/backups", "/settings/usage",
	} {
		all = append(all, "/admin"+path)
	}
	for _, kind := range store.StepKinds {
		if !store.Single(kind) || kind == store.StepPage { // it saves people already
			all = append(all, "/admin/forms/f1/after/new/"+string(kind))
		}
	}
	steps, err := c.s.Steps("f1")
	if err != nil {
		c.t.Fatal(err)
	}
	for _, one := range steps {
		path := "/admin/forms/f1/after/" + one.ID
		if one.Waits { // its page is where it is turned on
			path += "/turn-on"
		}
		all = append(all, path)
	}
	return all
}
