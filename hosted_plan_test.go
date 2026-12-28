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

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The plan's page in the whole program, the box in each place where somebody meets a limit,
// and what waits, on every page that says it (T12 of phase 2). The numbers of the page are
// tested in internal/hosted, and the words of the box in internal/handler.

// asksUs fails unless a box leads whoever may change Acme's plan to an email about Acme, and
// tells anybody else whom to ask, with no address of ours.
func (a answer) asksUs(t *testing.T, item string, owns bool) {
	t.Helper()
	a.asksAbout(t, item, owns, "Acme%20zz-acme")
}

// asksAbout is asksUs for an organization by its name as an address has it.
func (a answer) asksAbout(t *testing.T, item string, owns bool, name string) {
	t.Helper()
	a.saysNone(t, item, "See plans", "pgrade")
	if !owns {
		plainly(a).saysAll(t, item, "Ask ada@people.example, the owner, for more.")
		if strings.Contains(a.body, contact) || strings.Contains(a.body, "mailto:") || strings.Contains(a.words, askUs) {
			t.Errorf("%s %s leads somebody who can't change the plan to the address for an owner", item, a.path)
		}
		return
	}
	if to := a.link(t, askUs); to != "mailto:"+contact+"?subject="+name {
		t.Errorf("%s %q leads to %q, want an email to %s about %s and nothing else", item, askUs, to, contact, name)
	}
}

// isThePlan says whether a place of a menu is the plan's page.
func isThePlan(place string) bool { return strings.HasPrefix(place, "Plan ") }

// everyRole does something as an owner, an admin and a member of Acme, which Mia is in turn.
// Ada stays its owner beside her.
func (h *hosted) everyRole(do func(role roles.Role, mia *visitor)) {
	h.t.Helper()
	mia := h.as(h.mia, h.acme)
	for _, role := range []roles.Role{roles.Member, roles.Admin} {
		h.becomes(h.mia, h.acme, role)
		do(role, mia)
	}
	do(roles.Owner, h.as(h.ada, h.acme))
}

// TestThePlanIsForOwnersAndAdmins: it is in their menu, below System, and a member who opens
// it by its address is told that it is not for them.
func TestThePlanIsForOwnersAndAdmins(t *testing.T) { // ORG-AC17, ORG-AC18, ORG-R9
	t.Parallel()
	h := theService(t, withContact)
	h.everyRole(func(role roles.Role, v *visitor) {
		path := v.root + "/admin/plan"
		home := v.at("")
		places, _ := menu(home)
		if in := slices.ContainsFunc(places, isThePlan); in != (role != roles.Member) {
			t.Errorf("ORG-AC17 the menu of %s has the plan: %v (%q)", role, in, places)
		}
		home.saysNone(t, "ORG-D11", "Agent skills")
		a := v.get(path)
		if role == roles.Member {
			if is := isRefusal(v, "GET", a); is != "" {
				t.Errorf("ORG-AC18 a member who opens the plan: %s", is)
			}
			a.saysNone(t, "ORG-AC18", "What you use", "The first one")
			return
		}
		if to := home.link(t, "Plan"); to != path {
			t.Errorf("ORG-AC17 the menu of %s leads to %q, want %s", role, to, path)
		}
		page := plainly(must(t, a, http.StatusOK))
		page.saysAll(t, "ORG-AC17 "+string(role), "Acme zz-acme is on the The first one plan.", "What you use", "Submissions this month", "100 forms")
		if role == roles.Owner {
			mainOf(page).asksUs(t, "ORG-R12", true)
		} else {
			mainOf(page).saysNone(t, "ORG-R12 "+string(role), askUs)
		}
	})
	if a := h.browser().get(rootOf(h.acme) + "/admin/plan"); a.status == http.StatusOK {
		t.Error("ORG-AC17 somebody who is not signed in is shown the plan")
	}
	if a := h.as(h.jon, h.box).get(rootOf(h.acme) + "/admin/plan"); a.status == http.StatusOK {
		t.Error("ORG-R6 somebody of no organization is shown the plan of Acme")
	}
}

