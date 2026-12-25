package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// What stands in the notices of the pages, whichever page it is (T12 of phase 2): what became
// of a "Not spam" is shown by the page that is opened next, and what can't be read is said.

const (
	flashKey   = "formward_flash"
	secretWord = "zz-worked words."
)

// left is the notice that an answer leaves for the next page, as the browser keeps it.
func left(t *testing.T, a answer) *http.Cookie {
	t.Helper()
	for _, c := range a.cookies {
		if c.Name == flashKey && c.Value != "" {
			return c
		}
	}
	t.Fatalf("%s leaves no notice", a.path)
	return nil
}

// keeps gives a browser a notice that waits for the next page.
func (v *visitor) keeps(c *http.Cookie) {
	v.jar.SetCookies(&url.URL{Scheme: "https", Host: "example.com", Path: v.root + "/admin"}, []*http.Cookie{c})
}

// oneOfEach is an address of each kind that the pages of a browser lead to.
func oneOfEach(t *testing.T, v *visitor, table chi.Routes) (paths []string) {
	t.Helper()
	seen := map[string]bool{}
	eachPageOf(t, v, func(path string) bool {
		kind := kindOf(table, path)
		is := kind != "" && !seen[kind]
		seen[kind] = true
		return is
	}, func(path, _ string, _ answer) { paths = append(paths, path) })
	return paths
}

// raw is what a notice is kept as, when that is no sentence.
func raw(t *testing.T, c *http.Cookie) string {
	t.Helper()
	text, ok := flash.Unseal(strings.Repeat("a", 32), c.Value)
	_, kept, _ := strings.Cut(text, ":")
	if !ok || kept == "" {
		t.Fatalf("the notice is kept as %q, %v", text, ok)
	}
	return kept
}

// TestEveryPageShowsWhatBecameOfNotSpam: whichever page is opened first after it, in another
// tab too, has the box; none has what the browser keeps of it, of an install neither.
func TestEveryPageShowsWhatBecameOfNotSpam(t *testing.T) { // ORG-AC21, ORG-R14, ORG-AC29, limit.release.many
	t.Parallel()
	h, _, _ := goesOut(t, 1)
	h.holdsFor(3)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	h.letterIsOver()
	paths := oneOfEach(t, ada, h.table(h.acme))
	waits := left(t, must(t, ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"zz-lead-1", "zz-lead-2", "zz-lead-3"}}), http.StatusSeeOther))
	h.settled()
	const title = "1 message moved to the inbox, 2 wait for room"
	worked := &http.Cookie{Name: flashKey, Path: waits.Path, Value: flash.Seal(strings.Repeat("a", 32), "success:"+secretWord)}
	focus := regexp.MustCompile(`<div class="notice[^>]* autofocus`)
	paths = append(paths, ada.root+"/admin/quarantine?focus=zz-acme-h1")
	shown := 0
	for _, path := range paths {
		opens := func(v *visitor, c *http.Cookie) answer {
			v.keeps(c)
			return v.get(path)
		}
		usual, a := opens(ada, worked), opens(ada, waits)
		if strings.Contains(a.body, raw(t, waits)) {
			t.Errorf("ORG-AC21 %s shows what the browser keeps of a notice, %q", path, raw(t, waits))
		}
		if !strings.Contains(usual.words, secretWord) {
			continue // it has no place for a notice
		}
		shown++
		box := notice(t, a, title)
		if n := strings.Count(a.words, title); n != 1 {
			t.Errorf("ORG-AC21 %s says %d times what became of it, want once", path, n)
		}
		if box.body == "" {
			continue
		}
		ofWaiting(t, box)
		box.asksUs(t, "ORG-AC21 "+path, true)
		box.saysAll(t, "limit.release.many "+path, "kept until "+h.keptUntil())
		if is, want := focus.MatchString(box.body), focus.MatchString(notice(t, usual, secretWord).body); is != want {
			t.Errorf("GRD-R12 on %s the box takes the focus: %v, and another notice: %v", path, is, want)
		}
		if path == ada.root+"/admin/plan" { // which a member has not
			continue
		}
		if a := opens(mia, waits); a.status == http.StatusOK && a.to == "" && strings.Contains(a.words, title) {
			notice(t, a, title).asksUs(t, "ORG-AC21 a colleague on "+path, false)
		}
	}
	if shown < 15 {
		t.Errorf("%d of %d pages show a notice, so this looks at little", shown, len(paths))
	}

	r, s := testRouterWith(t, func(d *serverDeps) { d.cfg.MCPEnabled, d.cfg.MCPOAuth = true, true })
	fillWell(t, r, s)
	v := admin(t, r)
	inInstall := *waits
	inInstall.Path = "/"
	paths = oneOfEach(t, v, r)
	for _, path := range paths {
		v.keeps(&inInstall)
		if a := v.get(path); strings.Contains(a.body, raw(t, waits)) {
			t.Errorf("ORG-AC29 %s of an install shows what a browser keeps of a notice", path)
		}
	}
	if len(paths) < 15 {
		t.Errorf("an install has %d pages, so this looks at little", len(paths))
	}
}

