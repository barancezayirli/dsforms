package main

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// What an agent is told of a call that did not do all that was asked (R1 to R5 of the check of phase 5). It does
// what an answer says, so a sentence that is wrong of one form costs a person what they wrote there.

const (
	madeBefore = "This form was made a moment ago under this name, and it is not as in this call. Somebody may have changed it since. Read it with get_form before you change anything."

	onNoWaitlist = "The form has no field for an email address, so nobody can be put on the waitlist until it has one."
	noEmailSent  = "The form has no field for an email address, so nobody is sent the email with the freebie."
	addOne       = "Add a field of the kind email."
	personAdds   = "A person can add one here: "
)

// TestAFormThatChangedSinceIsReadBeforeItIsChanged: the answer to create_form was lost, and by the time it is
// called again somebody changed the form. Whichever way the agent goes on from there, what they wrote stays.
func TestAFormThatChangedSinceIsReadBeforeItIsChanged(t *testing.T) { // R1 of the check of phase 5, TAG-R5, TAG-R7, E15
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		n := 0
		for who, changes := range map[string]func(form string){
			"the agent itself": func(form string) { b.does("change_form", map[string]any{"form_id": form, "title": "Ask Ada"}) },
			"a person": func(form string) {
				b.in(func(s *store.Store) {
					if err := s.SaveReady(form, "Ask Ada", "", "She writes back.", "light"); err != nil {
						t.Fatal(err)
					}
				})
			},
			"a person, of the fields": func(form string) {
				b.in(func(s *store.Store) { choose(t, s, form, usualTrap, needed("Ask Ada", fields.Text)) })
			},
		} {
			for _, wrote := range []bool{false, true} {
				n++
				where := fmt.Sprintf("R1 changed by %s, with a message %v:", who, wrote)
				call := aQuote(fmt.Sprintf("Quote request %d", n))
				made := b.does("create_form", call)
				form := made.at("form_id")
				if again := b.does("create_form", call); again.at("form_id") != form || strings.Contains(again.at("message"), "Somebody") {
					t.Errorf("%s before that the same call gives %.300s", where, again.all)
				}
				changes(form)
				if wrote {
					b.in(func(s *store.Store) { accepted(t, s, form, form+"-m", time.Hour, map[string]string{"name": "Ada"}) })
				}
				was := b.theirs(form)
				stays := func(after string) {
					t.Helper()
					if now := b.theirs(form); now != was {
						t.Fatalf("%s after %s the form is\n%s\nwant it as it was\n%s", where, after, now, was)
					}
				}
				for range 2 { // an agent that asks once more is told the same
					again := b.does("create_form", call)
					if again.at("form_id") != form || again.at("message") != madeBefore {
						t.Errorf("%s the same call gives %q of %q, want %q of %q", where, again.at("message"), again.at("form_id"), madeBefore, form)
					}
					stays("the same call")
				}
				// It reads the form, and what was written is there to be seen.
				if read := b.does("get_form", map[string]any{"form_id": form}); !strings.Contains(read.all, "Ask Ada") {
					t.Errorf("%s get_form does not show what was written: %.600s", where, read.all)
				}
				stays("get_form")
				if wrote { // and where it sends all of its call after all, it is stopped
					all := maps.Clone(call)
					delete(all, "name")
					all["form_id"] = form
					if said := b.asks("change_form", all); said.refused == "" {
						t.Errorf("%s all of the call is taken: %.300s", where, said.all)
					}
					stays("change_form with all of the call")
				}
			}
		}
	})
}

// TestAnAgentIsToldWhatAFormWithoutAnAddressCanNotDo, and what to do about it: one that never had a message the
// agent changes itself, and of any other it can't add such a field, so a person does.
func TestAnAgentIsToldWhatAFormWithoutAnAddressCanNotDo(t *testing.T) { // R2 of the check of phase 5, TAG-R5, E11, E20
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		all := maps.Clone(histories)
		all["no message"] = func(*testing.T, *store.Store, string) {}
		n := 0
		for has, comes := range all {
			n++
			form := b.form(fmt.Sprintf("f%d", n))
			b.in(func(s *store.Store) {
				choose(t, s, form, usualTrap, needed("vote", fields.Text))
				comes(t, s, form)
			})
			then := personAdds + b.open(form, "/fields")
			if has == "no message" {
				then = addOne
			}
			_, list := b.adds(form, "waitlist", "w1", "")
			free := b.does("set_freebie", map[string]any{"form_id": form, "link": gift, "subject": "Yours", "text": "Here it is."})
			for want, said := range map[string]toolSaid{onNoWaitlist + " " + then: list, noEmailSent + " " + then: free} {
				if got := said.at("message"); !strings.HasSuffix(got, " "+want) {
					t.Errorf("R2 %s, %s says\n%q, want at its end\n%q", has, said.what, got, want)
				}
			}
			if has == "no message" { // the advice is one that it can follow
				b.does("change_form", map[string]any{"form_id": form, "fields": []map[string]any{field("vote", "text", true), field("Work email", "email", true)}})
				if again := b.does("add_action", map[string]any{"form_id": form, "kind": "waitlist", "to": "w1"}).at("message"); strings.Contains(again, "no field") {
					t.Errorf("R2 with the field added it still says %q", again)
				}
			}
		}
	})
}