// TestAnInstallHasNoPlan: no page, no word in its menu, and no box, however much it holds.
func TestAnInstallHasNoPlan(t *testing.T) { // ORG-AC29
	t.Parallel()
	r, s := testRouterWith(t, func(*serverDeps) {})
	v := newVisitor(t, r)
	v.signIn(v.get("/admin/login"), "admin", "admin")
	if a := v.get("/admin/plan"); a.status != http.StatusNotFound {
		t.Errorf("ORG-AC29 /admin/plan answers %d in an install, want 404", a.status)
	}
	aForm(t, s, "f1", "Contact")
	for _, path := range []string{"/admin", "/admin/forms", "/admin/forms/f1", "/admin/forms/new", "/admin/waitlists", "/admin/quarantine", "/admin/tokens"} {
		a := must(t, v.get(path), http.StatusOK)
		if places, _ := menu(a); slices.ContainsFunc(places, isThePlan) {
			t.Errorf("ORG-AC29 the menu of %s has a plan", path)
		}
		a.saysNone(t, "ORG-AC29", askUs, "are waiting", "of your plan")
		if aboutLimits.MatchString(withoutUnread(a)) {
			t.Errorf("ORG-AC29 %s speaks of %q", path, aboutLimits.FindString(withoutUnread(a)))
		}
	}
}

// TestAFullPlanSaysSoWhereAFormIsMade: whoever may make one is shown the box in place of the
// ways to a new form, and a member, who may not, is told nothing of it.
func TestAFullPlanSaysSoWhereAFormIsMade(t *testing.T) { // ORG-AC18, ORG-R11, ORG-R12, limit.reached.shapes, form.new.limit
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "zz-second", Name: "Second"})
	titles := map[bool]string{true: "You use 2 of 2 forms", false: "Acme zz-acme uses 2 of 2 forms"}
	h.allows(plan.Change{Forms: number(3)})
	h.everyRole(func(role roles.Role, v *visitor) {
		v.at("/forms").saysNone(t, "ORG-AC18 with a place left, "+string(role), "of 3 forms", askUs)
	})
	h.allows(plan.Change{Forms: number(2)})
	h.everyRole(func(role roles.Role, v *visitor) {
		pages := []string{"/forms", "/forms/new"}
		if role == roles.Member {
			v.at("/forms").saysNone(t, "ORG-AC18 a member", "of 2 forms", "for more.")
			return
		}
		for _, path := range pages {
			a := v.at(path)
			box := notice(t, a, titles[role == roles.Owner])
			box.asksUs(t, "ORG-AC18 "+path, role == roles.Owner)
			if ways := len(hrefs(mainOf(a), "New form")) + strings.Count(a.body, `href="`+v.root+`/admin/forms/new"`); ways > 0 {
				t.Errorf("ORG-AC18 %s shows %s %d ways to a new form that can only be refused", path, role, ways)
			}
			if a.formTo("/admin/forms/new") != nil {
				t.Errorf("ORG-AC18 %s has a form that can only be refused", path)
			}
		}
		if role == roles.Owner {
			notice(t, v.at("/forms"), titles[true]).saysAll(t, "ORG-AC18", "The forms you have keep working.")
		}
	})
	h.allows(plan.Change{Forms: number(1)})
	notice(t, h.as(h.ada, h.acme).at("/forms"), "You use 2 of 1 form")
}

