package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// What a form gives, on the hosted service: a key is of one organization, a plan has freebies or
// has not, and a file is only read from who may give it (T41 of phase 4). The rest is as on an
// install (freebie_thanks_test.go).

// gives has a form of an organization give a file.
func (h *hosted) gives(id, form, name string, content []byte) {
	h.t.Helper()
	h.in(id, func(s *store.Store) { givesFile(h.t, s, form, name, content) })
}

// hasFreebies says whether the plan of everybody has freebies from now on.
func (h *hosted) hasFreebies(yes bool) {
	h.t.Helper()
	h.allows(plan.Change{Freebie: &yes})
}

// gotOne is what those got whose message to an organization has a word in it.
func (h *hosted) gotOne(id, word string) (got string) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		got = value(h.t, s.DB(), `SELECT coalesce(group_concat(g.on_page || ' on the page, ' || (SELECT count(*) FROM runs r WHERE r.submission_id = g.submission_id AND r.kind = 'freebie') || ' by email'), 'nothing')
			FROM gifts g JOIN submissions m ON m.id = g.submission_id WHERE instr(m.data, ?) > 0`, word)
	})
	return got
}

func TestAKeyOpensTheGiftOfOneOrganization(t *testing.T) { // ACT-AC33, ACT-AC32
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsForm(h.box, store.Form{ID: "f9", Name: "Contact"})
	ours, theirs := someBytes(700<<10), someBytes(500<<10)
	h.gives(h.acme, "f1", "ours.pdf", ours)
	h.gives(h.box, "f9", "theirs.pdf", theirs)
	v, path, page := isGiven(t, h, 1, "f1", elif)
	other, at, _ := isGiven(t, h, 2, "f9", elif)
	if !strings.Contains(page.words, "ours.pdf") || strings.Contains(page.body, h.acme) || strings.Contains(page.words, "zz-acme") {
		t.Errorf("ACT-AC33 the page says %q, or names the organization", page.words)
	}
	isDownload(t, "ACT-AC33 the file of the one", v.get(path+"/file"), "ours.pdf", ours)
	isDownload(t, "ACT-AC33 the file of the other", other.get(at+"/file"), "theirs.pdf", theirs)

	key, never := freebieKeyOf(t, "ACT-AC33", path), strings.Repeat("b", len(freebieKeyOf(t, "ACT-AC33", path)))
	crossed, unknown := v.get("/f/f9/thanks/"+key), v.get("/f/f9/thanks/"+never)
	isPlain(t, "ACT-AC33 the key of one at a form of the other", crossed, true)
	if differs := sameAnswer(withoutKey(crossed, key), withoutKey(unknown, never)); differs != "" {
		t.Errorf("ACT-AC33 a key of another organization can be told from one that nobody has: %s", differs)
	}
	if differs := sameAnswer(v.get("/f/f9/thanks/"+key+"/file"), v.get("/f/f9/thanks/"+never+"/file")); differs != "" {
		t.Errorf("ACT-AC33 and so can its file: %s", differs)
	}
	// A form that was deleted, one that never was, and a waitlist.
	h.in(h.box, func(s *store.Store) {
		if err := s.DeleteForm("f9"); err != nil {
			t.Fatal(err)
		}
	})
	for _, end := range []string{"/thanks", "/thanks/" + key, "/thanks/" + key + "/file"} {
		gone, was := v.get("/f/f9"+end), v.get("/f/never-was"+end)
		if gone.status != http.StatusNotFound || sameAnswer(gone, was) != "" {
			t.Errorf("ACT-AC33 %s of a deleted form is %d, and not as of one that never was: %s", end, gone.status, sameAnswer(gone, was))
		}
	}
}