// heldOver has the filter hold two messages of Acme's form, in a month with room for one, and
// gives the id of the one that is hidden.
func (h *hosted) heldOver() (id string) {
	h.t.Helper()
	for n := range 2 {
		thanked(h.t, "a message that is held", writes(h.t, h, 20+n, "/f/zz-acme-f", chrome, fmt.Sprintf("name=zz-%d&message=casino+zz-acme+zz-spam-%d", n, n)))
	}
	h.in(h.acme, func(s *store.Store) { id = value(h.t, s.DB(), "SELECT id FROM submissions WHERE unread_text = 1") })
	return id
}

// many1 is a one with a word for several.
var many1 = regexp.MustCompile(`(?:^|[^\d,.:])\b1 (?:forms|users|people|messages|submissions|sign-?ups|days|places|invites|owners|emails|notifications)\b`)

// TestOneOfAnythingIsOne: every page of an organization that has one of everything, and room
// for one, with something that waits, is hidden and came in.
func TestOneOfAnythingIsOne(t *testing.T) { // ORG-AC17, ORG-AC18, ORG-AC20, ORG-R11
	t.Parallel()
	h := theService(t, withAppsAndContact)
	h.allows(plan.Change{Forms: number(1), Users: number(1), Messages: number(1), HeldDays: number(1)})
	h.waitsSince(1, "zz-acme-f", "", 1)
	h.waitsSince(1, "", "zz-acme-w", 1)
	hidden := h.heldOver()
	ada := h.as(h.ada, h.acme)
	pages, boxes := 0, map[string]bool{}
	for _, path := range append(oneOfEach(t, ada, h.table(h.acme)), ada.root+"/admin/quarantine?sel="+hidden, ada.root+"/admin/waitlists/zz-acme-w", ada.root+"/admin/organizations/new") {
		a := plainly(ada.get(path))
		pages++
		if found := many1.FindString(a.words); found != "" {
			t.Errorf("ORG-R11 %s says %q", path, strings.TrimSpace(found))
		}
		for _, title := range []string{"of 1 form", "of 1 user", "1 message waits", "1 sign-up waits", "held 1 message"} {
			boxes[title] = boxes[title] || strings.Contains(a.words, title)
		}
	}
	if pages < 20 || !boxes["of 1 form"] || !boxes["1 message waits"] || !boxes["1 sign-up waits"] || !boxes["held 1 message"] {
		t.Errorf("%d pages were opened and they speak of %v, so this looks at little", pages, boxes)
	}
}

// aHole is a sentence that lacks the name it speaks of.
var aHole = regexp.MustCompile("\u2068\\s*\u2069|(?:^|[.,] |But )(?:uses?d?|held) (?:its |all |\\d)|\\bmailto:\\?")