// TestTheLastFormGoesToAColleague: whoever fills in a new one meanwhile is shown the box, and
// everything they typed. Once there is room the same page makes it.
func TestTheLastFormGoesToAColleague(t *testing.T) { // ORG-AC18, ORG-R11, form.new.limit
	t.Parallel()
	h := theService(t, withContact)
	h.allows(plan.Change{Forms: number(2)})
	ada := h.as(h.ada, h.acme)
	open := ada.at("/forms/new")
	typed := url.Values{"name": {"Söhne & \"Co\" <b>"}, "email_to": {"one@people.example"}, "redirect": {"https://site.example/thanks?a=1&b=2"},
		"webhook_url": {"https://hooks.example/x"}, "webhook_format": {"discord"}}
	at, form := ada.fills(open, "Create form", nil)
	for name, value := range typed {
		if _, there := form[name]; !there {
			t.Fatalf("the page for a new form has no field %q, but %v", name, form)
		}
		form[name] = value
	}
	h.addsForm(h.acme, store.Form{ID: "zz-colleague", Name: "By a colleague"})

	refused := ada.lands(ada.post(at, form))
	must(t, refused, http.StatusOK)
	notice(t, refused, "You use 2 of 2 forms").asksUs(t, "ORG-AC18", true)
	again, still := ada.fills(refused, "Create form", nil)
	for name, value := range typed {
		if still.Get(name) != value[0] {
			t.Errorf("ORG-AC18 in the field %q stands %q, want what was typed, %q", name, still.Get(name), value[0])
		}
	}
	if here, there := h.both(h.acme, "forms", service.AForm); here != 2 || there != 2 {
		t.Errorf("ORG-AC18 there are %d forms and %d addresses, want 2", here, there)
	}
	h.allows(plan.Change{Forms: number(3)})
	id := madeID(ada.post(again, still))
	if id == "" {
		t.Fatal("ORG-AC18 with room again the same page makes no form")
	}
	h.in(h.acme, func(s *store.Store) {
		f, err := s.GetForm(id)
		if err != nil || f.Name != typed.Get("name") || f.EmailTo != typed.Get("email_to") || f.Redirect != typed.Get("redirect") || f.WebhookURL != typed.Get("webhook_url") || f.WebhookFormat != "discord" {
			t.Errorf("ORG-AC18 the form is %+v, %v; want what was typed, %v", f, err, typed)
		}
	})
}

// TestAWaitingInviteHasAPlace: the plan's page counts it, the last place is not promised
// twice, and one that is taken back is free again.
func TestAWaitingInviteHasAPlace(t *testing.T) { // ORG-AC18, ORG-R11
	t.Parallel()
	h, _ := withMail(t)
	h.allows(plan.Change{Users: number(3)}) // Ada and Mia
	ada := h.as(h.ada, h.acme)
	ada.invites("ivy@people.example", "member").saysAll(t, "ORG-AC18", "Invite sent to")
	page := mainOf(plainly(ada.at("/plan")))
	page.saysAll(t, "ORG-AC18 plan.usage", "3 of 3", "1 invite")
	ada.sendsTo("/members/invite", url.Values{"email": {"eve@people.example"}, "role": {"member"}}).saysAll(t, "ORG-AC18", "You use 3 of 3 users", "The people you have keep their place.")
	ada.sendsTo("/members/invites/"+h.inviteOf(h.acme, "ivy@people.example").ID+"/back", nil)
	mainOf(ada.at("/plan")).saysAll(t, "ORG-AC18 plan.usage", "2 of 3")
	ada.invites("eve@people.example", "member").saysAll(t, "ORG-AC18", "Invite sent to")
}

// ---- what waits ----

// waitsSince has n messages wait for a form, or sign-ups for a waitlist, that came so many
// days ago.
func (h *hosted) waitsSince(days int, form, list string, n int) {
	h.t.Helper()
	h.waitsAt(h.acme, h.now().Add(-time.Duration(days)*24*time.Hour), fmt.Sprintf("qq-%s%s-%d", form, list, days), form, list, n)
}