// TestAPlanThatLosesTheFreebieTakesNoneBack that was given.
func TestAPlanThatLosesTheFreebieTakesNoneBack(t *testing.T) { // ACT-R16, design E12
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	content := []byte("a list")
	h.hasFreebies(true)
	h.gives(h.acme, "f1", "list.pdf", content)
	v, path, _ := isGiven(t, h, 1, "f1", elif+"+zz-first")

	h.hasFreebies(false)
	if a := v.get(path); !strings.Contains(a.words, "list.pdf") {
		t.Errorf("ACT-R16 the plan lost the freebie, and the page that was given says %q", a.words)
	}
	isDownload(t, "ACT-R16 the plan lost the freebie, and what was given", v.get(path+"/file"), "list.pdf", content)
	later, a := fillsIn(t, h, 2, "f1", chrome, elif+"+zz-later")
	if a.status != http.StatusFound {
		t.Fatalf("ACT-R16 a message after it is answered %d", a.status)
	}
	isPlain(t, "ACT-R16 who comes after it is lost", later.get(a.to), true)
	if _, a := fillsIn(t, h, 3, "f1", asJSON, elif+"+zz-later"); a.status != http.StatusOK || strings.Contains(a.body, "list.pdf") {
		t.Errorf("ACT-R16 a program after it is told %d %q", a.status, a.body)
	}
	owner := h.as(h.ada, h.acme)
	if page := owner.get(owner.root + itsFreebie); page.status != http.StatusOK || !strings.Contains(page.words, "A freebie is not in your plan") || !strings.Contains(page.words, "list.pdf") {
		t.Errorf("ACT-R16 the section is %d and says %q, want that it is not in the plan, and what is kept", page.status, mainOf(page).words)
	}

	h.hasFreebies(true)
	h.behind.Round(context.Background())
	h.settled()
	if got := h.gotOne(h.acme, "zz-later"); got != "nothing" {
		t.Errorf("ACT-R16 the freebie is back, and who came without it got %s, want nothing later", got)
	}
	if got := h.gotOne(h.acme, "zz-first"); got != "1 on the page, 1 by email" {
		t.Errorf("ACT-R16 who came before got %s", got)
	}
	if _, _, page := isGiven(t, h, 4, "f1", elif); !strings.Contains(page.words, "list.pdf") {
		t.Errorf("ACT-R16 who comes once it is back gets %q", page.words)
	}
	// 30 days are 30 days, whatever the plan.
	h.hasFreebies(false)
	h.clock.Add(int64(29 * 24 * time.Hour))
	if a := v.get(path); !strings.Contains(a.words, "list.pdf") {
		t.Errorf("ACT-R16 after 29 days the page that was given says %q", a.words)
	}
	h.clock.Add(int64(2 * 24 * time.Hour))
	if a := v.get(path); strings.Contains(a.words, "list.pdf") || !regexp.MustCompile(askedAgain).MatchString(a.words) {
		t.Errorf("ACT-AC33 after 31 days the page that was given says %q", a.words)
	}
}

// TestWhileThePlanCanNotBeReadTheFreebieWaits: who came before keeps theirs, and who comes
// meanwhile sees the plain page, and gets it by email when the plan can be read again.
func TestWhileThePlanCanNotBeReadTheFreebieWaits(t *testing.T) { // ACT-R16, design E13
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.hasFreebies(true)
	h.gives(h.acme, "f1", "list.pdf", []byte("a list"))
	v, path, _ := isGiven(t, h, 1, "f1", elif)
	h.settled()
	if _, err := h.main.DB().Exec("ALTER TABLE plans RENAME TO zz_plans"); err != nil {
		t.Fatal(err)
	}
	if a := v.get(path); !strings.Contains(a.words, "list.pdf") {
		t.Errorf("ACT-R16 the plan can't be read, and the page that was given says %q", a.words)
	}
	isDownload(t, "ACT-R16 the plan can't be read, and what was given", v.get(path+"/file"), "list.pdf", []byte("a list"))
	meanwhile, a := fillsIn(t, h, 2, "f1", chrome, elif+"+zz-meanwhile")
	if a.status != http.StatusFound {
		t.Fatalf("ACT-R16 a message meanwhile is answered %d", a.status)
	}
	at := a.to
	isPlain(t, "ACT-R16 who comes while the plan can't be read", meanwhile.get(at), false)
	owner := h.as(h.ada, h.acme)
	if page := owner.get(owner.root + itsFreebie); strings.Contains(page.words, "not in your plan") {
		t.Errorf("ACT-R16 the plan can't be read, and the section says that it lacks something: %q", mainOf(page).words)
	}
	h.settled()
	if _, err := h.main.DB().Exec("ALTER TABLE zz_plans RENAME TO plans"); err != nil {
		t.Fatal(err)
	}
	h.behind.Round(context.Background())
	h.settled()
	if got := h.gotOne(h.acme, "zz-meanwhile"); got != "0 on the page, 1 by email" {
		t.Errorf("ACT-R16 the plan can be read again, and who came meanwhile got %s, want it by email", got)
	}
	isPlain(t, "design E29 the page of who came meanwhile", meanwhile.get(at), true)
}

