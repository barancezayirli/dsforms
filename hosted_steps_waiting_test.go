package main

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// A step that waits for a person, on the hosted service: who may turn it on, for whom, and what an
// address of somebody outside is asked (T52 of phase 5; TAG-R6, TAG-AC9, design E9 and E10; drawn as
// form.action.waiting.no, but for the address: ACT-R5 stands above the picture). The driver is in
// steps_waiting_test.go.
//
//	/admin/forms/{form}/freebie/turn-on   that a link waits, for a member of the service, who opens
//	                                      no page of the freebie; it leads whoever may turn it on there

const notYours = "Nothing goes there yet. An owner or an admin of your organization can turn it on."

// asksToBeOn is a step of Acme that waits, the page of it as an owner sees it, and how it stands.
func (h *hosted) asksToBeOn(form, tag, one string) (at string, was store.Step) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) { was = theStepOf(h.t, s, form, agentAdds(h.t, s, form, tag, one)) })
	return "/admin/forms/" + form + "/after/" + was.ID + "/turn-on", was
}

// waitsStill fails unless the step waits as it was.
func (h *hosted) waitsStill(where string, was store.Step) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) { stillWaits(h.t, where, s, was) })
}

// TestWhoMayTurnAStepOn: an owner and an admin, who see the whole address. A member sees what waits, as the
// list says it of a step that is on, and that somebody else can.
func TestWhoMayTurnAStepOn(t *testing.T) { // TAG-AC9, TAG-R6, E9, form.action.waiting.no
	t.Parallel()
	h, box, said := goesOut(t, 100)
	h.everyRole(func(role roles.Role, v *visitor) {
		at, was := h.asksToBeOn("f1", "", "webhook "+ordersHook)
		page := plainly(must(t, v.get(v.root+at), http.StatusOK))
		page.saysAll(t, "TAG-AC9 to an "+string(role), "Send to a webhook", everyField, "Added by "+formBuilder, "When "+atHour(was.AddedAt))
		if role == roles.Member {
			page.saysAll(t, "form.action.waiting.no", notYours, "Goes to hooks.example.net, ends in ders")
			showsNoPart(t, "ACT-R5", "a member's page", page.body, ordersHook, "/orders")
			page.saysNone(t, "form.action.waiting.no", doYouKnow)
			if got := buttonsOf(mainOf(page)); len(got) != 0 {
				t.Errorf("form.action.waiting.no a member has the buttons %q", got)
			}
			// What the page of an owner sends.
			ada := h.as(h.ada, h.acme)
			path, form := ada.fills(must(t, ada.get(ada.root+at), http.StatusOK), turnItOn, nil)
			for what, to := range map[string]string{"turns it on": path, "removes it": strings.TrimSuffix(path, "/turn-on") + "/remove"} {
				if is := isRefusal(v, "POST", v.post(to, form)); is != "" {
					t.Errorf("TAG-AC9 a member %s: %s", what, is)
				}
				h.waitsStill("a member "+what, was)
			}
			return
		}
		page.saysAll(t, "form.action.waiting", doYouKnow, "Goes to "+ordersHook)
		page.saysNone(t, "form.action.waiting", notYours)
		done := v.lands(v.press(page, turnItOn, nil))
		h.in(h.acme, func(s *store.Store) {
			if now := theStepOf(t, s, "f1", was.ID); !now.On || now.Waits || !strings.Contains(notices(done), ordersTurned) {
				t.Errorf("TAG-AC9 an %s turns it on: %+v, and the list says %q", role, now, notices(done))
			}
		})
		if !strings.HasPrefix(done.path, v.root+"/admin/forms/f1/after") {
			t.Errorf("TAG-AC9 an %s lands on %s", role, done.path)
		}
	})
	h.settled()
	if n := len(newLetters(box)); n != 0 || said() != "" {
		t.Errorf("TAG-R6 with no message %d emails went, and the chat was told %q", n, said())
	}
}