// waitsAt is waitsSince for any organization, with messages that came at a moment, and whose
// ids begin as called says.
func (h *hosted) waitsAt(organization string, at time.Time, called, form, list string, n int) {
	h.t.Helper()
	h.in(organization, func(s *store.Store) {
		for i := range n {
			var err error
			if id := fmt.Sprintf("%s-%d", called, i); form != "" {
				_, err = s.TakeSubmission(store.Submission{ID: id, FormID: form, CreatedAt: at, RawData: `{"name":"qq-wanda"}`}, store.Allow(at, 0, 0, 14))
			} else {
				_, err = s.TakeEntry(store.WaitlistEntry{ID: id, WaitlistID: list, Email: id + "@waits.example", CreatedAt: at}, store.Allow(at, 0, 0, 14))
			}
			if err != nil {
				h.t.Fatal(err)
			}
		}
	})
}

// waitingDays are the rows of the list of a form's page, by day: when they came, how many,
// and until when they are kept.
func waitingDays(a answer) (rows []string) {
	for _, table := range strings.Split(a.body, "<table")[1:] {
		table, _, _ = strings.Cut("<table"+table, "</table>")
		if whole := piece(a, "a table", table); !strings.Contains(whole.words, "Came on") {
			continue
		}
		for _, row := range strings.Split(table, "<tr")[1:] {
			if one := piece(a, "a row", "<tr"+row); !strings.Contains(one.words, "Came on") {
				rows = append(rows, one.words)
			}
		}
	}
	return rows
}

// TestWhatWaitsIsSaidOnceAndAlikeEverywhere: Home and the list of the forms say it for the
// whole organization, the row of a form its own number, a form and a waitlist theirs, to each
// role; where nothing waits there is nothing.
func TestWhatWaitsIsSaidOnceAndAlikeEverywhere(t *testing.T) { // ORG-AC18, ORG-AC20, ORG-R13, ORG-D3, limit.waiting.some, .waitlist
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "zz-other", Name: "Another"})
	h.addsForm(h.acme, store.Form{ID: "zz-calm", Name: "A calm one"})
	h.everyRole(func(role roles.Role, v *visitor) {
		for _, path := range []string{"", "/forms", "/forms/zz-acme-f", "/waitlists/zz-acme-w"} {
			if words := withoutUnread(v.at(path)); aboutLimits.MatchString(words) {
				t.Errorf("ORG-AC20 nothing waits, and /admin%s speaks to %s of %q", path, role, aboutLimits.FindString(words))
			}
		}
	})
	h.waitsSince(2, "zz-acme-f", "", 3)
	h.waitsSince(1, "zz-acme-f", "", 1)
	h.waitsSince(1, "zz-other", "", 5)
	h.waitsSince(1, "", "zz-acme-w", 1)
	pages := map[string]string{"": "9 messages and 1 sign-up are waiting", "/forms": "9 messages and 1 sign-up are waiting", "/forms/zz-acme-f": "4 messages are waiting",
		"/forms/zz-other": "5 messages are waiting", "/forms/zz-calm": "", "/waitlists/zz-acme-w": "1 sign-up waits"}
	h.everyRole(func(role roles.Role, v *visitor) {
		for path, title := range pages {
			a := v.at(path)
			if title == "" {
				if words := withoutUnread(a); aboutLimits.MatchString(words) {
					t.Errorf("ORG-AC20 none wait at /admin%s, and it speaks to %s of %q", path, role, aboutLimits.FindString(words))
				}
				continue
			}
			box := notice(t, a, title)
			ofWaiting(t, box)
			box.asksUs(t, "ORG-AC20 /admin"+path, role == roles.Owner)
			if n := strings.Count(mainOf(a).words, " waiting") - strings.Count(mainOf(a).words, " waiting for you"); path == "" && n > 1 {
				t.Errorf("ORG-AC20 Home says %d times that some wait, want once: %q", n, mainOf(a).words)
			}
		}
		rows := map[string]string{}
		for _, card := range strings.Split(v.at("/forms").body, `<div class="card card-form"`)[1:] {
			_, words := readHTML(`<div class="card card-form"` + card)
			for _, form := range []string{"Quotes zz-acme", "Another", "A calm one"} {
				if strings.Contains(words, form) && rows[form] == "" {
					rows[form] = "none"
					if m := rowWaiting.FindStringSubmatch(words); m != nil {
						rows[form] = m[1]
					}
				}
			}
		}
		if is := fmt.Sprint(rows); is != "map[A calm one:none Another:5 Quotes zz-acme:4]" {
			t.Errorf("ORG-AC20 the rows of the forms tell %s that so many wait: %s", role, is)
		}
	})
}