// TestWhoWaitsOverTheLimitSeesThePlainPage: as whoever is held or trapped does, and gets the
// freebie by email once there is room.
func TestWhoWaitsOverTheLimitSeesThePlainPage(t *testing.T) { // ACT-AC33, design E2, E29
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.hasFreebies(true)
	h.gives(h.acme, "f1", "list.pdf", []byte("a list"))
	h.allows(plan.Change{Messages: number(1)})
	isGiven(t, h, 1, "f1", elif)
	h.counts("at the limit", h.acme, service.Tally{Accepted: 1})
	for _, accept := range []string{chrome, asJSON} {
		answers, pages := map[string]answer{}, map[string]answer{}
		for n, what := range []string{"waiting", "held", "trapped"} {
			typed := map[string]string{"waiting": "email=ada@example.com&message=zz-waits", "held": spam + "zz-spam&email=ada@example.com", "trapped": elif + "&_honeypot=x"}[what]
			v, a := fillsIn(t, h, 10*len(accept)+n, "f1", accept, typed)
			at := a.to
			if accept == asJSON {
				at = strings.TrimPrefix(toldTheProgram(t, "ACT-AC33 "+what, a).Thanks, site)
			}
			key := freebieKeyOf(t, "ACT-AC33 "+what, at)
			answers[what], pages[what] = withoutKey(a, key), withoutKey(v.get(at), key)
			if key != "" {
				answers[what].header.Set("Location", strings.ReplaceAll(a.to, key, "KEY"))
				answers[what] = withoutKeyIn(answers[what], key)
			}
		}
		isPlain(t, "ACT-AC33 who waits", pages["waiting"], true)
		for _, what := range []string{"held", "trapped"} {
			if differs := sameAnswer(answers["waiting"], answers[what]); differs != "" {
				t.Errorf("ACT-AC33 who waits can be told from who is %s: %s", what, differs)
			}
			if differs := sameAnswer(pages["waiting"], pages[what]); differs != "" {
				t.Errorf("ACT-AC33 the page of who waits can be told from that of who is %s: %s", what, differs)
			}
		}
	}
	if got := h.gotOne(h.acme, "zz-waits"); got != "nothing" {
		t.Errorf("ACT-AC33 who waits got %s already", got)
	}
	h.allows(plan.Change{Messages: number(100)})
	h.behind.Round(context.Background())
	h.settled()
	if got, want := h.gotOne(h.acme, "zz-waits"), "0 on the page, 1 by email,0 on the page, 1 by email"; got != want {
		t.Errorf("design E29 let in later, the two who waited got %s, want %s", got, want)
	}
}

// withoutKeyIn is an answer that leads to a page, as it is for every key.
func withoutKeyIn(a answer, key string) answer {
	a.to = strings.ReplaceAll(a.to, key, "KEY")
	return a
}

// TestThePlanSaysWhetherTheFreebieGoesByEmail, as drawn, and where to see the plans.
func TestThePlanSaysWhetherTheFreebieGoesByEmail(t *testing.T) { // ACT-AC33, form.freebie.plan
	t.Parallel()
	h, _ := withMail(t)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.hasFreebies(true)
	h.gives(h.acme, "f1", "list.pdf", []byte("a list"))
	owner := h.as(h.ada, h.acme)
	const lacks, both = "Email is not in your plan, so the freebie shows only on the thank-you page.", "The visitor gets it on the thank-you page and by email."
	with := must(t, owner.get(owner.root+itsFreebie), http.StatusOK)
	if !strings.Contains(with.words, both) || strings.Contains(with.words, lacks) {
		t.Errorf("ACT-AC33 with emails in the plan the section says %q", mainOf(with).words)
	}
	h.allows(plan.Change{Emails: number(0)})
	without := must(t, owner.get(owner.root+itsFreebie), http.StatusOK)
	if strings.Contains(without.words, both) || !strings.Contains(without.words, lacks) || strings.Contains(without.words, "SMTP_HOST") {
		t.Errorf("ACT-AC33 without emails in the plan the section says %q", mainOf(without).words)
	}
	_, _, page := isGiven(t, h, 1, "f1", elif)
	if strings.Contains(strings.ToLower(page.words), "email") {
		t.Errorf("ACT-AC33 without emails in the plan the page of thanks says %q", page.words)
	}
}