// TestAMemberReadsNoWholeAddressOfWhatWaits, of any kind of step, in no part of what a page is made of, whichever
// way they ask for it. What they read of a chat and of a webhook is what the list says of one that is on.
func TestAMemberReadsNoWholeAddressOfWhatWaits(t *testing.T) { // ACT-R5, TAG-AC9, E9
	t.Parallel()
	h, _, _ := goesOut(t, 100)
	h.becomes(h.mia, h.acme, roles.Member)
	mia, ada := h.as(h.mia, h.acme), h.as(h.ada, h.acme)
	for step, tc := range map[string]struct {
		title, says string
		never       []string
	}{
		"webhook https://hooks.example.net/zz-secret/9f3k":            {"Send to a webhook", "Goes to hooks.example.net, ends in 9f3k", []string{"zz-secret", "/9f3k"}},
		"webhook https://zz-user:zz-word@hooks.example.net/in?k=9f3k": {"Send to a webhook", "Goes to hooks.example.net, ends in 9f3k", []string{"zz-user", "zz-word", "k=9f3k"}},
		"webhook https://zz-short.example":                            {"Send to a webhook", "Goes to Ends in mple", []string{"zz-short"}},
		"slack https://hooks.slack.example/services/T0/zz-secret9f3k": {"Post to Slack", "Goes to hooks.slack.example, ends in 9f3k", []string{"services/T0", "zz-secret", "t9f3k"}},
		"discord https://discord.example/api/zz-hook/zz-token9f3k":    {"Post to Discord", "Goes to discord.example, ends in 9f3k", []string{"zz-hook", "zz-token", "n9f3k"}},
		"email zz-out@zz-people.example":                              {"Send an email", "", []string{"zz-out@", "zz-out@zz-people.example"}},
		"page https://zz-shop.example/zz-own/thanks":                  {"Show a page", "", []string{"zz-shop.example/zz-own", "zz-own"}},
	} {
		tag := "sales lead"
		if strings.HasPrefix(step, "page ") {
			tag = "" // which can't be for one
		}
		at, was := h.asksToBeOn("f1", tag, step)
		_, whole, _ := strings.Cut(step, " ")
		never := append(tc.never, whole)
		path, form := ada.fills(must(t, ada.get(ada.root+at), http.StatusOK), turnItOn, nil)
		page := plainly(must(t, mia.get(mia.root+at), http.StatusOK))
		page.saysAll(t, "ACT-R5 "+step, tc.title, tc.says, notYours)
		for how, asks := range map[string]func() answer{
			"opened":           func() answer { return page },
			"as a piece":       func() answer { return opened(mia, mia.root+at) },
			"with a question":  func() answer { return mia.get(mia.root + at + "?" + url.Values{"kind": {"zz"}}.Encode()) },
			"by its own page":  func() answer { return mia.get(strings.TrimSuffix(mia.root+at, "/turn-on")) },
			"the list":         func() answer { return mia.get(mia.root + "/admin/forms/f1/after") },
			"pressed":          func() answer { return mia.post(path, nil) },
			"pressed with all": func() answer { return mia.post(path, form) },
			"saved": func() answer {
				return mia.post(strings.TrimSuffix(path, "/turn-on"), url.Values{"target": {"https://zz-typed.example"}})
			},
		} {
			a := asks()
			for _, one := range []answer{a, mia.lands(a)} {
				text := one.body + "\n" + html.UnescapeString(one.body) + "\n" + one.to + "\n" + fmt.Sprint(one.header)
				showsNoPart(t, "ACT-R5", step+", "+how+", at "+one.path, text, never...)
			}
		}
		h.waitsStill(step, was)
		h.in(h.acme, func(s *store.Store) {
			if err := s.RemoveStep(was.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestAMemberReadsThatALinkWaitsAndNotWhich, wherever they go in the organization. Whoever may turn it on is led to
// the page that has all of it.
func TestAMemberReadsThatALinkWaitsAndNotWhich(t *testing.T) { // ACT-R5, TAG-R6, E9, E12
	t.Parallel()
	const waits, given = "https://files.example.net/zz-lists/zz9f3k?for=zz-you#zz-prices", "https://boxworks.example/zz-old"
	h, _, _ := goesOut(t, 100)
	h.in(h.acme, func(s *store.Store) {
		givesLink(t, s, "f1", given, "The guide")
		linkWaits(t, s, "f1", waits)
	})
	at := itsFreebie + "/turn-on"
	none := func(where string, a answer) {
		t.Helper()
		showsNoPart(t, "ACT-R5", where, a.body+"\n"+html.UnescapeString(a.body)+"\n"+a.to+"\n"+fmt.Sprint(a.header), "files.example.net", "zz-lists", "zz9f3k", "zz-you", "zz-prices", "zz-old")
	}
	h.everyRole(func(role roles.Role, v *visitor) {
		a := v.get(v.root + at)
		if role != roles.Member {
			if page := v.lands(a); page.path != v.root+itsFreebie || page.buttonOf(turnItOn) == nil || !strings.Contains(plainly(page).reads(), waits) {
				t.Errorf("E12 an %s is led to %s, with the buttons %q", role, page.path, buttonsOf(mainOf(page)))
			}
			return
		}
		page := plainly(must(t, a, http.StatusOK))
		page.saysAll(t, "ACT-R5 a link that waits", notYours, "Added by "+formBuilder)
		if !regexp.MustCompile(`(?i)\blink\b`).MatchString(mainOf(page).reads()) {
			t.Errorf("ACT-R5 a member is not told that it is a link that waits: %q", mainOf(page).reads())
		}
		if got := buttonsOf(mainOf(page)); len(got) != 0 {
			t.Errorf("ACT-R5 a member has the buttons %q", got)
		}
		none("the page of a link that waits", a)
		ada := h.as(h.ada, h.acme)
		gift := must(t, ada.get(ada.root+itsFreebie), http.StatusOK)
		for _, button := range []string{turnItOn, dropIt} {
			path, form := ada.fills(gift, button, nil)
			got := v.post(path, form)
			none(button, got)
			if is := isRefusal(v, "POST", got); is != "" {
				t.Errorf("TAG-AC9 a member presses %q: %s", button, is)
			}
		}
		none("the page of the freebie", v.get(v.root+itsFreebie))
		eachPageOf(t, v, func(path string) bool { return strings.HasPrefix(path, v.root+"/") }, func(path, _ string, a answer) { none(path, a) })
		h.in(h.acme, func(s *store.Store) {
			if got := waitsAt(t, s, "f1"); got != waits {
				t.Errorf("TAG-R6 after a member was there %q waits", got)
			}
		})
	})

	// With none that waits there is nothing to say, and nothing of what is given.
	h.in(h.acme, func(s *store.Store) {
		if err := s.DropLink("f1"); err != nil {
			t.Fatal(err)
		}
	})
	h.becomes(h.mia, h.acme, roles.Member)
	mia := h.as(h.mia, h.acme)
	a := mia.get(mia.root + at)
	for _, page := range []answer{a, mia.lands(a)} {
		if none("with none that waits", page); page.status >= 500 || strings.Contains(page.words, notYours) {
			t.Errorf("ACT-R5 with none that waits a member gets %d, %q", page.status, mainOf(page).words)
		}
	}
	if a := mia.get(mia.root + "/admin/forms/zz-never/freebie/turn-on"); a.status != http.StatusNotFound {
		t.Errorf("ORG-AC9 of a form that is not there: %d, want 404", a.status)
	}
}

// TestAMemberSeesNoAddressOfAStepThatIsOn, also by the address where it waited (ACT-AC10).
func TestAMemberSeesNoAddressOfAStepThatIsOn(t *testing.T) { // TAG-AC9, ACT-R5
	t.Parallel()
	h, _, _ := goesOut(t, 100)
	h.becomes(h.mia, h.acme, roles.Member)
	mia := h.as(h.mia, h.acme)
	at, was := h.asksToBeOn("f1", "", "webhook https://hooks.example.net/zz-secret/9f3k")
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.TurnOn(was); err != nil {
			t.Fatal(err)
		}
	})
	a := mia.get(mia.root + at)
	for _, page := range []answer{a, mia.lands(a)} {
		if page.status >= 500 {
			t.Errorf("TAG-AC9 %s answers %d", page.path, page.status)
		}
		showsNoPart(t, "ACT-AC10", "a member at "+page.path, page.body, "hooks.example.net", "zz-secret", "9f3k")
	}
}

// TestWhoMayNoLongerTurnItOn: the page is open, and the right, or the place in the organization, is
// gone by the press.
func TestWhoMayNoLongerTurnItOn(t *testing.T) { // TAG-AC9, TAG-R6
	t.Parallel()
	for what, loses := range map[string]func(h *hosted){
		"a member now": func(h *hosted) { h.becomes(h.mia, h.acme, roles.Member) },
		"no longer in it": func(h *hosted) {
			ada := h.as(h.ada, h.acme)
			ada.removes(h.mia)
		},
		"signed out": func(h *hosted) {
			if _, err := h.main.DB().Exec("DELETE FROM sessions WHERE user_id = ?", h.mia.ID); err != nil {
				h.t.Fatal(err)
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, _, _ := goesOut(t, 100)
			h.becomes(h.mia, h.acme, roles.Admin)
			mia := h.as(h.mia, h.acme)
			at, was := h.asksToBeOn("f1", "", "webhook "+ordersHook)
			page := must(t, mia.get(mia.root+at), http.StatusOK)
			path, form := mia.fills(page, turnItOn, nil)
			loses(h)
			a := mia.post(path, form)
			h.waitsStill(what, was)
			if a.status >= 500 || strings.Contains(notices(a), itIsOn) {
				t.Errorf("TAG-AC9 %s: %d, and it says %q", what, a.status, notices(a))
			}
			if is := isRefusal(mia, "POST", a); what == "a member now" && is != "" {
				t.Errorf("TAG-AC9 %s: %s", what, is)
			}
		})
	}
}

// TestALinkFromAnotherSiteTurnsNothingOn: neither what another site sends, nor an address that is only
// opened, which at an install is all that a link can do.
func TestALinkFromAnotherSiteTurnsNothingOn(t *testing.T) { // TAG-AC9, TAG-R6
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Quote request")
	agentAdds(t, s, "f1", "", "webhook "+ordersHook)
	owner := admin(t, r)
	path, form := owner.fills(owner.looksAt("f1", 1), turnItOn, nil)
	owner.get(path + "?" + form.Encode())
	if all, err := s.Steps("f1"); err != nil || len(all) != 1 || !all[0].Waits || all[0].On {
		t.Errorf("TAG-R6 an install, opened with all that the button sends: the steps are %+v, %v", all, err)
	}

	h, _, _ := goesOut(t, 100)
	at, was := h.asksToBeOn("f1", "", "webhook "+ordersHook)
	h.in(h.acme, func(s *store.Store) { linkWaits(t, s, "f1", newGuide) })
	ada := h.as(h.ada, h.acme)
	bothWait := func(what string) {
		t.Helper()
		h.waitsStill(what, was)
		h.in(h.acme, func(s *store.Store) {
			if got := waitsAt(t, s, "f1"); got != newGuide {
				t.Errorf("TAG-R6 %s: the link that waits is %q", what, got)
			}
		})
	}
	gift := must(t, ada.get(ada.root+itsFreebie), http.StatusOK)
	for _, one := range []struct {
		page   answer
		button string
	}{
		{must(t, ada.get(ada.root+at), http.StatusOK), turnItOn},
		{gift, turnItOn},
		{gift, dropIt},
	} {
		path, form := ada.fills(one.page, one.button, nil)
		for what, says := range fromElsewhere {
			if a := ada.postSaying(says, path, form); a.status != http.StatusForbidden {
				t.Errorf("TAG-AC9 %s, from %s: %d, want 403", path, what, a.status)
			}
			bothWait(path + " from " + what)
		}
		if a := ada.get(path + "?" + form.Encode()); a.status != http.StatusOK && a.status != http.StatusFound && a.status != http.StatusMethodNotAllowed {
			t.Errorf("TAG-R6 %s opened with all that the button sends: %d", path, a.status)
		}
		bothWait(path + " opened with all that the button sends")
	}
	for _, page := range []answer{must(t, ada.get(ada.root+at), http.StatusOK), gift} {
		path, form := ada.fills(page, turnItOn, nil)
		ada.postSaying(fromHere["its own page"], path, form)
	}
	h.in(h.acme, func(s *store.Store) {
		if !theStepOf(t, s, "f1", was.ID).On || waitsAt(t, s, "f1") != "" {
			t.Error("TAG-AC9 from their own pages they are not turned on")
		}
	})
}

// TestAWaitingStepOfAnotherIsNotThere, for whoever sends what its own page would.
func TestAWaitingStepOfAnotherIsNotThere(t *testing.T) { // TAG-AC9, ORG-AC9
	t.Parallel()
	h, _, _ := goesOut(t, 100)
	h.addsForm(h.box, store.Form{ID: "f3", Name: "Theirs"})
	at, was := h.asksToBeOn("f1", "", "webhook "+ordersHook)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	_, form := ada.fills(must(t, ada.get(ada.root+at), http.StatusOK), turnItOn, nil)
	for _, path := range []string{ben.root + at, ada.root + at, ben.root + strings.Replace(at, "/f1/", "/f3/", 1)} {
		for how, asks := range map[string]func() answer{
			"opened":    func() answer { return ben.get(path) },
			"turned on": func() answer { return ben.post(path, form) },
		} {
			a := asks()
			page := a
			if a.to != "" {
				page = ben.lands(a)
			}
			if !notHere(a) && !notHere(page) {
				t.Errorf("ORG-AC9 %s is %s by somebody of another organization: %d, and it says %.300q", path, how, page.status, mainOf(page).words)
			}
			showsNoPart(t, "ORG-AC9", path+" "+how, a.body+page.body, "hooks.example.net", formBuilder)
			h.waitsStill(how+" at "+path, was)
		}
	}
}

// TestAnAddressOutsideIsAskedOnceAPersonTurnsItOn, as it is asked today, and never before: whoever
// holds a token could have links sent to strangers else.
func TestAnAddressOutsideIsAskedOnceAPersonTurnsItOn(t *testing.T) { // TAG-R6, E10, ORG-AC36
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	at, was := w.asksToBeOn(form, "", "email "+stranger)
	page := plainly(must(t, ada.get(ada.root+at), http.StatusOK))
	its := strings.TrimSuffix(at, "/turn-on")
	for _, path := range []string{its + "/send-link", its} {
		ada.lands(ada.post(ada.root+path, url.Values{"target": {stranger}}))
	}
	w.message(form, "zz-before.")
	w.runs()
	if n := w.to(stranger); n != 0 {
		t.Fatalf("E10 while it waits %d emails went to %s", n, stranger)
	}
	w.waitsStill("with its link asked for", was)

	done := w.honest(func() answer { return ada.press(page, turnItOn, nil) }, ada)
	if n := w.to(stranger); n != 1 {
		t.Fatalf("E10 turned on, %d emails went to %s, want the link: the list says %q", n, stranger, notices(done))
	}
	asSaid(t, "E10", "the list once it is on", notices(done), itIsOn, claims+stranger)
	notSaid(t, "E10", "the list once it is on", notices(done), "New messages go to")
	if open := ada.opensStep(form, 1); open.buttonOf(sendAgain) == nil {
		t.Errorf("E10 the page of the step says %.500s", mainOf(open).reads())
	}
	w.message(form, "zz-meanwhile.")
	if n := w.told("zz-meanwhile."); n != 0 {
		t.Errorf("E10 before the yes %d emails tell of a message", n)
	}
	w.saysYes(w.link(stranger, 1))
	w.message(form, "zz-after.")
	if n := w.told("zz-after."); n != 1 {
		t.Errorf("E10 after the yes %d emails tell of a message, want one", n)
	}
	// Pressed again on the page that stayed open: no second link.
	n := w.to(stranger)
	ada.lands(ada.press(page, turnItOn, nil))
	if now := w.to(stranger); now != n {
		t.Errorf("E10 a second press sends %d emails more", now-n)
	}
}

// TestASaidNoStaysANo: the address had enough of these emails, and an agent and a press change nothing.
func TestASaidNoStaysANo(t *testing.T) { // TAG-R6, E10, ACT-AC47
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	w.agreed(ada, stranger, "first")
	w.message("first", "zz-one.")
	w.ends(w.newest(stranger))
	form := w.form(w.acme, "quotes")
	at, _ := w.asksToBeOn(form, "", "email "+stranger)
	n := w.to(stranger)
	done := plainly(ada.lands(ada.press(must(t, ada.get(ada.root+at), http.StatusOK), turnItOn, nil)))
	w.message(form, "zz-two.")
	if got := w.told("zz-two."); got != 0 || w.to(stranger) != n {
		t.Errorf("E10 after the no %d emails tell of a message, and %d went there", got, w.to(stranger)-n)
	}
	notSaid(t, "E10", "the list once it is on", notices(done), "New messages go to", claims)
}

// TestTwentyIsNotTurnedOnWithoutThePlan: it waits on, and says why.
func TestTwentyIsNotTurnedOnWithoutThePlan(t *testing.T) { // TAG-AC9, TAG-R6, ACT-R23
	t.Parallel()
	h, tw := withTwenty(t)
	h.twentyOf(h.acme, "f1", h.ada, tw, func(c *crm) {
		c.connects(c.Key)
		id := agentAdds(t, c.s, "f1", "", "twenty")
		if err := c.s.RemapStep(id, store.MapTo([]store.Mapped{{From: "email", To: store.ToEmail}})); err != nil {
			t.Fatal(err)
		}
		was := theStepOf(t, c.s, "f1", id)
		page := c.v.looksAt("f1", 1)
		h.plansTwenty(false)
		c.Forget()
		a := plainly(c.v.lands(c.v.press(page, turnItOn, nil)))
		stillWaits(t, "without the plan", c.s, was)
		if !strings.Contains(a.reads(), noTwenty) || strings.Contains(a.reads(), itIsOn) {
			t.Errorf("TAG-AC9 without the plan it says %.500s", mainOf(a).reads())
		}
		if n := len(c.Requests()); n != 0 {
			t.Errorf("ACT-AC48 without the plan Twenty is asked %d times", n)
		}
		h.plansTwenty(true)
		c.v.lands(c.v.press(page, turnItOn, nil))
		if !theStepOf(t, c.s, "f1", id).On {
			t.Error("TAG-AC9 once the plan has it again it can't be turned on")
		}
	})
}

// TestAnAdminRunsAStepForATag on the service, and a member does not (the page is in steps_for_tag_test.go).
func TestAnAdminRunsAStepForATag(t *testing.T) { // TAG-AC4, TAG-R3
	t.Parallel()
	h, _, _ := goesOut(t, 100)
	h.becomes(h.mia, h.acme, roles.Admin)
	mia := h.as(h.mia, h.acme)
	h.addsForm(h.box, store.Form{ID: "f3", Name: "Theirs"})
	h.in(h.box, func(s *store.Store) { tagged(t, s, "f3", "b1", "zz-theirs") })
	h.in(h.acme, func(s *store.Store) { tagged(t, s, "f1", "a1", "support") })
	list := mia.theList("f1")
	at := slices.IndexFunc(listOf(list), func(one onList) bool { return one.title == "Post to Slack" })
	page := mia.opensStep("f1", at+1)
	page.saysAll(t, "TAG-AC4", usedHere+"support.")
	page.saysNone(t, "TAG-AC4", "zz-theirs")
	path, form := mia.runFor(page, saveAction, onlyTagged, "Sales lead", nil)
	mia.lands(mia.post(path, form))
	tagOf := func() (tag string) {
		h.in(h.acme, func(s *store.Store) {
			all, err := s.Steps("f1")
			if err != nil {
				t.Fatal(err)
			}
			tag = all[at].OnlyTag
		})
		return tag
	}
	if got := tagOf(); got != "sales lead" {
		t.Errorf("TAG-AC4 an admin saves the step for %q", got)
	}
	h.becomes(h.mia, h.acme, roles.Member)
	_, everybody := mia.runFor(page, saveAction, everyOne, "", nil)
	if is := isRefusal(mia, "POST", mia.post(path, everybody)); is != "" || tagOf() != "sales lead" {
		t.Errorf("TAG-R3 a member saves the step for every message: %s, and it is for %q", is, tagOf())
	}
}
