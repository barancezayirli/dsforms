package main

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// A count of four digits or more, and no year.
var (
	bareCount = regexp.MustCompile(`^[1-9]\d{3,}$`)
	ofAYear   = regexp.MustCompile(`^20\d\d$`)
)

// bareCounts are the numbers from 1,000 on that a page says without a comma, also
// in a title, a label and a question.
func bareCounts(a answer) (found []string) {
	said := []string{a.words}
	for _, el := range a.elements {
		for _, at := range el.attrs {
			if at.name == "title" || at.name == "aria-label" || strings.HasPrefix(at.name, "data-confirm") {
				said = append(said, at.value)
			}
		}
	}
	for _, text := range said {
		words := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \n\t–#()", r) })
		for i, word := range words {
			if n := strings.TrimRight(word, ".,?!:"); bareCount.MatchString(n) && !ofAYear.MatchString(n) {
				found = append(found, strings.Join(words[max(0, i-2):min(len(words), i+3)], " "))
			}
		}
	}
	return found
}

func TestEveryPageWritesALargeCountWithAComma(t *testing.T) { // U3
	t.Parallel()
	const writeTo = "/admin/waitlists/w1/broadcast"
	filled := func(t *testing.T) (http.Handler, *store.Store) {
		r, s := testRouter(t)
		aForm(t, s, "f1", "Contact")
		aForm(t, s, "f2", "Quote")
		many(t, s, "f1", 1204)
		manyHeld(t, s, "f2", 1310)
		aWaitlist(t, s, "w1", "Launch", 1105)
		return r, s
	}
	t.Run("what is there", func(t *testing.T) {
		t.Parallel()
		r, s := filled(t)
		sentTo(t, s, "some", "We picked a date", 1500, 1150, 1230) // and those 1,230 are on the list too
		if _, err := s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 1003)
			INSERT INTO filter_rules (id, kind, type, value, hits) SELECT 'r' || n, 'block', 'domain', 'shop' || n || '.example', 4812 FROM i`); err != nil {
			t.Fatal(err)
		}
		v := admin(t, r)
		for _, tt := range []struct {
			path  string
			wants []string
		}{
			{"/admin", []string{"1,204", "1,310 submissions held in quarantine"}},
			{"/admin/forms", []string{"2 forms · 1,204 submissions", "1,204 unread", "held 1,310"}},
			{"/admin/forms/f1", []string{"1–25 of 1,204", "Total 1,204"}},
			{"/admin/forms/f1?page=49", []string{"1,201–1,204 of 1,204"}},
			{"/admin/forms/f1/edit", nil}, // only its question has a count
			{"/admin/quarantine", []string{"1,310 held", "of 1,310"}},
			{"/admin/rules", []string{"1,003 rules", "shop7.example domain 4,812"}},
			{"/admin/waitlists", []string{"1 waitlist · 2,335 signups"}},
			{"/admin/waitlists/w1?page=45", []string{"2,335 in all", "p1105@example.com #1,105"}},
			{"/admin/waitlists/w1/edit", []string{"Its 2,335 signups"}},
			{writeTo, []string{"Send to 2,335 people", "1,500 of 3,880 sent", "1,150 failed"}},
			{"/admin/waitlists/w1/broadcasts/some", []string{"Sent 1,500 of 3,880", "Waiting 1,230", "Failed 1,150", "and 1,050 more"}},
			{"/admin/backups", []string{"2 forms, 2,514 messages, 1 waitlist", "Unread 1,204"}},
			{"/admin/forms/f1/submissions/f1-1204", []string{"1,204 of 1,204"}}, // the last: it is read by this
		} {
			a := must(t, v.get(tt.path), 200)
			if bare := bareCounts(a); len(bare) > 0 {
				t.Errorf("U3 %s writes without a comma %q", tt.path, bare[:min(len(bare), 6)])
			}
			for _, want := range tt.wants {
				if !strings.Contains(a.words, want) {
					t.Errorf("U3 %s does not say %q: %.200q", tt.path, want, mainOf(a).words)
				}
			}
			// What a page sends back is read by the server, and has none.
			for _, el := range a.elements {
				if value := el.attr("value"); el.name == "input" && regexp.MustCompile(`^\d+,\d`).MatchString(value) {
					t.Errorf("U3 the field %q of %s has the value %q", el.attr("name"), tt.path, value)
				}
			}
		}
	})
	t.Run("what is asked, done and said", func(t *testing.T) {
		t.Parallel()
		r, _ := filled(t)
		v := admin(t, r)
		page := must(t, v.get(writeTo), 200)
		if title, _ := questionBefore(page, writeTo); title != "Send to 1,105 people?" {
			t.Errorf("U3 before it is sent it is asked %q", title)
		}
		a := must(t, sendsLetter(t, v, page, theLetter()), 302)
		if a = must(t, v.get(a.to), 200); len(bareCounts(a)) > 0 {
			t.Errorf("U3 after an email it says %q", bareCounts(a))
		}
		held := must(t, v.get("/admin/quarantine"), 200)
		if a := emptied(t, v, held); !strings.Contains(a.words, "1,310 submissions deleted.") {
			t.Errorf("U3 after emptying the quarantine it says %q", notices(a))
		}

		// A website and a spreadsheet read the number itself.
		joined := must(t, newVisitor(t, r).post("/w/w1", url.Values{"email": {"ada@example.com"}}), 302)
		if to, err := url.Parse(joined.to); err != nil || to.Query().Get("position") != "1106" {
			t.Errorf("U3 whoever joins is sent to %q, want the position 1106 in it", joined.to)
		}
		rows := strings.Split(must(t, v.get("/admin/waitlists/w1/export"), 200).body, "\n")
		if !slices.ContainsFunc(rows, func(row string) bool { return strings.HasPrefix(row, "1105,p1105@example.com,") }) {
			t.Errorf("U3 the export has no row of the position 1105: %.200q", rows)
		}
	})
}