// TestOnlyWhoMayGiveHasAFileRead: 10 MB of anybody else are refused as everywhere, and not read.
func TestOnlyWhoMayGiveHasAFileRead(t *testing.T) { // ACT-AC32, ORG-AC16, design §3
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.hasFreebies(true)
	head, tail := around(chosen("file", "list.pdf", ""), wordsOfIt("file")...)
	fromHome := fromHere["its own page"]
	signedOut := newVisitor(t, h)
	signedOut.root = rootOf(h.acme)
	stranger := h.as(h.ben, h.box)
	stranger.root = rootOf(h.acme)
	type sender struct {
		v      *visitor
		says   map[string]string
		status int // 0 for a refusal as a member hears it
	}
	senders := map[string]sender{
		"a member":                        {h.as(h.mia, h.acme), fromHome, 0},
		"somebody of another":             {stranger, fromHome, http.StatusNotFound},
		"somebody signed out":             {signedOut, fromHome, -1},
		"an owner, at a form of no one's": {h.as(h.ada, h.acme), fromHome, http.StatusNotFound},
	}
	for from, says := range fromElsewhere {
		if says["Host"] == "" {
			senders["an owner, from "+from] = sender{h.as(h.ada, h.acme), says, http.StatusForbidden}
		}
	}
	for who, one := range senders {
		path := one.v.root + itsFreebie
		if who == "an owner, at a form of no one's" {
			path = one.v.root + "/admin/forms/never-was/freebie"
		}
		body := everyByte(t, head, tenMegabytes, tail)
		a := one.v.savesAs(path, inPartsType, body, one.says)
		wrong := ""
		switch one.status {
		case 0:
			wrong = isRefusal(one.v, "POST", a)
		case -1:
			if a.status != http.StatusFound && a.status != http.StatusSeeOther || !strings.Contains(a.to, "/login") {
				wrong = "it does not lead to the sign-in page"
			}
		default:
			if a.status != one.status {
				wrong = fmt.Sprintf("want %d", one.status)
			}
		}
		if wrong != "" {
			t.Errorf("ACT-AC32 10 MB of %s: %d to %q: %s", who, a.status, a.to, wrong)
		}
		if body.read > mostRead {
			t.Errorf("ACT-AC32 10 MB of %s: %d bytes are read", who, body.read)
		}
	}
	h.in(h.acme, func(s *store.Store) {
		if got := givenBy(t, s, "f1"); got != "none" {
			t.Errorf("ACT-AC32 somebody who may not gave %.100q", got)
		}
	})
	owner := h.as(h.ada, h.acme)
	if a := owner.savesAs(owner.root+itsFreebie, inPartsType, everyByte(t, head, tenMegabytes, tail), fromHome); a.status != http.StatusFound || a.to != owner.root+itsFreebie {
		t.Errorf("ACT-AC32 10 MB of an owner: %d to %q %.300q, want them saved", a.status, a.to, mainOf(a).words)
	}
}

// TestAnOrganizationPutBackGivesAsBefore: every byte, and to the keys of before.
func TestAnOrganizationPutBackGivesAsBefore(t *testing.T) { // ACT-AC39
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.hasFreebies(true)
	content := someBytes(tenMegabytes)
	h.gives(h.acme, "f1", "list.pdf", content)
	v, path, _ := isGiven(t, h, 1, "f1", elif)
	h.settled()
	p, backups := h.beside()
	given := h.copies(p, backups)
	h.in(h.acme, func(s *store.Store) {
		if err := s.RemoveFreebie("f1"); err != nil {
			t.Fatal(err)
		}
	})
	if a := v.get(path); !strings.Contains(a.words, notGiven) {
		t.Errorf("ACT-AC33 removed, the page says %q", a.words)
	}
	h.settled()
	p.command(t, "org", "restore", h.acme, given)
	h.behind.LookAtChanges(context.Background())
	if a := v.get(path); !strings.Contains(a.words, "list.pdf") {
		t.Errorf("ACT-AC39 put back, the page of a key from before says %q", a.words)
	}
	isDownload(t, "ACT-AC39 put back, the file of a key from before", v.get(path+"/file"), "list.pdf", content)
	if _, at, _ := isGiven(t, h, 2, "f1", elif); at == path {
		t.Error("ACT-AC39 who comes after it has the key of who came before")
	}
}
