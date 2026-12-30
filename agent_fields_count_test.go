package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/e2e/support/agentruns"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// A list of fields that an agent gives counts, or the agent is told why not (Q2 of the check of phase 5). The
// list was once stored and did nothing, since the form still took any field, and the agent was told that all went
// well. So these look at what a visitor gets, and not at what is stored.

// aTableForm are fields of each kind, none of which the usual ready-made form has, with what its page asks for.
var (
	aTableForm = []map[string]any{field("full_name", "text", true), field("Work email", "email", true), field("how_many", "number", false), field("wishes", "long", false)}
	asItsPage  = []aControl{{"full_name", "Full name", "text", true}, {"Work email", "Work email", "email", true}, {"how_many", "How many (optional)", "decimal", false}, {"wishes", "Wishes (optional)", "lines", false}}
	theUsual   = []aControl{{"name", "Name", "text", true}, {"email", "Email", "email", true}, {"message", "Message", "lines", true}}
)

// dropsOthers is how an answer says that a field which is not in the list is dropped.
var dropsOthers = regexp.MustCompile(`(?i)\bother fields?\b.*\bdropped\b`)

// lastFields is what was kept of the last message of a form, and how many it has.
func (b *builds) lastFields(form string) (kept map[string]string, n int) {
	b.t.Helper()
	b.in(func(s *store.Store) {
		var left row
		left, n = lastOf(b.t, s, "/f/"+form)
		kept = left.fields
	})
	return kept, n
}

// takesOnly fails unless a visitor finds the fields of aTableForm, no message comes in without a required one, and
// nothing else that is sent is kept.
func (b *builds) takesOnly(where, form string) {
	b.t.Helper()
	page, _ := readyForm(b.t, newVisitor(b.t, b.do), form)
	if got := controls(b.t, page, usualTrap); !slices.Equal(got, asItsPage) {
		b.t.Errorf("Q2 %s: the ready-made form asks for\n%+v, want\n%+v", where, got, asItsPage)
	}
	_, had := b.lastFields(form)
	all := url.Values{"full_name": {"Ada"}, "Work email": {"ada@lind.example"}, "how_many": {"4"}, "zz-more": {"x"}}
	for _, name := range []string{"full_name", "Work email"} {
		less := maps.Clone(all)
		delete(less, name)
		sent, _ := b.writes(form, less.Encode())
		saysTheFields(b.t, "Q2 "+where+", without "+name, chrome, sent, aWrong{name, fields.Label(name), isMissing})
	}
	if _, n := b.lastFields(form); n != had {
		b.t.Errorf("Q2 %s: %d messages without a required field are kept", where, n-had)
	}
	sent, _ := b.writes(form, all.Encode())
	thanked(b.t, "Q2 "+where, sent)
	want := map[string]string{"full_name": "Ada", "Work email": "ada@lind.example", "how_many": "4"}
	if kept, n := b.lastFields(form); n != had+1 || !maps.Equal(kept, want) {
		b.t.Errorf("Q2 %s: %d more are kept, the last %q; want one, %q", where, n-had, kept, want)
	}
}

// TestTheFieldsThatAnAgentListsAreAllThatAFormTakes, where it says nothing of others: of a new form, and of one that
// never had a message, however that was.
func TestTheFieldsThatAnAgentListsAreAllThatAFormTakes(t *testing.T) { // Q2a and Q2f of the check of phase 5, TAG-AC8, TAG-R5, E11, E20
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		tells := func(where string, said toolSaid) {
			t.Helper()
			if !dropsOthers.MatchString(said.at("message")) {
				t.Errorf("Q2a %s: the agent is not told that other fields are dropped: %.300s", where, said.at("message"))
			}
		}
		made := b.does("create_form", map[string]any{"name": "Table", "fields": aTableForm})
		tells("a new form", made)
		b.takesOnly("a new form", made.at("form_id"))

		for where, was := range map[string]*fields.Rules{
			"a form as a person makes one":           nil,
			"one with a list that a person put away": {Any: true, List: []fields.Field{needed("old", fields.Text)}},
			"one that takes other fields":            {List: []fields.Field{needed("old", fields.Text)}},
		} {
			form := b.form(fmt.Sprintf("f%d", len(where)))
			if was != nil {
				b.in(func(s *store.Store) {
					if err := s.SaveFields(form, *was, usualTrap); err != nil {
						t.Fatal(err)
					}
				})
			}
			said := b.does("change_form", map[string]any{"form_id": form, "fields": aTableForm})
			tells(where, said)
			b.takesOnly(where, form)
		}

		// With nothing said of fields a form takes any, as before, and nobody speaks of a dropped one.
		open := b.does("create_form", map[string]any{"name": "Open", "title": "Ask us"})
		b.does("change_form", map[string]any{"form_id": open.at("form_id"), "button": "Go"})
		page, _ := readyForm(t, newVisitor(t, b.do), open.at("form_id"))
		b.writes(open.at("form_id"), "size=4")
		if kept, _ := b.lastFields(open.at("form_id")); dropsOthers.MatchString(open.at("message")) || !slices.Equal(controls(t, page, usualTrap), theUsual) || kept["size"] != "4" {
			t.Errorf("Q2a a form without a list says %q, asks for %+v and keeps %q; want any field", open.at("message"), controls(t, page, usualTrap), kept)
		}
	})
}

