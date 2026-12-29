package main

import (
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The switch of "Made with Formward" on an install (T44 of phase 4). That of an organization is in
// hosted_made_with_switch_test.go, and where the name stands in made_with_test.go.

// TestAnInstallShowsNoNameUntilItIsSwitchedOn, whether it is new or was only updated. Switched on it
// stays so over a restart and an update.
func TestAnInstallShowsNoNameUntilItIsSwitchedOn(t *testing.T) { // ACT-AC40, ACT-AC41, E42
	t.Parallel()
	for from, version := range map[string]string{"a new one": "", "one of v1.1.0": "v1.1.0", "one of v1.3.0": "v1.3.0"} {
		t.Run(from, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "own.db")
			if version != "" {
				readOld(t, version).copyTo(t, version+".db", path)
			}
			n := namingAt(t, path)
			aForm(t, n.s, "f1", "Contact")
			stands := func(when string, on bool) {
				t.Helper()
				n.v.namesIt("ACT-AC40 "+when, on)
				saysItOnce(t, "ACT-AC41 "+when, n.lands("f1"), on)
			}
			stands("before anybody chose", false)
			n.startsAgain()
			stands("before anybody chose, started again", false)
			n.v.showsName("ACT-AC40 switched on", true)
			stands("switched on", true)
			n.startsAgain()
			stands("switched on, started again", true)
			n.startsAgain()
			n.v.showsName("ACT-AC40 switched off", false)
			n.startsAgain()
			stands("switched off, started again", false)
		})
	}
}

// TestThePageOfTheNameOnAnInstall has the words of the picture, and what a visitor sees as the switch
// stands. It says nothing of a plan, and has no tab of what is not there yet.
func TestThePageOfTheNameOnAnInstall(t *testing.T) { // ACT-AC40, ACT-R23, settings.branding.on, .off
	t.Parallel()
	n := newNaming(t)
	for _, on := range []bool{false, true, false} {
		n.v.showsName("ACT-AC40", on)
		page := n.v.brandingOf()
		main := plainly(mainOf(page))
		main.saysAll(t, "settings.branding", "Settings", "Branding", "On the thank-you page, the ready-made form and the emails to your visitors.", came)
		// The switch is called by the name, and the preview has it only where the page has.
		if shown, plain := strings.Count(main.words, madeWith), strings.Contains(main.words, closeIt); shown != map[bool]int{false: 1, true: 2}[on] || plain == on {
			t.Errorf("settings.branding switched on: %v, the page has the name %d times, and %q: %v", on, shown, closeIt, plain)
		}
		main.saysNone(t, "ACT-R23 on an install", "plan", "Upgrade", "Organization", "Usage data", "domain")
		if places, _ := menu(page); !slices.Contains(places, "Settings "+theBranding) {
			t.Errorf("settings.branding the menu does not lead there: %q", places)
		}
		if s := switchOn(t, "settings.branding", page); s.locked {
			t.Error("ACT-R23 on an install the switch can't be moved")
		}
	}
	if a := newVisitor(t, n.r).get(theBranding); !strings.HasPrefix(a.to, "/admin/login") {
		t.Errorf("ACT-AC40 somebody who is not signed in is answered %d, to %q", a.status, a.to)
	}
}

// TestAPressSaysWhatTheNameShallBe: of two who have the page and press "off" the second changes nothing,
// and so do many at once. An older page that says "on" switches on.
func TestAPressSaysWhatTheNameShallBe(t *testing.T) { // ACT-R19
	t.Parallel()
	n := newNaming(t)
	other := as(t, n.r, n.s, "admin")
	toOn := switchOn(t, "ACT-R19", n.v.brandingOf())
	n.v.showsName("ACT-R19", true)
	mine, theirs := switchOn(t, "ACT-R19", n.v.brandingOf()), switchOn(t, "ACT-R19", other.brandingOf())
	for who, press := range map[string]func() answer{"the first": func() answer { return n.v.pressesSwitch(mine) }, "the second": func() answer { return other.pressesSwitch(theirs) }} {
		if a := n.v.lands(press()); a.status != http.StatusOK {
			t.Errorf("ACT-R19 %s is answered %d", who, a.status)
		}
		n.v.namesIt("ACT-R19 after "+who+" pressed off", false)
	}
	n.v.pressesSwitch(toOn)
	n.v.namesIt("ACT-R19 after a press of an older page, which said on", true)
	var both sync.WaitGroup
	for range 4 {
		one := as(t, n.r, n.s, "admin")
		both.Go(func() { one.post(theBranding, mine.form.values) })
	}
	both.Wait()
	n.v.namesIt("ACT-R19 after four pressed off at once", false)
	saysItOnce(t, "ACT-R19", n.lands("f1"), false)
}

// TestAPressThatSaysNothingChangesNothing: a value that is neither, none at all.
func TestAPressThatSaysNothingChangesNothing(t *testing.T) { // ACT-AC40
	t.Parallel()
	n := newNaming(t)
	for _, on := range []bool{false, true} {
		n.v.showsName("ACT-AC40", on)
		s := switchOn(t, "ACT-AC40", n.v.brandingOf())
		with := func(value string) url.Values {
			out := url.Values{}
			for name := range s.form.values {
				out.Set(name, value)
			}
			return out
		}
		for what, form := range map[string]url.Values{"nothing": {}, "an empty value": with(""), "zz": with("zz"), "a long one": with(strings.Repeat("on", 5000)), "code": with(`<script>alert(1)</script>`)} {
			if a := n.v.post(theBranding, form); a.status < 400 || a.status > 499 {
				t.Errorf("ACT-AC40 a press that says %s is answered %d, to %q, want a refusal", what, a.status, a.to)
			}
			n.v.namesIt("ACT-AC40 after a press that says "+what, on)
		}
	}
}