// TestAFormWithAnAddressIsNeverSaidToReachNobody, whatever the field is called.
func TestAFormWithAnAddressIsNeverSaidToReachNobody(t *testing.T) { // R5 of the check of phase 5, TAG-AC17, E20
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		for what, list := range map[string][]map[string]any{
			"Work email alone":       {field("Work email", "email", true)},
			"one that may be empty":  {field("vote", "text", true), field("Work email", "email", false)},
			"two of the kind":        {field("Work email", "email", true), field("home", "email", false)},
			"email, a line of text":  {field("email", "text", true)},
			"no list, so any fields": nil,
		} {
			args := map[string]any{"name": "R5 " + what}
			if list != nil {
				args["fields"] = list
			}
			form := b.does("create_form", args).at("form_id")
			_, on := b.adds(form, "waitlist", "w1", "")
			for _, said := range []toolSaid{on, b.does("set_freebie", map[string]any{"form_id": form, "link": gift, "subject": "Yours", "text": "Here it is."})} {
				if strings.Contains(said.at("message"), "no field") || strings.Contains(said.at("message"), "nobody") {
					t.Errorf("R5 %s, %s says %q", what, said.what, said.at("message"))
				}
			}
		}
	})
}

// TestAnEmptyListAsksForNothing: a call with one is the same call without it, in what it says and in what it does.
func TestAnEmptyListAsksForNothing(t *testing.T) { // R3 of the check of phase 5, TAG-R5, E11
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		n := 0
		// both asks once with an empty list and once without one, each of a form of its own.
		both := func(where, tool string, args map[string]any, forms func(id string)) (said toolSaid) {
			t.Helper()
			var got [2]string
			for i := range got {
				n++
				form := fmt.Sprintf("zz-form-%d", n) // no part of a random id, since it is taken out of the answers
				with := maps.Clone(args)
				if i == 0 {
					with["fields"] = []map[string]any{}
				}
				if tool == "create_form" {
					with["name"] = form
				} else {
					b.form(form)
					forms(form)
					with["form_id"] = form
				}
				now := b.asks(tool, with)
				if tool == "create_form" {
					form = b.value("SELECT coalesce((SELECT id FROM forms WHERE name = ?), 'none')", form)
				}
				_, is, _ := strings.Cut(b.theirs(form), "|") // without its name
				if got[i] = strings.ReplaceAll(now.at("message")+now.refused, form, "FORM") + "\n" + is; i == 0 {
					said = now
				}
			}
			if got[0] != got[1] {
				t.Errorf("R3 %s, %s of %v and an empty list:\n%s\nwant as without the list\n%s", where, tool, args, got[0], got[1])
			}
			return said
		}
		for _, args := range []map[string]any{{}, {"title": "Ask us"}, {"only_these_fields": false}} {
			if said := both("a new form", "create_form", args, nil); said.refused != "" || dropsOthers.MatchString(said.at("message")) {
				t.Errorf("R3 a new form of %v and an empty list says %.300s", args, said.all)
			}
		}
		if said := both("a new form", "create_form", map[string]any{"only_these_fields": true}, nil); !strings.Contains(said.refused, whyNoRows) {
			t.Errorf("R3 a new form of these fields alone, and none, says %.300s", said.all)
		}
		for where, is := range formsAsTheyAre {
			for _, args := range []map[string]any{{}, {"button": "Go"}, {"only_these_fields": true}, {"only_these_fields": false}, {"button": "Go", "trap": "zz_trap"}} {
				said := both(where, "change_form", args, func(id string) { b.in(func(s *store.Store) { is(t, s, id) }) })
				if args["only_these_fields"] == nil && (strings.Contains(said.refused, whyNoRows) || dropsOthers.MatchString(said.at("message"))) {
					t.Errorf("R3 %s: an empty list of %v says %.300s", where, args, said.all)
				}
				if where == "a new one" && args["only_these_fields"] == true && !strings.Contains(said.refused, whyNoRows) {
					t.Errorf("R3 %s: these fields alone, and none, says %.300s", where, said.all)
				}
			}
		}
	})
}
