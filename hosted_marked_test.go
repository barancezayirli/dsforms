package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestAMessageMarkedByAnAgentSaysWhoseItIs: the name of a token or an app is for whoever may
// see it on the page of the tokens; everybody else learns whose agent it was.
func TestAMessageMarkedByAnAgentSaysWhoseItIs(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	h.joins(h.ben, h.acme, h.ada)
	h.becomes(h.ben, h.acme, roles.Admin)
	h.joins(h.jon, h.acme, h.ada)
	viewers := map[string]*visitor{"ada, the owner": h.as(h.ada, h.acme), "ben, an admin": h.as(h.ben, h.acme), "mia, a member": h.as(h.mia, h.acme), "jon, a member": h.as(h.jon, h.acme)}
	agents := map[string]string{"ada, the owner": h.token(h.ada, h.acme), "ben, an admin": h.token(h.ben, h.acme), "mia, a member": h.token(h.mia, h.acme), "jon, a member": h.token(h.jon, h.acme)}
	const mark = "qz-morning"
	marks := map[string]struct{ by, whose string }{
		"zz-acme-1": {h.tokenNamed(h.mia, h.acme, mark+" (ada@people.example)"), h.mia.Username},
		"zz-acme-2": {h.tokenNamed(h.ada, h.acme, mark+") ("), h.ada.Username},
	}
	long := h.app(mark + strings.Repeat(" long", 40))
	marks["zz-acme-3"] = struct{ by, whose string }{long.in(h.mia, h.acme).Access, h.mia.Username}
	for id, m := range marks {
		if said := h.asks(m.by, "mark_spam", map[string]any{"submission_id": id}); !strings.HasPrefix(said, "200") || strings.Contains(said, `"refused"`) {
			t.Fatalf("marking %s is answered %.300s", id, said)
		}
	}
	may := map[string]map[string]bool{h.mia.Username: {"ada, the owner": true, "ben, an admin": true, "mia, a member": true}, h.ada.Username: {"ada, the owner": true}}
	look := func(when, id, whose, who string, sees bool) {
		t.Helper()
		v := viewers[who]
		said := "marked by an agent of " + whose
		// Of the list, which has the other marks too, what it says of this one.
		_, listed, _ := strings.Cut(h.asks(agents[who], "list_quarantine", nil), `"id":"`+id+`"`)
		listed, _, _ = strings.Cut(listed, `"id":"`)
		for where, words := range map[string]string{
			"the quarantine": must(t, v.get(v.root+"/admin/quarantine?sel="+id), http.StatusOK).reads(),
			"its panel":      must(t, opened(v, v.root+"/admin/quarantine?sel="+id), http.StatusOK).reads(),
			"an agent":       h.asks(agents[who], "get_submission", map[string]any{"submission_id": id}),
			"its list":       listed,
		} {
			if !strings.Contains(words, whose) {
				t.Errorf("ORG-AC12 %s%s does not tell %s whose agent marked %s: %.700s", when, where, who, id, words)
			}
			if got := strings.Contains(words, mark); got != sees {
				t.Errorf("ORG-AC12 %s%s shows %s the name of the token that marked %s: %v, want %v", when, where, who, id, got, sees)
			}
			if got := strings.Contains(words, said); got == sees {
				t.Errorf("ORG-AC12 %s%s says to %s of %s %q: %v; %.700s", when, where, who, id, said, got, words)
			}
		}
	}
	for id, m := range marks {
		for who := range viewers {
			look("", id, m.whose, who, may[m.whose][who])
		}
	}
	// By the roles of now.
	h.becomes(h.jon, h.acme, roles.Admin)
	look("made an admin, ", "zz-acme-1", h.mia.Username, "jon, a member", true)
	look("made an admin, ", "zz-acme-2", h.ada.Username, "jon, a member", false)
}

// marked are messages that agents of Acme marked, one held and one let in again for each
// person, and one of each that the filter held.
type marked struct {
	*hosted
	people map[string]access.User
	agent  map[string]string // of each person, a token called "qz-" and their name
}

// aTokensName is in the names of the tokens that marked something.
var aTokensName = regexp.MustCompile(`qz-[a-z]+`)

// theFilterSays is what it says of a message, which looks like a mark.
const theFilterSays = "mia@people.example (qz-filter)"

