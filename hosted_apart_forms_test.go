package main

import (
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/store"
)

// The proof goes on inside one organization: a message is asked for under its own form alone.
// Here "own" is one form of Acme and "other's" the other one, for the walks of
// hosted_apart_test.go and hosted_apart_agents_test.go.

// ofTwoForms gives two forms of Acme messages, and says of which of them an id is.
func ofTwoForms(w *twins) {
	fresh := map[string]map[string]string{"own": {"form": "zz-acme-g", "word": "zz-here"}, "other's": {"form": "zz-acme-f", "word": "zz-elsewhere"}}
	for whose, ids := range fresh {
		w.in(w.acme, func(s *store.Store) {
			words := func(kind string) map[string]string {
				ids[kind] = ids["word"] + "-" + kind
				return map[string]string{"name": "Jane", "email": "jane@visitors.example", "message": "About " + ids["word"]}
			}
			for _, kind := range []string{"message", "message2"} {
				accepted(w.t, s, ids["form"], ids["word"]+"-"+kind, time.Hour, words(kind))
			}
			ids["run"] = ids["word"] + "-run"
			hasFailed(w.t, s, ids["message"], ids["run"])
			for _, kind := range []string{"held", "held2", "held3"} {
				held(w.t, s, ids["form"], ids["word"]+"-"+kind, time.Hour, words(kind))
			}
		})
		all := maps.Clone(w.ids["own"])
		maps.Copy(all, ids)
		fresh[whose] = all
	}
	maps.Copy(w.ids, fresh)
	never := maps.Clone(w.ids["never"])
	never["word"] = "zz-nowhere"
	for _, kind := range []string{"message", "message2", "held", "held2", "held3", "run"} {
		never[kind] = "zz-nowhere-" + kind
	}
	w.ids["never"], w.strange = never, []string{"zz-elsewhere"}
}

var aMessage = regexp.MustCompile(`^(message|held)\d?$`)

// TestAMessageUnderAnotherFormIsNoneThatEverWas: wherever a page is asked for a form and for
// messages of it, one of another form is answered as one that never was, and stays as it is,
// beside others that are of the form too.
func TestAMessageUnderAnotherFormIsNoneThatEverWas(t *testing.T) { // ORG-AC9, GRD-AC21, GRD-AC20
	t.Parallel()
	w := twoApart(t, false, ofTwoForms)
	routes := 0
	for _, name := range w.everyRoute() {
		method, _, _ := strings.Cut(name, " ")
		for _, c := range callsOfRoute(name) {
			kinds := c.kinds()
			ofMessages := slices.DeleteFunc(slices.Clone(kinds), func(kind string) bool { return !aMessage.MatchString(kind) })
			if len(ofMessages) == 0 || !slices.Contains(kinds, "form") {
				continue
			}
			routes++
			ways := []string{""}
			if method == http.MethodGet {
				ways = append(ways, "as a piece")
			}
			for _, way := range ways {
				ask := func(_ string, r request) outcome { return w.does(name, method, r, rootOf(w.acme), way) }
				// put has these places hold a message of whose, and every other what is the form's own.
				put := func(is func(n int) bool) func(whose string) request {
					return func(whose string) request {
						return w.fill(c, name, func(n int, kind string) (string, string) {
							if aMessage.MatchString(kind) && is(n) {
								return whose, "as it is"
							}
							return "own", "as it is"
						})
					}
				}
				for n, kind := range kinds {
					if aMessage.MatchString(kind) {
						w.alike(name+" with a <"+kind+"> of another form, "+way, ask, put(func(at int) bool { return at == n }))
					}
				}
				all := put(func(int) bool { return true })
				w.alike(name+" with nothing of the form, "+way, ask, all)
				own, theirs := ask("own", all("own")), ask("other's", all("other's"))
				if w.differ(own, theirs, append(slices.Collect(maps.Values(w.ids["own"])), slices.Collect(maps.Values(w.ids["other's"]))...)) == "" {
					t.Errorf("%s, %s, answers for a message of the form as for one of another, so this tests nothing of it", name, way)
				}
				if theirs.inOwn {
					t.Errorf("GRD-AC20 %s changed what is of another form:\n%s", name, theirs.rows)
				}
			}
		}
	}
	if routes < 3 {
		t.Errorf("only %d ways to ask for a form and a message were found", routes)
	}
}

// TestATokenOfOneFormFindsNoOther: every tool answers a token that reaches one form for
// another form of the organization, and for its messages, as for what never was.
func TestATokenOfOneFormFindsNoOther(t *testing.T) { // ORG-AC9, ORG-AC15
	t.Parallel()
	var token string
	w := twoApart(t, false, ofTwoForms, func(w *twins) {
		// What a tool takes beside a form is of the other form too: its own id and a step of it. The
		// waitlist is that of the organization, which such a token is told nothing of.
		other := w.ids["other's"]
		other["form2"] = other["form"]
		w.in(w.acme, func(s *store.Store) { other["step"] = ofSteps(w.t, s, other["form"], "email eve@people.example")[0] })
		w.ids["never"]["step"] = neverLike(other["step"])
		var scopes []string
		for _, one := range mcpserver.AllScopes {
			scopes = append(scopes, string(one))
		}
		var err error
		if token, _, err = w.main.For(w.acme).CreateAPIToken(w.who.ID, "One form", scopes, []string{"zz-acme-g"}, 0); err != nil {
			t.Fatal(err)
		}
	})
	w.strange = append(w.strange, "zz-acme-f")
	waitlists := 0
	for _, name := range slices.Sorted(maps.Keys(callsOfTools)) {
		for _, c := range callsOfTools[name] {
			if slices.Contains(c.kinds(), "waitlist") {
				c.idle = "a token for some forms adds nobody to a waitlist"
				waitlists++
			}
			w.walksATool(name, c, token)
		}
	}
	if w.asked < 100 || waitlists == 0 {
		t.Errorf("the tools were asked only %d times, %d calls of them for a waitlist", w.asked, waitlists)
	}
}
