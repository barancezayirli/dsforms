package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// beforeLimits is how many questions each page of an install asks its database, the two of the
// sign-in among them, as it was before the pages of the hosted service said what is full and
// what waits (af2c9a68). An address stands here by its route and the names of what it is asked with.
var beforeLimits = map[string]int{
	"/admin":                10, // one more since: the fields of the forms of the latest messages, for whose address each has (T50), in one question for all of them
	"/admin/account":        3,
	"/admin/backups":        4,
	"/admin/backups/export": 4, // one more since: how large the data is, before room for a copy is taken (ACT-AC39)
	"/admin/forms":          7,
	"/admin/forms/new":      3,
	"/admin/forms/{formID}/submissions/{subID}":     12, // one more since: its tags (TAG-AC1); four more since: what each step did, which steps are still on (ACT-AC11), whether its freebie had an address (ACT-AC35), and whether the link of a freebie goes with a message, which the question before a delete says (ACT-AC34, E11)
	"/admin/forms/{id}":                             12, // two more since: the tags of the listed messages, in one question, and how many have each (TAG-AC2); one more since: whether the link of a freebie goes with a message, which the question before a delete says (ACT-AC34, E11), in one question for the whole list
	"/admin/forms/{id}/edit":                        6,
	"/admin/forms/{id}/connect":                     8, // T38: what an edit asked, the fields, and the last message
	"/admin/forms/{id}/fields":                      8, // the same
	"/admin/forms/{id}/spam":                        6,
	"/admin/forms/{id}/after":                       8,  // T34: the form, its steps, and how their runs ended
	"/admin/forms/{id}/after/new":                   7,  // the steps, to know what can be added
	"/admin/forms/{id}/after/new/{kind}":            8,  // one more since: the tags that the form has (T52)
	"/admin/forms/{id}/after/{step}":                10, // two more since for Twenty: the connection, and what the form's messages have (T36); and the tags that the form has (T52)
	"/admin/forms/{id}/after/{step}/turn-on":        8,  // T52: the form, its step, and the name of the waitlist it puts people on
	"/admin/forms/{id}/freebie":                     7,  // T41: what an edit asks, and the freebie
	"/admin/forms/{id}/freebie?add":                 7,
	"/admin/forms/{id}/ready":                       6,  // T39: as the others
	"/admin/forms/{id}/freebie/email":               7,  // T42: the form and what it gives
	"/admin/forms/{id}/freebie/recipients":          7,  // T42: the form, what it gives, and who got it
	"/admin/forms/{id}/export":                      5,  // one more since: the tags of all its messages (TAG-AC3)
	"/admin/forms/{id}?page":                        12, // the same
	"/admin/forms/{id}?tag":                         12, // the same: how many have the tag is in the counts
	"/admin/forms/{formID}/submissions/{subID}?tag": 12, // as without a filter
	"/admin/quarantine":                             37, // three more since: the same of the listed ones, whether there is one among all that are held, for "Empty quarantine", and the fields of the forms of the listed ones, for whose address each has (T50), in one question for all of them
	"/admin/quarantine?page":                        37,
	"/admin/quarantine?sel":                         37,
	"/admin/rules":                                  4,
	"/admin/search":                                 3,
	"/admin/settings/branding":                      4, // T44: the two of the sign-in, how the switch stands, and the count beside Quarantine
	"/admin/settings/usage":                         4, // T70: as the name's, all of how it stands in one question
	"/admin/skills":                                 3, // T55: the two of the sign-in, and the count beside Quarantine
	"/admin/skills/{file}":                          2, // T55: those of the sign-in alone
	"/admin/tokens":                                 6,
	"/admin/tokens/new":                             4,
	"/admin/twenty":                                 8, // T36: the connection, the forms with a step to it, and what was missed
	"/admin/users":                                  4,
	"/admin/users/new":                              3,
	"/admin/waitlists":                              4,
	"/admin/waitlists/new":                          3,
	"/admin/waitlists/{id}":                         7,
	"/admin/waitlists/{id}/broadcast":               8, // two more since: how many left the list (ACT-AC42), and the postal address in the emails (T72 of phase 6)
	"/admin/waitlists/{id}/edit":                    7, // T37: the forms that put people on it
	"/admin/waitlists/{id}/export":                  4,
	"/admin?range":                                  10, // the same as without it
}