func withMarks(t *testing.T) marked {
	t.Helper()
	h := theService(t, withApps)
	h.joins(h.ben, h.acme, h.ada)
	h.becomes(h.ben, h.acme, roles.Admin)
	h.joins(h.jon, h.acme, h.ada)
	m := marked{h, map[string]access.User{"ada": h.ada, "ben": h.ben, "mia": h.mia, "jon": h.jon}, map[string]string{}}
	written := func(id string) store.Submission {
		return store.Submission{ID: id, FormID: "zz-acme-f", CreatedAt: time.Now(), RawData: `{"name":"A visitor","message":"Hello"}`, Data: map[string]string{"name": "A visitor", "message": "Hello"}}
	}
	h.in(h.acme, func(s *store.Store) {
		for _, state := range []string{"held", "back"} {
			for name := range m.people {
				if out, err := s.TakeSubmission(written(name+"-"+state), store.NoLimit()); err != nil {
					t.Fatal(out, err)
				}
			}
			if out, err := s.TakeHeldSubmission(written("filter-"+state), 9, 5, []store.SpamSignal{{Check: screen.CheckBlocked, Field: "name", Match: theFilterSays, Weight: 9}}, store.NoLimit()); err != nil {
				t.Fatal(out, err)
			}
		}
	})
	for name, u := range m.people {
		m.agent[name] = h.tokenNamed(u, h.acme, "qz-"+name)
		for _, state := range []string{"held", "back"} {
			if said := h.asks(m.agent[name], "mark_spam", map[string]any{"submission_id": name + "-" + state}); !strings.HasPrefix(said, "200") || strings.Contains(said, `"refused"`) {
				t.Fatalf("marking %s-%s is answered %.300s", name, state, said)
			}
		}
	}
	ada := h.as(h.ada, h.acme)
	for _, who := range []string{"ada", "ben", "mia", "jon", "filter"} {
		if a := ada.lands(ada.post(ada.root+"/admin/quarantine/"+who+"-back/restore", url.Values{})); a.status != http.StatusOK {
			t.Fatalf("restoring is answered %d", a.status)
		}
	}
	return m
}

// says is what somebody is told of one message, wherever one is told of its reasons.
func (m marked) says(who, id string) map[string]string {
	m.t.Helper()
	v := m.as(m.people[who], m.acme)
	path := v.root + "/admin/forms/zz-acme-f/submissions/" + id
	if strings.HasSuffix(id, "-held") {
		path = v.root + "/admin/quarantine?sel=" + id
	}
	return map[string]string{
		"its page":  mainOf(must(m.t, v.get(path), http.StatusOK)).words,
		"its panel": must(m.t, opened(v, path), http.StatusOK).reads(),
		"an agent":  m.asks(m.agent[who], "get_submission", map[string]any{"submission_id": id}),
	}
}

// TestTheNameOfATokenIsNowhereForWhoeverMayNotSeeIt: every page, panel and file there is, as
// each role, and every tool that reads, with messages that are held and that were let in again.
func TestTheNameOfATokenIsNowhereForWhoeverMayNotSeeIt(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	m := withMarks(t)
	// As many as there were in phase 6. Who has fewer is not shown all of it.
	opens := map[string]int{"ada": 90, "ben": 146, "mia": 77, "jon": 53}
	may := map[string][]string{"ada": {"qz-ada", "qz-ben", "qz-jon", "qz-mia"}, "ben": {"qz-ben", "qz-jon", "qz-mia"}, "mia": {"qz-mia"}, "jon": {"qz-jon"}}
	for who, theirs := range may {
		look := func(where, words string) {
			for _, found := range aTokensName.FindAllString(words, -1) {
				if found != "qz-filter" && !slices.Contains(theirs, found) {
					t.Errorf("ORG-AC12 %s shows %s the name of a token, %s", where, who, found)
					return
				}
			}
		}
		pages := 0
		v := m.as(m.people[who], m.acme)
		eachPageOf(t, v, func(string) bool { return true }, func(path, _ string, a answer) {
			pages++
			look(path, a.body+fmt.Sprint(a.header))
			if strings.Contains(path, "/submissions/") || strings.Contains(path, "sel=") {
				look(path+" (the panel)", opened(v, path).body)
			}
		})
		for _, one := range toolsOf(t, m, m.agent[who]) {
			if action, _ := mcpserver.ActionOf(one.Name); action == roles.Read {
				look("the tool "+one.Name, m.asks(m.agent[who], one.Name, one.args()))
			}
		}
		if pages < opens[who] {
			t.Errorf("as %s %d pages were opened, so this looks at little", who, pages)
		}
		for _, state := range []string{"-held", "-back"} {
			for whose, u := range m.people {
				for where, words := range m.says(who, whose+state) {
					look(where+" of "+whose+state, words)
					want := "marked by an agent of " + u.Username
					if slices.Contains(theirs, "qz-"+whose) {
						want = u.Username + " (qz-" + whose + ")"
					}
					if !strings.Contains(words, want) {
						t.Errorf("ORG-AC12 %s of %s does not tell %s %q: %.600s", where, whose+state, who, want, words)
					}
				}
			}
			// What the filter wrote is nobody's mark, whatever it looks like.
			for where, words := range m.says(who, "filter"+state) {
				if !strings.Contains(words, theFilterSays) {
					t.Errorf("ORG-AC12 %s of filter%s tells %s other words than the filter's, %q: %.600s", where, state, who, theFilterSays, words)
				}
			}
		}
	}
}