// TestTheDaysOfWhatWaits: on the page of the form, the newest first, each with its number and
// its last day, and near the end how soon that is.
func TestTheDaysOfWhatWaits(t *testing.T) { // ORG-AC20, ORG-D3, limit.waiting.some, .close
	t.Parallel()
	h := theService(t, withContact)
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	h.clock.Store(at.UnixNano())
	for _, days := range []struct{ ago, n int }{{2, 18}, {0, 1}, {1, 3}, {27, 9}, {25, 40}} {
		h.waitsSince(days.ago, "zz-acme-f", "", days.n)
	}
	mia := h.as(h.mia, h.acme)
	a := mia.at("/forms/zz-acme-f")
	want := []string{"December 22 1 message January 22", "December 21 3 messages January 21", "December 20 18 messages January 20",
		"November 27 40 messages December 27 in 5 days", "November 25 9 messages December 25 in 3 days"}
	if is := waitingDays(a); !slices.Equal(is, want) {
		t.Errorf("limit.waiting.some the list of the days is\n%s\nwant\n%s", strings.Join(is, "\n"), strings.Join(want, "\n"))
	}
	box := plainly(notice(t, a, "71 messages are waiting"))
	if !strings.HasPrefix(strings.TrimSpace(box.reads()), "9 messages are deleted in 3 days 71 messages are waiting.") {
		t.Errorf("limit.waiting.close the box begins %q, want what is deleted as its title and then how many wait", box.reads())
	}
	if found := keptBack.FindString(a.body); found != "" {
		t.Errorf("ORG-D3 the list shows %q", found)
	}
	if other := waitingDays(mia.at("/waitlists/zz-acme-w")); len(other) > 0 {
		t.Errorf("ORG-D3 the waitlist, for which none wait, has the days %q", other)
	}
}

// TestWhenWhatWaitsCantBeReadThePageSaysSo, on the two pages that say it for all.
func TestWhenWhatWaitsCantBeReadThePageSaysSo(t *testing.T) { // ORG-AC20, ORG-R13
	t.Parallel()
	h := theService(t, withContact)
	h.puts()
	mia := h.as(h.mia, h.acme)
	for _, path := range []string{"", "/forms"} {
		mia.at(path).saysAll(t, "ORG-AC20", "2 messages and 1 sign-up are waiting")
	}
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		q := dbfail.Watch(t, s.DB())
		for _, path := range []string{"", "/forms"} {
			var a answer
			looked := 0
			q.EachAloneOf(t, 0, 1, func() { a = mia.get(mia.root + "/admin" + path) }, func(refused string) {
				looked++
				if a.status == http.StatusOK && !strings.Contains(a.words, "2 messages and 1 sign-up are waiting") && !strings.Contains(a.words, notAll) {
					t.Errorf("ORG-AC20 %s /admin%s says neither that some wait nor that something is missing: %q", refused, path, mainOf(a).words)
				}
			})
			if looked < 3 {
				t.Errorf("%d queries of /admin%s were refused, so this tests little", looked, path)
			}
		}
	})
}