// kindOf is an address without what differs between two of one page: the route that answers it,
// and the names of what it is asked with.
func kindOf(r chi.Routes, address string) string {
	at, err := url.Parse(address)
	if err != nil {
		return ""
	}
	kind := routeOf(r, http.MethodGet, address)
	if asked := slices.Sorted(maps.Keys(at.Query())); len(asked) > 0 {
		kind += "?" + strings.Join(asked, "&")
	}
	return kind
}

// TestWhatIsAskedDoesNotGrowWithWhatIsThere: the page of a message asks the same however many steps the
// message has, that of a waitlist however many are on it and have left it, and "Who got it" however many
// there have no email.
func TestWhatIsAskedDoesNotGrowWithWhatIsThere(t *testing.T) { // ORG-AC29, ACT-AC11, ACT-AC42, ACT-AC38
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for form, steps := range map[string]int{"few": 1, "many": 9} {
		aForm(t, s, form, "Contact")
		for n := range steps {
			if _, err := s.AddStep(store.Step{FormID: form, Kind: store.StepWebhook, On: true, Target: fmt.Sprint("https://hooks.example/", n)}); err != nil {
				t.Fatal(err)
			}
		}
		accepted(t, s, form, form, time.Hour, map[string]string{"message": "About the boxes"})
		if n := value(t, s.DB(), "SELECT count(*) FROM runs WHERE submission_id = ?", form); n != fmt.Sprint(steps) {
			t.Fatalf("the message of %s has %s steps, want %d", form, n, steps)
		}
	}
	aWaitlist(t, s, "few", "Few", 1)
	aWaitlist(t, s, "many", "Many", 300)
	if _, err := s.DB().Exec("UPDATE waitlist_entries SET left_at = '2027-01-02 03:04:05' WHERE waitlist_id = 'many' AND rowid % 2 = 0"); err != nil {
		t.Fatal(err)
	}
	for form, people := range map[string]int{"few": 1, "many": 30} {
		if err := s.SaveFreebie(store.Freebie{FormID: form, Link: "https://boxworks.example/guide", Name: "The box guide", Subject: "Your guide", Text: "Here it is"}, nil); err != nil {
			t.Fatal(err)
		}
		for n := range people {
			id := form + fmt.Sprint("-", n)
			accepted(t, s, form, id, time.Hour, map[string]string{"email": id + "@example.com"})
		}
		if _, err := s.DB().Exec("UPDATE runs SET state = 'failed', why = 'tries', tries = 5 WHERE step_id = ? AND submission_id LIKE ? || '-%'", store.StepFreebie, form); err != nil {
			t.Fatal(err)
		}
		if page := v.get("/admin/forms/" + form + "/freebie/recipients").body; strings.Count(page, "Send again") < people {
			t.Fatalf("on \"Who got it\" of %s %d of %d have \"Send again\", so this tests nothing", form, strings.Count(page, "Send again"), people)
		}
	}
	q := watchQueries(t, s)
	for _, at := range []string{"/admin/forms/%[1]s/submissions/%[1]s", "/admin/waitlists/%s", "/admin/forms/%s/freebie/recipients"} {
		asks := map[string]int{}
		for _, of := range []string{"few", "many"} {
			page := fmt.Sprintf(at, of)
			must(t, v.get(page), http.StatusOK) // the first time marks as seen
			asks[of] = q.During(nil, func() { must(t, v.get(page), http.StatusOK) })
		}
		if asks["few"] != asks["many"] || asks["few"] == 0 {
			t.Errorf("ORG-AC29 %s asks %d times with little there, and %d with much, want the same", at, asks["few"], asks["many"])
		}
	}
}