// TestWhatAPageLeavesOutItSays: with each question refused alone, of the main database and of
// the organization's own, a page has all of its notices, or says that something is missing.
func TestWhatAPageLeavesOutItSays(t *testing.T) { // ORG-AC17, ORG-AC18, ORG-AC20, ORG-AC21, ORG-R13
	t.Parallel()
	pages := map[string]struct {
		path  string
		says  string // a notice that it has when all can be read
		boxed bool   // opened right after a "Not spam" that found no room
	}{
		"Home":                     {"", "are waiting", false},
		"the forms":                {"/forms", "of 1 form", false},
		"a new form":               {"/forms/new", "of 1 form", false},
		"a form":                   {"/forms/zz-acme-f", "2 messages are waiting", false},
		"a waitlist":               {"/waitlists/zz-acme-w", "1 sign-up waits", false},
		"the quarantine":           {"/quarantine?sel=", hiddenTitle, false},
		"the members":              {"/members", "of 1 user", false},
		"the plan":                 {"/plan", "are waiting", false},
		"the quarantine, after it": {"/quarantine", "wait for room", true},
		"Home, after it":           {"", "wait for room", true},
		"a new form, sent":         {"/forms/new", "of 1 form", false}, // which finds the place gone
	}
	const theMain, itsOwn = "the main database", "its own"
	type sweep struct {
		what, of    string
		part, parts int
		least       int // pages that are shown all the same, or it looks at little
	}
	var sweeps []sweep
	for what := range pages { // each asks the main database 20 times and more
		sweeps = append(sweeps, sweep{what, theMain, 0, 2, 2}, sweep{what, theMain, 1, 2, 2}, sweep{what, itsOwn, 0, 1, 1})
	}
	for _, sweep := range sweeps {
		what, of, page := sweep.what, sweep.of, pages[sweep.what]
		t.Run(fmt.Sprintf("%s, without %s, part %d of %d", what, of, sweep.part+1, sweep.parts), func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) {
				return
			}
			h := theService(t, withContact)
			h.allows(plan.Change{Forms: number(1), Users: number(1), Messages: number(1)})
			for n := range 3 {
				thanked(t, "a message", writes(t, h, n, "/f/zz-acme-f", chrome, fmt.Sprintf("name=zz-%d&message=hello+%d", n, n)))
			}
			thanked(t, "a sign-up", writes(t, h, 4, "/w/zz-acme-w", chrome, "email=zz-one@example.org"))
			hidden := h.heldOver()
			if strings.HasSuffix(page.path, "sel=") {
				page.path += hidden
			}
			mia := h.as(h.mia, h.acme)
			h.becomes(h.mia, h.acme, "admin")
			var kept *http.Cookie
			if page.boxed {
				kept = left(t, must(t, mia.post(mia.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"zz-acme-h1", "zz-acme-h2"}}), http.StatusSeeOther))
			}
			session := mia.cookie("formward_session")
			look := func() answer {
				mia.hold("formward_session", session)
				if kept != nil {
					mia.keeps(kept)
				}
				if what == "a new form, sent" {
					return makes(mia, "form", "One too many")
				}
				return mia.get(mia.root + "/admin" + page.path)
			}
			h.settled() // the count of the month, which the page names, is there
			whole := must(t, look(), http.StatusOK)
			notice(t, whole, page.says)
			all := strings.Split(notices(whole), " | ")
			h.sendsNoMore(h.acme)
			h.in(h.acme, func(s *store.Store) {
				looked := 0
				q := dbfail.Watch(t, map[string]*sql.DB{theMain: h.main.DB(), itsOwn: s.DB()}[of])
				var a answer
				q.EachAloneOf(t, sweep.part, sweep.parts, func() { a = look() }, func(refused string) {
					if hole := aHole.FindString(a.words); hole != "" {
						t.Errorf("ORG-AC18 %s of %s a sentence has a hole: %q in %q", refused, of, hole, notices(a))
					}
					if a.status != http.StatusOK {
						return
					}
					looked++
					has := strings.Split(notices(a), " | ")
					for _, one := range all {
						if !slices.Contains(has, one) && !strings.Contains(a.words, notAll) {
							t.Errorf("ORG-R13 %s of %s the page lacks %q, and does not say that something is missing; it has %q", refused, of, one, has)
						}
					}
				})
				if looked < sweep.least {
					t.Errorf("%d pages were shown with a question refused, so this looks at little", looked)
				}
			})
		})
	}
}

// TestAnOpenMessageSaysWhatNotSpamDoes: that it goes back into its form, where there is room.
// With any question refused the page still says so, or that something is missing.
func TestAnOpenMessageSaysWhatNotSpamDoes(t *testing.T) { // ORG-AC21, ORG-R14
	t.Parallel()
	h := theService(t, withContact)
	mia := h.as(h.mia, h.acme)
	session := mia.cookie("formward_session")
	look := func() answer {
		mia.hold("formward_session", session)
		return mia.get(mia.root + "/admin/quarantine?sel=zz-acme-h1")
	}
	const goes = "Restoring moves this submission back into"
	must(t, look(), http.StatusOK).saysAll(t, "ORG-AC21", goes)
	h.settled()
	h.sendsNoMore(h.acme)
	h.in(h.acme, func(s *store.Store) {
		looked := 0
		for of, q := range map[string]*dbfail.Queries{"the main database": dbfail.Watch(t, h.main.DB()), "its own": dbfail.Watch(t, s.DB())} {
			var a answer
			q.EachAloneOf(t, 0, 1, func() { a = look() }, func(refused string) {
				if a.status != http.StatusOK {
					return
				}
				looked++
				if !strings.Contains(a.words, goes) && !strings.Contains(a.words, notAll) {
					t.Errorf("ORG-AC21 %s of %s the open message does not say what \"Not spam\" does, nor that something is missing", refused, of)
				}
			})
		}
		if looked < 5 {
			t.Errorf("%d pages were shown with a question refused, so this looks at little", looked)
		}
	})
}