// TestWhenThePlanCantBeReadHowManyWaitIsStillSaid, and that something is missing: those that
// wait are in the organization's own file. No number that is not so stands in the box.
func TestWhenThePlanCantBeReadHowManyWaitIsStillSaid(t *testing.T) { // ORG-AC20, ORG-R13
	t.Parallel()
	h := theService(t, withContact)
	h.allows(plan.Change{Messages: number(1)})
	for n := range 3 {
		thanked(t, "a message", writes(t, h, n, "/f/zz-acme-f", chrome, fmt.Sprintf("name=zz-%d&message=hello+%d", n, n)))
	}
	mia := h.as(h.mia, h.acme)
	plainly(mia.at("/forms/zz-acme-f")).saysAll(t, "ORG-AC20", "Acme zz-acme used its 1 submission of")
	h.settled()
	session := mia.cookie("formward_session")
	q, still := dbfail.Watch(t, h.main.DB()), 0
	var a answer
	q.EachAloneOf(t, 0, 1, func() {
		mia.hold("formward_session", session)
		a = mia.get(mia.root + "/admin/forms/zz-acme-f")
	}, func(refused string) {
		if a.status != http.StatusOK { // who asks, and what they may do, could not be read
			return
		}
		words := mainOf(a).words
		if whole := strings.Contains(plainly(a).words, "Acme zz-acme used its") && strings.Contains(words, "the owner, for more."); !whole {
			if still++; !strings.Contains(a.words, notAll) {
				t.Errorf("ORG-AC20 %s the box of what waits lacks something, and the form does not say so: %q", refused, words)
			}
		}
		if !strings.Contains(words, waitFor(2, "message")) {
			t.Errorf("ORG-AC20 %s the form does not say that two wait: %q", refused, words)
		} else if zero := regexp.MustCompile(`\b0 (?:of|messages)\b`).FindString(words); zero != "" {
			t.Errorf("ORG-AC20 %s the form says %q", refused, zero)
		}
	})
	if still == 0 {
		t.Error("the form is never shown without the plan, so this tests nothing")
	}
}

// TestTheHiddenPanelSaysHowManyWereHeld: the number of the month, how long it is kept, what
// "Not spam" does, and whom to ask.
func TestTheHiddenPanelSaysHowManyWereHeld(t *testing.T) { // ORG-AC21, ORG-R14, limit.release.hidden
	t.Parallel()
	h := theService(t, withContact)
	h.allows(plan.Change{Messages: number(2)})
	for n := range 3 {
		thanked(t, "a message that is held", writes(t, h, n, "/f/zz-acme-f", chrome, fmt.Sprintf("name=zz-%d&message=casino+zz-acme+zz-spam-%d", n, n)))
	}
	h.settled()
	if f := h.fate(h.acme, "zz-spam"); f != (fate{Held: 2, Hidden: 1}) {
		t.Fatalf("of three that were held it is %+v, want one hidden", f)
	}
	var id string
	h.in(h.acme, func(s *store.Store) { id = value(t, s.DB(), "SELECT id FROM submissions WHERE unread_text = 1") })
	h.everyRole(func(role roles.Role, v *visitor) {
		// The panel alone comes without the pictures, which are those of the page it is put into.
		for where, box := range map[string]answer{"the page": notice(t, v.at("/quarantine?sel="+id), hiddenTitle), "the panel": must(t, opened(v, v.root+"/admin/quarantine?sel="+id), http.StatusOK)} {
			box = plainly(box)
			box.saysAll(t, "limit.release.hidden, "+where, "Acme zz-acme held 2 messages in "+h.now().UTC().Format("January")+".", "14 days", hiddenGoes)
			box.asksUs(t, "limit.release.hidden, "+where, role == roles.Owner)
		}
	})
	h.everyRole(func(role roles.Role, v *visitor) {
		var other string
		h.in(h.acme, func(s *store.Store) {
			other = value(t, s.DB(), "SELECT id FROM submissions WHERE is_held = 1 AND unread_text = 0 ORDER BY id LIMIT 1")
		})
		v.at("/quarantine?sel="+other).saysNone(t, "ORG-R14 one that can be read, "+string(role), hiddenTitle, askUs)
	})
}

