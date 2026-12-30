package main

import (
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// An update with what the version before the tags left (T56; TAG-AC18, TAG-R13, TAG-AC6). testdata/phase-4 has
// the tables of a data file as the program of phase 4 (c7f19286) made them; the main database of the service
// has the same ones since. What 1.3.0 left is in upgrade_*_test.go, whole_update_test.go and agent_rights_test.go.

//go:embed testdata/phase-4/install.sql
var installPhase4 string

//go:embed testdata/phase-4/organization.sql
var organizationPhase4 string

func TestAnUpdateFromBeforeTheTagsChangesNothing(t *testing.T) { // TAG-AC18, TAG-R13, TAG-AC6, TAG-R12
	t.Parallel()
	for where, tc := range map[string]struct {
		starts func(t *testing.T) *builds
		schema string
	}{
		"an install":  {func(t *testing.T) *builds { return buildsInFile(t, t.TempDir()+"/own.db") }, installPhase4},
		"the service": {buildsOnTheService, organizationPhase4},
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			b := tc.starts(t)
			// What a person had by then: a form with every kind of step, one of them off, and a freebie.
			b.form("f1")
			b.in(func(s *store.Store) {
				ids := ofSteps(t, s, "f1", "email "+knownMail, "webhook "+orders, "-slack "+knownSlack, "twenty ", "waitlist w1", "page "+knownPage)
				savesIn(t, s, ids[3], b.tw, twentyOverHTTPS)
				givesLink(t, s, "f1", gift, "Price list")
				held(t, s, "f1", "h1", time.Hour, map[string]string{"name": "Mara", "email": "mara@visitors.example", "message": "400 tea boxes"})
			})
			all := []string{"read", "write", "delete"}
			tokens := map[string]string{"everything": b.tokenThatMay(all, "Everything"), "one form": b.tokenThatMay(all[:2], "One form", "f1")}
			b.writes("f1", "name=Ada&email=ada@lind.example&message=Tea")
			b.in(func(s *store.Store) { // a step that is made in the same second counts as there
				if _, err := s.DB().Exec("UPDATE submissions SET created_at = datetime(created_at, '-1 minute') WHERE id = ?", b.messageBy("ada@lind.example")); err != nil {
					t.Fatal(err)
				}
			})
			const (
				everybody = "email 1, webhook 1, freebie 1, chat 0, Twenty 1 with 1 notes"
				nothing   = "email 0, webhook 0, freebie 0, chat 0, Twenty 0 with 0 notes"
			)
			is := func(when, address, want string) {
				t.Helper()
				if got := b.whatCame(address); got != want {
					t.Errorf("TAG-R13 %s, of %s went out\n%s\nwant\n%s", when, address, got, want)
				}
			}
			is("before the update", "ada@lind.example", everybody)
			// has is what is there, as whoever uses it could tell.
			has := func() string {
				t.Helper()
				var says []string
				b.in(func(s *store.Store) {
					says = append(says, flow(t, s, "f1"), flow(t, s, "known"), givenBy(t, s, "f1"))
					for _, query := range []string{
						"SELECT group_concat(id || is_held || read || spam_score || data, ';') FROM (SELECT * FROM submissions ORDER BY id)",
						"SELECT group_concat(submission_id || kind || state || tries || said, ';') FROM (SELECT * FROM runs ORDER BY submission_id, place)",
						"SELECT group_concat(email, ';') FROM waitlist_entries WHERE waitlist_id = 'w1'",
						"SELECT kind || address || (api_key <> '') || lost_why FROM connections",
					} {
						says = append(says, value(t, s.DB(), query))
					}
				})
				for _, name := range []string{"everything", "one form"} {
					says = append(says, name+": "+strings.Join(namesOf(b.offered(tokens[name])), " "))
				}
				return strings.Join(says, "\n")
			}
			was := has()
			for _, one := range []string{"-slack ", "waitlist w1", "page " + knownPage, gift, "h11", "ada@lind.example", "tag_submissions"} {
				if there := strings.Contains(was, one); there == (one == "tag_submissions") {
					t.Fatalf("before the update %q is there: %v, so this tests less than it says:\n%s", one, there, was)
				}
			}

			b.again(func(path string) { asBefore(t, path, tc.schema) })
			for start := range 2 {
				if start > 0 {
					b.again(func(string) {})
				}
				if now := has(); now != was {
					t.Errorf("TAG-AC18 after start %d there is\n%s\nwant\n%s", start+1, now, was)
				}
				list := b.v.theList("f1")
				list.saysNone(t, "TAG-R13 the list of the steps", waitsForYou, agentAdded, "Added by", lookAtIt)
				if tags := b.value("SELECT count(*) FROM tags") + " " + b.value("SELECT count(*) FROM steps WHERE waits = 1 OR only_tag <> ''"); tags != "0 0" {
					t.Errorf("TAG-R13 after start %d there are tags, and steps that wait or are for one: %s", start+1, tags)
				}
			}
			for name, token := range tokens {
				for _, tool := range append([]string{"tag_submissions", "list_tags"}, setsForms...) {
					args := map[string]any{"form_id": "f1", "submission_ids": []string{"h1"}, "tag": "Lead", "name": "New", "kind": "webhook", "to": orders, "type": "domain", "value": "x.example"}
					if said := b.with(t.Context(), token, tool, args); said.refused == "" {
						t.Errorf("TAG-AC6 the token %q of before uses %s: %.300s", name, tool, said.all)
					}
				}
			}

			// A tag on a message of before starts nothing, whatever step is made for it now.
			b.adds("f1", "webhook", knownHook, "Lead")
			b.does("tag_submissions", map[string]any{"submission_ids": []string{b.messageBy("ada@lind.example")}, "tag": "Lead"})
			is("tagged after the update", "ada@lind.example", everybody)
			// The held one is let in, and goes where it would have gone before. Its tag starts nothing.
			must(t, b.v.post(b.v.root+"/admin/quarantine/h1/restore", nil), http.StatusSeeOther)
			is("let in after the update", "mara@visitors.example", everybody)
			b.does("tag_submissions", map[string]any{"submission_ids": []string{"h1"}, "tag": "Lead"})
			is("let in and tagged after the update", "mara@visitors.example", everybody)
			// A new one goes where they went.
			if sent, _ := b.writes("f1", url.Values{"name": {"Kenji"}, "email": {"kenji@visitors.example"}, "message": {"Tea"}}.Encode()); sent.to != knownPage {
				t.Errorf("TAG-R13 a visitor lands on %q, want %q", sent.to, knownPage)
			}
			is("sent after the update", "kenji@visitors.example", everybody)
			is("never sent", "nobody@visitors.example", nothing)
			if n := b.times(knownHook); n != 0 {
				t.Errorf("E4 the step for the tag ran %d times for messages of before", n)
			}
			b.does("tag_submissions", map[string]any{"submission_ids": []string{b.messageBy("kenji@visitors.example")}, "tag": "lead"})
			if n := b.times(knownHook); n != 1 {
				t.Errorf("TAG-R3 the step for the tag ran %d times for a new message, want once", n)
			}
			people := strings.Split(b.value("SELECT group_concat(email) FROM (SELECT email FROM waitlist_entries WHERE waitlist_id = 'w1' ORDER BY email)"), ",")
			if want := []string{"ada@lind.example", "kenji@visitors.example", "mara@visitors.example"}; !slices.Equal(people, want) {
				t.Errorf("TAG-R13 on the waitlist are %q, want %q", people, want)
			}
			if left := b.value("SELECT coalesce(group_concat(kind || ' ' || state), '') FROM runs WHERE state <> 'done'"); left != "" {
				t.Errorf("TAG-AC18 these steps are not done: %s", fmt.Sprint(left))
			}
		})
	}
}
