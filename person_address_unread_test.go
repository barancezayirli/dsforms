package main

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
)

// The list of a form can't be read for a while (T50 of phase 5; TAG-R11, TAG-AC17, E20): whose address a
// message has is then not known, which is never the same as "nobody gave one". What is done for them waits,
// and is done once the list can be read. In each of these the address is in a field that only the list
// knows: one called "email" would be found without it.

// TestAStepWaitsForAListThatCanNotBeRead: whoever wrote is put on the waitlist once it can be read, and
// until then the message does not say that they gave no address.
func TestAStepWaitsForAListThatCanNotBeRead(t *testing.T) { // TAG-AC17, TAG-R11, ACT-AC21, E20
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		k := &thanks{}
		r, s := thanking(t, "", 1, k)
		aForm(t, s, "f1", "Quote request")
		ofSteps(t, s, "f1", "waitlist w1")
		accepts(t, s, "f1", oneOf(aField(atWork, fields.Email)))
		held(t, s, "f1", "m1", time.Hour, map[string]string{"name": "Ada Lind", atWork: "ada@work.example"})
		v := admin(t, r)
		do := func(one string) {
			t.Helper()
			if _, err := s.DB().Exec(one); err != nil {
				t.Fatal(err)
			}
		}
		says := func() string {
			t.Helper()
			page := happenedOn(mainOf(must(t, v.get("/admin/forms/f1/submissions/m1"), http.StatusOK)))
			return page.lineOf(t, "TAG-AC17", 1, 1).words
		}
		do("PRAGMA legacy_alter_table = ON; ALTER TABLE form_fields RENAME TO zz_away")
		must(t, v.post("/admin/quarantine/m1/restore", nil), http.StatusSeeOther) // the form gives nothing, so this asks for no address
		time.Sleep(time.Hour)
		if got := value(t, s.DB(), "SELECT state FROM runs WHERE submission_id = 'm1'"); got != "waits" || len(peopleOf(t, s, "w1")) > 0 {
			t.Errorf("TAG-R11 an hour in which the list can't be read later the step stands %q, with %q on the waitlist; want that it waits, and nobody", got, peopleOf(t, s, "w1"))
		}
		if words := says(); strings.Contains(words, noAddressThen) {
			t.Errorf("TAG-R11 the message says %q of somebody whose address nobody could look for", words)
		}
		do("ALTER TABLE zz_away RENAME TO form_fields")
		time.Sleep(time.Hour)
		if got := peopleOf(t, s, "w1"); !slices.Equal(got, []string{"1 ada@work.example Ada Lind"}) {
			t.Errorf("TAG-AC17 an hour after it can be read again there are %q on the waitlist, want Ada", got)
		}
		k.went(t, "TAG-AC17 once it can be read,", map[string]int{"ada@work.example": 1})
		if words := says(); !strings.Contains(words, numberOn(1)) {
			t.Errorf("TAG-AC17 once it can be read the message says %q, want %q", words, numberOn(1))
		}
	})
}

// TestNobodyLosesTheirFreebieToAListThatCanNotBeRead: a message whose address can't be looked for is not let
// in, on arrival or by "Not spam", since it would get nothing later. Once the list can be read it is, and
// has its email.
func TestNobodyLosesTheirFreebieToAListThatCanNotBeRead(t *testing.T) { // TAG-AC17, TAG-R11, ACT-R16, GRD-AC41, E20
	t.Parallel()
	const who = "ada@work.example"
	for way, tc := range map[string]struct {
		before     func(g *giving)
		comes      func(g *giving) answer
		breaks, is string              // the list can't be read, and can be again
		kept       string              // the messages there are, of which none is in the inbox
		didNot     func(a answer) bool // whoever asked is told, or led back to the message
		let        int
	}{
		"on arrival": {
			before: func(*giving) {},
			comes: func(g *giving) answer {
				g.visitors++
				_, a := fillsIn(t, g.r, 1000+g.visitors, "f1", chrome, url.Values{"name": {"Ada"}, atWork: {who}, "message": {"the price list, please"}}.Encode())
				return a
			},
			// The list is read once to judge the post, and is broken only then, within the write.
			breaks: "CREATE TRIGGER zz AFTER INSERT ON submissions BEGIN DELETE FROM form_fields; END",
			is:     "DROP TRIGGER zz", kept: "0",
			didNot: func(a answer) bool { return a.status >= http.StatusInternalServerError },
			let:    http.StatusFound,
		},
		"after \"Not spam\"": {
			before: func(g *giving) {
				held(t, g.s, "f1", "m1", time.Hour, map[string]string{"name": "Ada", atWork: who})
			},
			comes:  func(g *giving) answer { return g.v.post("/admin/quarantine/m1/restore", nil) },
			breaks: "PRAGMA legacy_alter_table = ON; ALTER TABLE form_fields RENAME TO zz_away",
			is:     "ALTER TABLE zz_away RENAME TO form_fields", kept: "1",
			didNot: func(a answer) bool { return a.to == "/admin/quarantine?sel=m1" },
			let:    http.StatusSeeOther,
		},
	} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			accepts(t, g.s, "f1", oneOf(aField(atWork, fields.Email)))
			tc.before(g)
			g.sql(tc.breaks)
			if a := tc.comes(g); !tc.didNot(a) {
				t.Errorf("TAG-R11 where the list can't be read, the answer is %d to %q: %q; want that it did not work", a.status, a.to, a.words)
			}
			all, in := value(t, g.s.DB(), "SELECT count(*) FROM submissions"), value(t, g.s.DB(), "SELECT count(*) FROM submissions WHERE is_held = 0")
			if all != tc.kept || in != "0" {
				t.Errorf("TAG-R11 where the list can't be read there are %s messages, %s in the inbox; want %s and none", all, in, tc.kept)
			}
			g.got("TAG-R11 where the list can't be read,", who, 0)

			g.sql(tc.is)
			must(t, tc.comes(g), tc.let)
			g.settled()
			g.got("TAG-AC17 once it can be read,", who, 1)
		})
	}
}
