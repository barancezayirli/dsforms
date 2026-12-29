package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The switch of "Made with Formward" for the organizations of the hosted service (T44 of phase 4). What
// it is on an install is in made_with_switch_test.go.

// namesOff is a plan with the switch, or without it.
func namesOff(yes bool) plan.Change { return plan.Change{OwnName: &yes} }

// oursOf is where a visitor of a form of the service lands, read there.
func (h *hosted) oursOf(form string) answer {
	h.t.Helper()
	return thanksOf(h.t, h, 700+int(h.came.Add(1)), form)
}

// TestAnOrganizationShowsTheNameUntilItIsSwitchedOff: one from before and one that is new, by an owner or
// an admin whose plan has the switch, and for that organization alone.
func TestAnOrganizationShowsTheNameUntilItIsSwitchedOff(t *testing.T) { // ACT-AC40, ACT-AC41, E42
	t.Parallel()
	h := theService(t, withContact)
	h.allows(namesOff(true))
	made := h.organizationOf(h.jon, "New one")
	for id, form := range map[string]string{h.acme: "f-acme", h.box: "f-box", made: "f-made"} {
		h.addsForm(id, store.Form{ID: form, Name: "Contact"})
	}
	stands := func(when string, want map[string]bool) {
		t.Helper()
		for form, on := range want {
			saysItOnce(t, "ACT-AC41 "+when+", "+form, h.oursOf(form), on)
		}
	}
	stands("before anybody chose", map[string]bool{"f-acme": true, "f-box": true, "f-made": true})
	h.as(h.ada, h.acme).showsName("ACT-AC40 an owner", false)
	stands("once Acme switched it off", map[string]bool{"f-acme": false, "f-box": true, "f-made": true})
	h.as(h.jon, made).namesIt("ACT-AC40 the new organization", true)
	h.as(h.ben, h.box).namesIt("ACT-AC40 the other organization", true)

	h.becomes(h.mia, h.acme, roles.Admin)
	mia := h.as(h.mia, h.acme)
	mia.namesIt("ACT-AC40 an admin sees", false)
	mia.showsName("ACT-AC40 an admin", true)
	stands("once an admin switched it on", map[string]bool{"f-acme": true})
	mia.showsName("ACT-AC40 an admin", false)
	h.startsAgain(withContact)
	h.as(h.ada, h.acme).namesIt("ACT-AC40 after a restart", false)
	stands("after a restart", map[string]bool{"f-acme": false, "f-box": true})
}

// TestThePageOfTheNameOfAnOrganization stands among the tabs of the organization, for who may change its
// name. A member has no such page, and moves nothing.
func TestThePageOfTheNameOfAnOrganization(t *testing.T) { // ACT-AC40, ORG-AC12, settings.branding.hosted
	t.Parallel()
	h := theService(t, withContact)
	h.allows(namesOff(true))
	mia := h.as(h.mia, h.acme)
	h.becomes(h.mia, h.acme, roles.Admin)
	press := switchOn(t, "ACT-AC40", mia.brandingOf())

	for role, want := range map[roles.Role][]string{roles.Owner: {"General", "Branding", "Data"}, roles.Admin: {"General", "Branding"}} {
		h.becomes(h.mia, h.acme, role)
		page := mia.brandingOf()
		main := plainly(mainOf(page))
		main.saysAll(t, "settings.branding.hosted as "+string(role), "Acme zz-acme", map[roles.Role]string{roles.Owner: "You are an owner.", roles.Admin: "You are an admin."}[role], "Branding",
			"On the thank-you page, the ready-made form and the emails to your visitors.", came, madeWith)
		main.saysNone(t, "settings.branding.hosted as "+string(role), "Settings", "Usage data", "domain", closeIt)
		for from, one := range map[string]answer{"the page of the name": page, "the first tab": mia.at("/organization")} {
			if tabs := tabsOf(t, one); !slices.Equal(tabs, want) {
				t.Errorf("settings.branding.hosted as %s %s has the tabs %q, want %q", role, from, tabs, want)
			}
		}
		if !menuHas(page, "Organization") || menuHas(page, "Settings") {
			t.Errorf("settings.branding.hosted as %s the menu is not that of an organization", role)
		}
	}

	h.becomes(h.mia, h.acme, roles.Member)
	if why := isRefusal(mia, "GET", mia.get(mia.root+theBranding)); why != "" {
		t.Errorf("ACT-AC40 a member asks for the page: %s", why)
	}
	if why := isRefusal(mia, "POST", mia.pressesSwitch(press)); why != "" {
		t.Errorf("ACT-AC40 a member presses: %s", why)
	}
	if a := mia.at("/organization"); strings.Contains(a.body, theBranding) {
		t.Error("ACT-AC40 a page leads a member to the switch")
	}
	h.as(h.ada, h.acme).namesIt("ACT-AC40 after a member pressed", true)

	// Somebody of another organization, and nobody, as for an organization that never was.
	ben := h.as(h.ben, h.box)
	for who, v := range map[string]*visitor{"of another organization": ben, "not signed in": newVisitor(t, h)} {
		if a := v.get(rootOf(h.acme) + theBranding); a.status == http.StatusOK || strings.Contains(a.body, "zz-acme") {
			t.Errorf("ORG-AC9 somebody %s is answered %d for the page of Acme", who, a.status)
		}
		if a := v.post(rootOf(h.acme)+theBranding, press.form.values); a.status == http.StatusOK || strings.Contains(a.body, "zz-acme") {
			t.Errorf("ORG-AC9 somebody %s who presses is answered %d", who, a.status)
		}
	}
	h.as(h.ada, h.acme).namesIt("ORG-AC9 after strangers pressed", true)
}