// TestAMarkIsWhoseItWasWhateverTheirEmailIsNow: it goes by the person, so that a new email
// takes nothing from them, and an old one gives nothing to whoever has it later.
func TestAMarkIsWhoseItWasWhateverTheirEmailIsNow(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	m := withMarks(t)
	old := m.mia.Username
	emailBecomes := func(who access.User, email string) {
		t.Helper()
		if _, err := m.main.DB().Exec("UPDATE users SET username = ? WHERE id = ?", email, who.ID); err != nil {
			t.Fatal(err)
		}
	}
	told := func(when, who string, all []string, none ...string) {
		t.Helper()
		for _, id := range []string{"mia-held", "mia-back"} {
			for where, words := range m.says(who, id) {
				for _, one := range all {
					if !strings.Contains(words, one) {
						t.Errorf("ORG-AC12 %s, %s of %s does not tell %s %q: %.600s", when, where, id, who, one, words)
					}
				}
				for _, one := range append(none, m.mia.ID) {
					if strings.Contains(words, one) {
						t.Errorf("ORG-AC12 %s, %s of %s tells %s %q", when, where, id, who, one)
					}
				}
			}
		}
	}
	emailBecomes(m.mia, "moved@people.example")
	told("with another email", "mia", []string{"moved@people.example (qz-mia)"}, old)
	told("with another email", "ben", []string{"moved@people.example (qz-mia)"}, old)
	told("with another email", "jon", []string{"marked by an agent of moved@people.example"}, "qz-mia", old)
	emailBecomes(m.jon, old)
	told("with her old email", "jon", []string{"marked by an agent of moved@people.example"}, "qz-mia", old)

	// Whoever has left is no one the organization knows, and what their email is later is
	// not for it.
	if err := m.main.RemoveMember(m.acme, m.mia.ID, m.ada.ID); err != nil {
		t.Fatal(err)
	}
	emailBecomes(m.mia, "later@people.example")
	const left = "marked by an agent of someone who has left"
	told("after she was removed", "jon", []string{left}, "qz-mia", "later@", old)
	told("after she was removed", "ben", []string{left}, "qz-mia", "later@", old)
	if err := m.main.DeleteUser(m.mia.ID); err != nil {
		t.Fatal(err)
	}
	told("after her account was deleted", "jon", []string{left}, "qz-mia", "later@", old)
}

// TestAnInstallReadsAMarkAsItWasWritten, held and let in again, whoever reads it.
func TestAnInstallReadsAMarkAsItWasWritten(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v, who := admin(t, r), theAdmin(t, s)
	aForm(t, s, "f1", "Quotes")
	token, _, err := s.CreateAPIToken(who.ID, "qz-install", []string{"read", "write"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"held", "back"} {
		accepted(t, s, "f1", id, time.Hour, map[string]string{"message": "Hello"})
		if status, said, err := support.Ask(through(r), site, token, "mark_spam", map[string]any{"submission_id": id}); err != nil || status != http.StatusOK {
			t.Fatal(status, said, err)
		}
	}
	v.lands(v.post("/admin/quarantine/back/restore", url.Values{}))
	// Whoever reads it later, and whatever the account is called then.
	if _, err := s.DB().Exec("UPDATE users SET username = 'root' WHERE id = ?", who.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser("somebody", "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	for _, reader := range []*visitor{v, as(t, r, s, "somebody")} {
		for _, path := range []string{"/admin/quarantine?sel=held", "/admin/forms/f1/submissions/back"} {
			must(t, reader.get(path), http.StatusOK).saysAll(t, "ORG-R18", "admin (qz-install)")
		}
	}
	for _, id := range []string{"held", "back"} {
		if _, said, err := support.Ask(through(r), site, token, "get_submission", map[string]any{"submission_id": id}); err != nil || !strings.Contains(fmt.Sprint(said), "admin (qz-install)") {
			t.Errorf("ORG-R18 an agent of an install is told of %s: %.500v, %v", id, said, err)
		}
	}
}
