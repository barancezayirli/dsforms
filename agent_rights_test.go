package main

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// The permissions to tag and to set up (T53 of phase 5; tags-and-agents.md R4): what was given before
// they were there has neither, and whoever gives access now ticks them by hand.

// toolsBefore are the tools that there were, by the permission that opened them.
var toolsBefore = map[string][]string{
	"read":   {"get_stats", "get_submission", "list_filter_rules", "list_forms", "list_quarantine", "list_submissions", "search_submissions"},
	"write":  {"add_block_rule", "mark_all_read", "mark_read", "mark_spam"},
	"delete": {"delete_quarantined", "delete_submission", "empty_quarantine"},
}

// openedBy are the tools of a token from before with these permissions, for every form or for some.
func openedBy(scopes string, bound bool) (names []string) {
	for _, one := range strings.Fields(scopes) {
		names = append(names, toolsBefore[one]...)
	}
	if bound {
		names = slices.DeleteFunc(names, func(name string) bool { return name == "list_filter_rules" || name == "add_block_rule" })
	}
	slices.Sort(names)
	return names
}

// TestWhatWasGivenBeforeHasWhatItHad: the tokens and apps of an install of before, as they are and
// once they are renewed, also by an app that asks for more as it renews.
func TestWhatWasGivenBeforeHasWhatItHad(t *testing.T) { // TAG-AC6, TAG-R4
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	do := through(r)
	message := old.ID["careers message"]
	has := func(whose, token, scopes string, bound bool) {
		t.Helper()
		if got, want := namesOf(toolsOf(t, r, token)), openedBy(scopes, bound); !slices.Equal(got, want) {
			t.Errorf("TAG-AC6 %s has the tools\n%q\nwant\n%q", whose, got, want)
		}
		refusesTool(t, do, token, "tag_submissions", map[string]any{"submission_ids": []string{message}, "tag": "Lead"})
		refusesTool(t, do, token, "list_tags", map[string]any{"form_id": old.ID["careers"]})
	}
	for name, one := range map[string]struct {
		scopes string
		bound  bool
	}{"reads": {"read", false}, "careers alone": {"read write", true}, "two forms": {"read", true}, "everything": {"read write delete", false}} {
		has("the token "+name, old.Token[name], one.scopes, one.bound)
	}
	for name, one := range map[string]struct {
		scopes string
		bound  bool
	}{"assistant": {"read write", true}, "helper": {"read", false}} {
		app := old.App[name]
		has("the app "+name, app.Access, one.scopes, one.bound)
		refresh := app.Refresh
		for time, asks := range []string{"", one.scopes + " tag setup"} {
			form := url.Values{"grant_type": {"refresh_token"}, "client_id": {app.ClientID}, "refresh_token": {refresh}}
			if asks != "" {
				form.Set("scope", asks)
			}
			status, got := getsKeys(t, do, form)
			if status != http.StatusOK || got.Scope != one.scopes {
				t.Fatalf("TAG-AC6 the app %s renews, time %d, and is answered %d with %q, want %q", name, time+1, status, got.Scope, one.scopes)
			}
			has("the app "+name+", renewed,", got.Access, one.scopes, one.bound)
			refresh = got.Refresh
		}
	}
	if tags := value(t, s.DB(), "SELECT count(*) FROM tags"); tags != "0" {
		t.Errorf("TAG-AC6 %s tags were put by those who may not", tags)
	}
}