// tabsOf are the tabs of the settings on a page, in their order.
func tabsOf(t *testing.T, a answer) (names []string) {
	t.Helper()
	_, tabs, ok := strings.Cut(mainOf(a).body, `aria-label="Settings"`)
	if !ok {
		t.Fatalf("%s has no tabs", a.path)
	}
	tabs, _, _ = strings.Cut(tabs, "</nav>")
	for _, one := range strings.Split(tabs, "<a ")[1:] {
		one, _, _ = strings.Cut("<a "+one, "</a>")
		_, says := readHTML(one)
		names = append(names, says)
	}
	return names
}

// TestWithoutItInThePlanTheSwitchStaysOn: the page has the drawn box, and a press by hand is refused.
func TestWithoutItInThePlanTheSwitchStaysOn(t *testing.T) { // ACT-AC40, ACT-AC48, ACT-R23, settings.branding.plan
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.becomes(h.mia, h.acme, roles.Admin)
	h.allows(namesOff(true))
	press := switchOn(t, "ACT-AC40", h.as(h.ada, h.acme).brandingOf()) // which says off
	h.allows(namesOff(false))
	for role, who := range map[roles.Role]access.User{roles.Owner: h.ada, roles.Admin: h.mia} {
		v, item := h.as(who, h.acme), "ACT-AC40 without it in the plan, as "+string(role)
		page := v.brandingOf()
		notice(t, page, offIsNotIn).saysAll(t, item, "your own name")
		if s := switchOn(t, item, page); !s.on || !s.locked {
			t.Errorf("%s the switch is on: %v, and can't be moved: %v, want both", item, s.on, s.locked)
		}
		plainly(mainOf(page)).saysNone(t, item, closeIt)
		a := v.lands(v.post(v.root+theBranding, press.form.values))
		if a.status >= 500 || !strings.Contains(plainly(a).words, offIsNotIn) {
			t.Errorf("%s a press by hand is answered %d, and does not say %q: %.300s", item, a.status, offIsNotIn, mainOf(a).words)
		}
		saysItOnce(t, item, h.oursOf("f1"), true)
	}
	// It changed nothing that would hold later either.
	h.allows(namesOff(true))
	h.as(h.ada, h.acme).namesIt("ACT-AC40 a refused press, once the plan has it", true)
	saysItOnce(t, "ACT-AC40 a refused press, once the plan has it", h.oursOf("f1"), true)
}

// TestWhatWasChosenHoldsAgainOnceThePlanHasIt, without a click: whether the plan lost it, or an exception
// that gave it ended.
func TestWhatWasChosenHoldsAgainOnceThePlanHasIt(t *testing.T) { // ACT-R19, E12
	t.Parallel()
	yes := true
	for by, gives := range map[string]func(h *hosted, yes bool){
		"the plan": func(h *hosted, yes bool) { h.allows(namesOff(yes)) },
		"an exception": func(h *hosted, has bool) {
			if has {
				h.except(h.acme, plan.Change{OwnName: &yes})
			} else if err := h.main.EndException(h.acme); err != nil {
				h.t.Fatal(err)
			}
		},
		"an exception that is over": func(h *hosted, has bool) {
			until := h.now().AddDate(0, 0, 30)
			if !has {
				h.later(40 * 24 * time.Hour)
				return
			}
			lasts, err := plan.NewException(plan.Change{OwnName: &yes}, until)
			if err == nil {
				err = h.main.SetException(service.Exception{Organization: h.acme, Exception: lasts, Why: "a test"})
			}
			if err != nil {
				h.t.Fatal(err)
			}
		},
	} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withContact)
			h.allows(namesOff(false))
			h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
			ada := h.as(h.ada, h.acme)
			gives(h, true)
			ada.showsName("ACT-R19", false)
			saysItOnce(t, "ACT-R19 switched off", h.oursOf("f1"), false)
			gives(h, false)
			saysItOnce(t, "E12 the plan has it no more", h.oursOf("f1"), true)
			ada = h.as(h.ada, h.acme) // the sign-in may be over by then
			if s := switchOn(t, "E12", ada.brandingOf()); !s.on || !s.locked {
				t.Errorf("E12 the switch is on: %v, and can't be moved: %v, want both", s.on, s.locked)
			}
			gives(h, true)
			saysItOnce(t, "ACT-R19 the plan has it again", h.oursOf("f1"), false)
			ada.namesIt("ACT-R19 the plan has it again", false)
		})
	}
}