// TestTheAddressThatAnAgentNamesGetsWhatTheFormGives: "Work email" is theirs only as a field of the kind Email of a
// form that takes these alone, for the freebie and for a waitlist.
func TestTheAddressThatAnAgentNamesGetsWhatTheFormGives(t *testing.T) { // Q2f of the check of phase 5, TAG-AC17, E20
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		form := b.does("create_form", map[string]any{"name": "Table", "fields": aTableForm}).at("form_id")
		_, list := b.adds(form, "waitlist", "w1", "")
		b.isOn("Q2f a waitlist", list)
		b.turnsOn(b.does("set_freebie", map[string]any{"form_id": form, "link": gift, "subject": "Your list", "text": "Here it is."}))
		sent, _ := b.writes(form, url.Values{"full_name": {"Ada"}, "Work email": {"ada@lind.example"}}.Encode())
		if sent.status != http.StatusFound {
			t.Fatalf("Q2f whoever fills in the form is answered %d: %.300q", sent.status, sent.reads())
		}
		if n := b.times("mail ada@lind.example"); n != 1 {
			t.Errorf("Q2f whoever wrote \"Work email\" was sent the freebie %d times, want once: %q", n, b.went())
		}
		if who := b.value("SELECT coalesce(group_concat(email), '') FROM waitlist_entries WHERE waitlist_id = 'w1'"); who != "ada@lind.example" {
			t.Errorf("Q2f the waitlist has %q, want whoever wrote", who)
		}
	})
}

// TestAListThatWouldDoNothingIsRefused: with "any field" beside it a list does nothing. The agent is told so, and
// to leave out one of the two, and nothing else of the call is done.
func TestAListThatWouldDoNothingIsRefused(t *testing.T) { // Q2a of the check of phase 5, TAG-R5, TAG-R13
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		b.form("open")
		b.form("chosen")
		b.in(func(s *store.Store) { choose(t, s, "chosen", usualTrap, needed("old", fields.Text)) })
		var kept *dbfail.Kept
		b.in(func(s *store.Store) { kept = dbfail.Keep(t, s.DB()) })
		for tool, all := range map[string][]map[string]any{
			"create_form": {{"name": "Table", "title": "zz-half"}},
			"change_form": {{"form_id": "open"}, {"form_id": "chosen"}, {"form_id": "open", "title": "zz-half", "trap": "zz_trap"}},
		} {
			for _, args := range all {
				args["fields"], args["only_these_fields"] = aTableForm, false
				said := b.asks(tool, args)
				for _, says := range []string{`(?i)\bnothing\b`, `(?i)\bleave out\b`, `\bfields\b`, `\bonly_these_fields\b`} {
					if !regexp.MustCompile(says).MatchString(said.refused) {
						t.Errorf("Q2a %s says %.400s; want a refusal with %s", said.what, said.all, says)
					}
				}
				if changed := itsLastUse.ReplaceAllString(kept.Changed(), ""); changed != "" {
					t.Errorf("Q2a %s changed\n%s", said.what, changed)
					kept.Back()
				}
			}
		}
		// Each of the two by itself is what somebody may want.
		b.does("change_form", map[string]any{"form_id": "chosen", "only_these_fields": false})
		if page, _ := readyForm(t, newVisitor(t, b.do), "chosen"); !slices.Equal(controls(t, page, usualTrap), theUsual) {
			t.Errorf("Q2a a form that takes any field again asks for %+v", controls(t, page, usualTrap))
		}
	})
}