// TestOnTheServiceWhatWasGivenBeforeHasWhatItHad, whatever the role of its person is.
func TestOnTheServiceWhatWasGivenBeforeHasWhatItHad(t *testing.T) { // TAG-AC6, TAG-R4
	t.Parallel()
	const all = "read write delete"
	h := theService(t, withApps)
	h.becomes(h.mia, h.acme, roles.Admin)
	raw, _, err := h.main.For(h.acme).CreateAPIToken(h.mia.ID, "Script", strings.Fields(all), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	app, given := h.connected(h.mia, h.acme, strings.Fields(all)...)
	has := func(whose, token, scopes string) {
		t.Helper()
		if got, want := namesOf(toolsOf(t, h, token)), openedBy(scopes, false); !slices.Equal(got, want) {
			t.Errorf("TAG-AC6 %s has the tools\n%q\nwant\n%q", whose, got, want)
		}
		for tool, args := range map[string]map[string]any{"tag_submissions": {"submission_ids": []string{"zz-acme-1"}, "tag": "Lead"}, "list_tags": {"form_id": "zz-acme-f"}} {
			if said := h.asks(token, tool, args); !strings.Contains(said, `"refused"`) {
				t.Errorf("TAG-AC6 %s asks for %s and is answered %.300s", whose, tool, said)
			}
		}
	}
	has("the token of an admin", raw, all)
	has("the app of an admin", given.Access, all)
	renewed := app.renews(given.Refresh)
	has("the app of an admin, renewed,", renewed.Access, all)
	h.becomes(h.mia, h.acme, roles.Member)
	member := slices.DeleteFunc(openedBy("read write", false), func(name string) bool { return theirTools[name] })
	for whose, token := range map[string]string{"token": raw, "app": renewed.Access} {
		if got := namesOf(toolsOf(t, h, token)); !slices.Equal(got, member) {
			t.Errorf("TAG-AC6 made a member, her %s has the tools\n%q\nwant\n%q", whose, got, member)
		}
	}
	h.in(h.acme, func(s *store.Store) {
		if tags := value(t, s.DB(), "SELECT count(*) FROM tags"); tags != "0" {
			t.Errorf("TAG-AC6 %s tags were put by those who may not", tags)
		}
	})
}

// rightsOn are the permissions that a page offers, in their order, and which are ticked.
func rightsOn(a answer) (all []string) {
	for _, el := range a.elements {
		if el.name != "input" || el.attr("name") != "scopes" {
			continue
		}
		is := el.attr("value")
		if el.has("checked") {
			is += ", ticked"
		}
		all = append(all, is)
	}
	return all
}

// TestTheNewPermissionsAreOfferedUnticked: after the three of before, with the words of the drawing,
// for a token and for an app, also for one that asks for exactly these.
func TestTheNewPermissionsAreOfferedUnticked(t *testing.T) { // TAG-AC6, settings.newtoken, settings.approve
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	aForm(t, s, "f1", "Quote request")
	v := admin(t, r)
	asks := askForAccess(t, v)
	for what, path := range map[string]string{"a new token": newToken, "an app that asks for nothing": asks, "an app that asks for them alone": asks + "&scope=tag+setup",
		"an app that asks for all": asks + "&scope=setup+tag+delete+write+read"} {
		a := must(t, v.get(path), http.StatusOK)
		if got, want := rightsOn(a), []string{"read, ticked", "write", "delete", "tag", "setup"}; !slices.Equal(got, want) {
			t.Errorf("TAG-AC6 %s is offered %q, want %q", what, got, want)
		}
		at := 0
		for _, says := range []string{"Delete", "Tag Add and remove tags. An action can start from a tag.", "Set up forms Create and edit forms, their actions and freebies."} {
			next := strings.Index(a.reads()[at:], says)
			if next < 0 {
				t.Errorf("settings.newtoken %s: the page does not say %q after what stands before it: %.900s", what, says, a.reads())
				break
			}
			at += next + len(says)
		}
	}
	for scope, says := range map[string]string{"tag+setup": "asked for Tag, Set up forms. Only Read is ticked to start;",
		"read+write+delete+tag+setup": "asked for Read, Write, Delete, Tag, Set up forms. Only Read is ticked to start;", "setup+zz-none+read": "asked for Set up forms, Read. Only"} {
		if a := must(t, v.get(asks+"&scope="+scope), http.StatusOK); !strings.Contains(a.reads(), says) {
			t.Errorf("TAG-AC6 an app asks for %s, and the page does not say %q: %.900s", scope, says, a.reads())
		}
	}
}

// TestAnAppAsksForThePermissionsByTheirNames, those of the boxes below, and for the same ones in another
// organization: what it asked for comes back with the form.
func TestAnAppAsksForThePermissionsByTheirNames(t *testing.T) { // R7 of the end of phase 5, settings.approve, ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
	a.question = strings.Replace(a.question, "scope=read+write+delete", "scope=read+tag+setup", 1)
	page := mia.askedBy(a)
	const asks = "Assistant asked for Read, Tag, Set up forms. Only Read is ticked to start;"
	page.saysAll(t, "R7 of the first organization", asks)
	other := mia.shows(page, h.nameOf(h.box))
	other.saysAll(t, "R7 of the other one", asks)
	mia.shows(other, h.nameOf(h.acme)).saysAll(t, "R7 of the first one again", asks)
}

// TestATokenHasThePermissionsThatWereTicked, and the list of tokens says which these are.
func TestATokenHasThePermissionsThatWereTicked(t *testing.T) { // TAG-R4, settings.tokens
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	for name, scopes := range map[string][]string{"Sorter": {"read", "tag"}, "Builder": {"setup"}, "All": {"read", "write", "delete", "tag", "setup"}} {
		form := filled(t, must(t, v.get(newToken), http.StatusOK), addToken)
		form.Set("name", name)
		form["scopes"] = scopes
		raw := onlyToken(t, said(t, v, v.post(addToken, form)))
		want := openedBy(strings.Join(scopes, " "), false)
		if slices.Contains(scopes, "tag") {
			want = append(want, "list_tags", "tag_submissions")
			slices.Sort(want)
		}
		if slices.Contains(scopes, "setup") {
			want = append(want, setsForms...)
			if !slices.Contains(scopes, "read") { // it answers with messages
				want = slices.DeleteFunc(want, func(name string) bool { return name == "try_block_rule" })
			}
			slices.Sort(want)
		}
		if got := namesOf(toolsOf(t, r, raw)); !slices.Equal(got, want) {
			t.Errorf("TAG-R4 a token that may %q has the tools\n%q\nwant\n%q", scopes, got, want)
		}
	}
	a := must(t, v.get(addToken), http.StatusOK)
	for name, says := range map[string]string{"Sorter": "Sorter read, tag All", "Builder": "Builder setup All", "All": "All read, write, delete, tag, setup All"} {
		if row := rowWith(t, a, name); !strings.HasPrefix(row.reads(), says) {
			t.Errorf("settings.tokens the row of %s says %q, want %q", name, row.reads(), says)
		}
	}
	made := tokensOf(t, s)
	slices.Sort(made)
	if want := []string{"All: read+write+delete+tag+setup, ", "Builder: setup, ", "Sorter: read+tag, "}; !slices.Equal(made, want) {
		t.Errorf("TAG-R4 the tokens are kept as %q, want %q", made, want)
	}
}

// TestAMemberLetsAnAgentTagAndNotSetUp: neither for a token nor for an app is she offered it, and what
// she sends by hand gives nothing and says who may. An agent loses it with the role of its person.
func TestAMemberLetsAnAgentTagAndNotSetUp(t *testing.T) { // TAG-R4, ORG-R9
	t.Parallel()
	h := withForms(t, withApps)
	mia := h.as(h.mia, h.acme)
	at := mia.root + addToken
	page := must(t, mia.get(mia.root+newToken), http.StatusOK)
	if got := scopesOn(page); !slices.Equal(got, []string{"read", "write", "tag"}) {
		t.Errorf("TAG-R4 a member is offered %q for a token", got)
	}
	app := h.app("Assistant")
	asked := mia.askedBy(app)
	if got := scopesOn(asked); !slices.Equal(got, []string{"read", "write", "tag"}) {
		t.Errorf("TAG-R4 a member is offered %q for an app", got)
	}
	before := h.granted()
	form := filled(t, page, at)
	form.Set("name", "Builder")
	form["scopes"] = []string{"read", "setup"}
	for what, got := range map[string]answer{"a token": mia.post(at, form),
		"an app": mia.answers(asked, "Allow", func(f url.Values) { f["scopes"] = []string{"read", "setup"} })} {
		if got.status != http.StatusOK || got.to != "" || !couldDo.MatchString(got.reads()) || slices.Contains(scopesOn(got), "setup") {
			t.Errorf("TAG-R4 a member sends for %s that it may set up, and is answered %d, to %q: %.700s; want who may", what, got.status, got.to, got.reads())
		}
	}
	if now := h.granted(); now != before {
		t.Errorf("TAG-R4 and it was given:\n%s", now)
	}
	// She lets one tag.
	form["scopes"] = []string{"tag"}
	raw := onlyToken(t, must(t, mia.get(mia.post(at, form).to), http.StatusOK))
	tags := map[string]any{"submission_ids": []string{"zz-acme-1"}, "tag": "Lead"}
	if said := h.asks(raw, "tag_submissions", tags); !strings.Contains(said, `"changed":1`) {
		t.Errorf("TAG-R4 the agent of a member may tag, and is answered %.300s", said)
	}
	// Whoever is out of the organization has an agent that is out of it too.
	h.settled()
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	tags["tag"] = "Hot"
	if said := h.asks(raw, "tag_submissions", tags); !strings.HasPrefix(said, "401") {
		t.Errorf("TAG-R4 the agent of somebody who was removed is answered %.300s", said)
	}
	var kept []string
	h.in(h.acme, func(s *store.Store) {
		of, err := s.TagsOf([]string{"zz-acme-1"})
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range slices.Concat(slices.Collect(maps.Values(of))...) {
			kept = append(kept, one.Name)
		}
	})
	if !slices.Equal(kept, []string{"Lead"}) {
		t.Errorf("TAG-R4 the message has %q, want the tag from before alone", kept)
	}
}