// TestAPageOfAnInstallAsksNoMoreThanItDid: nothing waits on an install and
// nothing is full, so no page of it asks for that.
func TestAPageOfAnInstallAsksNoMoreThanItDid(t *testing.T) { // ORG-AC29
	t.Parallel()
	r, s := testRouterWith(t, func(d *serverDeps) { d.cfg.MCPEnabled, d.cfg.MCPOAuth = true, true })
	fillWell(t, r, s)
	missedTwenty(t, s, "f1")
	agentAdds(t, s, "f1", "sales lead", "webhook "+ordersHook)
	linkWaits(t, s, "f1", newGuide)
	v := admin(t, r)
	one := map[string]string{} // an address of each kind
	eachPageOf(t, v, func(path string) bool {
		kind := kindOf(r, path)
		if _, seen := one[kind]; seen || !strings.HasPrefix(kind, "/admin") {
			return false
		}
		one[kind] = path
		return true
	}, func(string, string, answer) {})
	one["/admin"] = "/admin"
	// Only the freebie of a form that gives one leads there, and the first form gives none.
	one["/admin/forms/{id}/freebie/recipients"] = "/admin/forms/f3/freebie/recipients"
	one["/admin/forms/{id}/freebie/email"] = "/admin/forms/f3/freebie/email"

	q := watchQueries(t, s)
	for kind, path := range one {
		if asks := q.During(nil, func() { v.get(path) }); asks > beforeLimits[kind] {
			t.Errorf("ORG-AC29 %s asks %d questions of the database, and before this it asked %d (0: this page is new, so say how many it needs)", kind, asks, beforeLimits[kind])
		}
	}
	for kind := range beforeLimits {
		if one[kind] == "" {
			t.Errorf("no page leads to %s any more, so it was not looked at", kind)
		}
	}
	// The sign-in is there for who has none, and an email to a waitlist is there once it went out.
	elsewhere := []string{"/admin/login", "/admin/waitlists/{id}/broadcasts/{bid}"}
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method == http.MethodGet && strings.HasPrefix(route, "/admin") && one[route] == "" && !slices.Contains(elsewhere, route) {
			t.Errorf("ORG-AC29 no page leads to %s, so what it asks was not looked at", route)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestTheFieldsOfAllFormsAreOneQuestion: the overview, and the quarantine, ask the same where their
// messages are of five forms that accept only chosen fields as where they are all of one.
func TestTheFieldsOfAllFormsAreOneQuestion(t *testing.T) { // ORG-AC29, TAG-R11, E20
	t.Parallel()
	r, s := testRouter(t)
	for n := range 5 {
		form := fmt.Sprint("f", n)
		aForm(t, s, form, "Form "+form)
		accepts(t, s, form, oneOf(aField(atWork, fields.Email)))
		who := map[string]string{atWork: form + "@work.example"}
		accepted(t, s, form, "in-"+form, time.Hour, who)
		held(t, s, form, "held-"+form, time.Hour, who)
	}
	v := admin(t, r)
	q := watchQueries(t, s)
	asks := map[string]int{}
	pages := []string{"/admin", "/admin/quarantine"}
	for _, page := range pages {
		if a := must(t, v.get(page), http.StatusOK); strings.Count(a.words, "@work.example") < 5 {
			t.Fatalf("%s names not all five: %q", page, a.words)
		}
		asks[page] = q.During(nil, func() { must(t, v.get(page), http.StatusOK) })
	}
	if _, err := s.DB().Exec("UPDATE submissions SET form_id = 'f0'"); err != nil {
		t.Fatal(err)
	}
	for _, page := range pages {
		if of := q.During(nil, func() { must(t, v.get(page), http.StatusOK) }); of != asks[page] || of == 0 {
			t.Errorf("ORG-AC29 %s asks %d times for messages of one form and %d for as many of five, want the same", page, of, asks[page])
		}
	}
}