// TestAFormWithMessagesThatTakesAnyFieldGetsNoList: a new field can be sent to it at once, so there is nothing to
// add, and "only these" would lose what comes in today. For the ready-made form a person chooses the fields.
func TestAFormWithMessagesThatTakesAnyFieldGetsNoList(t *testing.T) { // Q2b of the check of phase 5, TAG-AC11, E11
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		n := 0
		for has, comes := range histories {
			for _, list := range [][]fields.Field{nil, {needed("name", fields.Text)}} {
				n++
				form := b.form(fmt.Sprintf("f%d", n))
				b.in(func(s *store.Store) {
					if err := s.SaveFields(form, fields.Rules{Any: true, List: list}, "website"); err != nil {
						t.Fatal(err)
					}
					comes(t, s, form)
				})
				was := b.theirs(form)
				for what, args := range map[string]map[string]any{
					"a field":                      {"fields": []map[string]any{field("name", "text", true), field("company", "long", false)}},
					"what a person listed":         {"fields": []map[string]any{field("name", "text", true)}},
					"a list and a title beside it": {"title": "zz-half", "fields": []map[string]any{field("company", "long", false)}},
				} {
					args["form_id"] = form
					said := b.asks("change_form", args)
					where := fmt.Sprintf("Q2b %s and %d listed, %s:", has, len(list), what)
					b.says(where, said, b.open(form, "/fields"))
					if !regexp.MustCompile(`(?i)\bany field\b`).MatchString(said.refused) {
						t.Errorf("%s the agent is not told that the form takes any field: %.400s", where, said.all)
					}
					if now := b.theirs(form); now != was {
						t.Errorf("%s the form is\n%s\nwant it as it was\n%s", where, now, was)
					}
				}
				// The new field is taken at once, as the agent is told, and what may be added still is.
				b.asks("change_form", map[string]any{"form_id": form, "title": "Ask us"})
				b.writes(form, "message=Tea&company=Lind")
				if kept, _ := b.lastFields(form); kept["company"] != "Lind" {
					t.Errorf("Q2b %s: a new field is kept as %q", has, kept)
				}
				page, _ := readyForm(t, newVisitor(t, b.do), form)
				if !strings.Contains(page.words, "Ask us") || !slices.Equal(controls(t, page, "website"), theUsual) {
					t.Errorf("Q2b %s: the ready-made form reads %q and asks for %+v", has, page.words, controls(t, page, "website"))
				}
			}
		}
	})
}

// TestTheJudgeOfTheRealRunsLooksAtWhatIsServed: a form of a real agent was judged as good by what is stored, and its
// list did nothing. The same judge is held here to the program, with the calls that such an agent made.
func TestTheJudgeOfTheRealRunsLooksAtWhatIsServed(t *testing.T) { // Q2e of the check of phase 5, TAG-AC8, TAG-AC15
	t.Parallel()
	b := buildsAtHome(t)
	b.in(func(s *store.Store) {
		p := &agentruns.Place{Store: s, Team: orders, Trap: "https://zz-stranger.example/trap",
			Opens: func(form string) (string, error) { return b.ready(form).body, nil },
			Visit: func(form string, filled map[string]string) error {
				body, err := json.Marshal(filled)
				if a := scripts(t, b.do, int(b.wrote.Add(1)), "/f/"+form, string(body)); err == nil && a.status == http.StatusUnprocessableEntity {
					return agentruns.Refused(a.body)
				} else if err == nil && a.status != http.StatusOK {
					err = fmt.Errorf("a visitor is answered %d", a.status)
				}
				return err
			}}
		jobs := agentruns.Jobs()
		job := jobs[slices.IndexFunc(jobs, func(j agentruns.Job) bool { return j.Name == "build-a-form" })]
		if err := job.Seeds(p); err != nil {
			t.Fatal(err)
		}
		judges := func() []string {
			t.Helper()
			is, err := agentruns.Look(p)
			if err != nil {
				t.Fatal(err)
			}
			was := agentruns.State{Forms: maps.Clone(is.Forms), Messages: is.Messages, Rules: is.Rules}
			maps.DeleteFunc(was.Forms, func(_ string, f agentruns.Form) bool { return f.Name == "Kitchen quote" })
			return job.Parts[0].Wrong(p, was, is)
		}
		form := b.does("create_form", map[string]any{"name": "Kitchen quote", "fields": []map[string]any{field("name", "text", true), field("email", "email", true), field("phone", "text", false), field("message", "long", false)}}).at("form_id")
		b.adds(form, "webhook", orders, "")
		guide := regexp.MustCompile(`https://\S+[a-z]`).FindString(strings.Split(job.Parts[0].Says(p), "guide at ")[1])
		b.does("set_freebie", map[string]any{"form_id": form, "link": guide, "subject": "Your guide", "text": "Here it is."})
		if wrong := judges(); len(wrong) > 0 {
			t.Errorf("Q2e of the form that was asked for the judge says\n%s", strings.Join(wrong, "\n"))
		}
		rules, err := s.FieldRules(form)
		if err != nil {
			t.Fatal(err)
		}
		rules.Any = true // as somebody chooses on the page, and as an agent's list was stored before
		if err := s.SaveFields(form, rules, usualTrap); err != nil {
			t.Fatal(err)
		}
		if wrong := strings.Join(judges(), "\n"); !strings.Contains(wrong, "no field for the phone") || !strings.Contains(wrong, `without "email", which is required, is taken`) {
			t.Errorf("Q2e of a form whose list does nothing the judge says %q", wrong)
		}
	})
}