// TestAHiddenMessageIsKeptUntilItsOwnDay: the days of the plan are for those that come. One
// that was held before a change keeps the day it had, and the panel speaks of that one.
func TestAHiddenMessageIsKeptUntilItsOwnDay(t *testing.T) { // ORG-AC21, ORG-AC23, ORG-R14, limit.release.hidden
	t.Parallel()
	h := theService(t, withContact)
	h.allows(plan.Change{Messages: number(1), HeldDays: number(14)})
	id := h.heldOver()
	until := h.now().UTC().AddDate(0, 0, 14).Format("January 2")
	its := regexp.MustCompile(`\b14 days\b|\buntil ` + until + `\b`)
	days := regexp.MustCompile(`\b\d+ days?\b|\buntil [A-Z][a-z]+ \d+\b`)
	ada := h.as(h.ada, h.acme)
	reads := func(when string) string {
		t.Helper()
		box := plainly(notice(t, ada.at("/quarantine?sel="+id), hiddenTitle))
		box.saysAll(t, "limit.release.hidden "+when, hiddenGoes)
		return box.reads()
	}
	for when, change := range map[string]int{"with the days it came with": 14, "with fewer days in the plan now": 3, "with more": 60, "with none": 0} {
		h.allows(plan.Change{HeldDays: number(change)})
		words := reads(when)
		if !its.MatchString(words) {
			t.Errorf("ORG-AC23 %s the panel does not say that it is kept for 14 days or until %s: %q", when, until, words)
		}
		if other := days.FindString(its.ReplaceAllString(words, "")); other != "" {
			t.Errorf("ORG-AC23 %s the panel says %q, which is not its own time: %q", when, other, words)
		}
	}
	// One that came while the plan could not be read has no last day of its own.
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE submissions SET held_until = '' WHERE id = ?", id); err != nil {
			t.Fatal(err)
		}
	})
	if words := reads("without a day of its own"); days.MatchString(words) {
		t.Errorf("ORG-AC23 it has no last day, and the panel says %q", words)
	}
}

// TestAFormAsksForItsNewsAlone: what an email about it would take, the plan and the address of
// the form, is read when something came in, and not at every look.
func TestAFormAsksForItsNewsAlone(t *testing.T) { // ORG-AC20
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "zz-mails", Name: "Mails", EmailTo: "one@people.example"})
	h.waitsSince(1, "zz-mails", "", 1)
	mia := h.as(h.mia, h.acme)
	forms, form := mia.root+"/admin/forms", mia.root+"/admin/forms/zz-mails"
	h.letsIn(1)
	mia.get(forms)
	h.settled()
	h.sendsNoMore(h.acme)
	h.in(h.acme, func(s *store.Store) {
		main, own := dbfail.Watch(t, h.main.DB()), dbfail.Watch(t, s.DB())
		// What a page notes in the background is none of what it asks, and comes when it likes.
		main.OfTheRequestAlone()
		own.OfTheRequestAlone()
		asks := func(path string) (ofMain, ofOwn int, a answer) {
			ofOwn = own.During(nil, func() { ofMain = main.During(nil, func() { a = must(t, mia.get(path), http.StatusOK) }) })
			return ofMain, ofOwn, a
		}
		_, _, a := asks(form)
		a.saysAll(t, "ORG-AC20", "1 message moved to your inbox. The email you missed is on its way.")
		usual, _, _ := asks(forms) // who asks and what they may do, as on every page
		usually := main.Who()
		// Its own: the form, its messages, three counts, how many wait, the menu, and what came in.
		if ofMain, ofOwn, _ := asks(form); ofMain != usual || ofOwn > 8 {
			t.Errorf("ORG-AC20 where nothing came in, a form asks the main database %d questions and its own %d, want %d and 8 at most\nthe main database is asked by\n%s\nas usual by\n%s\nand its own by\n%s",
				ofMain, ofOwn, usual, strings.Join(main.Who(), "\n"), strings.Join(usually, "\n"), strings.Join(own.Who(), "\n"))
		}
	})
}
