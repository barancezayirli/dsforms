package main

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
)

// What the page about data promises of whoever signed up for a waitlist (T71 of phase 6, LCH-R3): where they are found, and that
// whoever is removed goes from the record of the emails too. What the database keeps is in internal/store/removed_person_test.go.

var cellOfARow = regexp.MustCompile(`(?s)<td[^>]*>.*?</td>`)

// TestTheRecordOfAnEmailNamesNobodyWhoWasRemoved: its numbers stay, and in the place of the person stands that they were removed.
func TestTheRecordOfAnEmailNamesNobodyWhoWasRemoved(t *testing.T) { // LCH-R3
	t.Parallel()
	refuses := &postbox.Box{Answer: func(m postbox.Mail) string {
		if who := strings.Join(m.To, " "); who != "p3@example.com" {
			return "550 5.1.1 <" + strings.ToUpper(who) + ">: no such user"
		}
		return ""
	}}
	l := lettersAt(t, site, 3, refuses)
	l.writesToAll("News")
	sendsAll(t, l.worker(1).RunOnce)
	l.settled()
	const at = "/admin/waitlists/w1/broadcasts/b-News"
	v := admin(t, l.r)
	before := must(t, v.get(at), http.StatusOK)
	before.saysAll(t, "GRD-AC27", "p1@example.com", "P1@EXAMPLE.COM", "p2@example.com")

	rows := func(a answer) int { return strings.Count(mainOf(a).body, "<tr>") }
	for n, who := range []string{"p1", "p3", "p2"} {
		ownerRemoves(t, v, l.s, who+"@example.com")
		a := must(t, v.get(at), http.StatusOK)
		if got, was := readSent(t, a), readSent(t, before); got["sent"] != was["sent"] || got["all"] != was["all"] || got["failed"] != was["failed"] || got["waiting"] != was["waiting"] {
			t.Errorf("LCH-R3 with %s removed the page says %v, want the numbers as they were: %v", who, got, was)
		}
		if strings.Contains(strings.ToLower(a.body), who+"@example.com") {
			t.Errorf("LCH-R3 the page still names %s, who was removed", who)
		}
		if n == 0 {
			a.saysAll(t, "LCH-R3 of who is still on the list", "p2@example.com", "P2@EXAMPLE.COM")
		}
		if got, was := rows(a), rows(before); got != was {
			t.Errorf("LCH-R3 with %s removed the page lists %d people, want %d", who, got, was)
		}
		a.saysAll(t, "LCH-R3 in the place of who was removed", ownerRemoved)
		for _, cell := range cellOfARow.FindAllString(mainOf(a).body, -1) {
			if _, words := readHTML(cell); strings.TrimSpace(words) == "" {
				t.Errorf("LCH-R3 with %s removed the page has a cell with nothing in it: %q", who, cell)
			}
		}
	}
}

// TestTheSearchFindsMessagesAndAListItsPeople: whoever is asked for what is kept of somebody has to look in the inbox, in the
// quarantine and in the lists.
func TestTheSearchFindsMessagesAndAListItsPeople(t *testing.T) { // LCH-R3, GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Quote request")
	accepted(t, s, "f1", "m1", time.Hour, map[string]string{"email": "lena@people.example", "message": "Boxes for tea"})
	aWaitlist(t, s, "w1", "Workshop places", 0)
	visitor := newVisitor(t, r)
	for _, who := range []string{"lena@people.example", "omar@people.example"} {
		must(t, visitor.post("/w/w1", map[string][]string{"email": {who}}), http.StatusFound)
	}
	v := admin(t, r)
	if got := hits(must(t, v.get("/admin/search?q=lena%40people.example"), http.StatusOK)); len(got) != 1 || got[0] != "m1" {
		t.Errorf("LCH-R3 the search for somebody who wrote and signed up finds %q, want the message alone", got)
	}
	if got := hits(must(t, v.get("/admin/search?q=omar%40people.example"), http.StatusOK)); len(got) != 0 {
		t.Errorf("LCH-R3 the search for somebody who only signed up finds %q, want nothing", got)
	}
	held(t, s, "f1", "h1", time.Hour, map[string]string{"email": "cleo@people.example", "message": "Boxes for tea"})
	held(t, s, "f1", "h2", 2*time.Hour, map[string]string{"email": "lena@people.example", "message": "Boxes for tea"})
	for query, want := range map[string][]string{"cleo%40people.example": nil, "lena%40people.example": {"m1"}, "boxes": {"m1"}} {
		if got := hits(must(t, v.get("/admin/search?q="+query), http.StatusOK)); !slices.Equal(got, want) {
			t.Errorf("LCH-R3 with two held messages the search for %s finds %q, want %q: held ones are not in the inbox", query, got, want)
		}
	}
	if got, _ := heldRows(must(t, v.get("/admin/quarantine"), http.StatusOK)); !slices.Equal(got, []string{"h1", "h2"}) {
		t.Errorf("LCH-R3 the page of what is held has %q, want both", got)
	}
	mainOf(must(t, v.get("/admin/waitlists/w1"), http.StatusOK)).saysAll(t, "LCH-R3 the waitlist", "lena@people.example", "omar@people.example")
}
