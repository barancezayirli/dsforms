package main

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the owner's agent does to an organization, and the log of all that it does (T66 of phase 6; LCH-R11, LCH-R13,
// LCH-AC13, design E9 and E13). What follows for the customer is in hosted_suspended_test.go: a deed is one and the
// same, whoever does it. The driver is in hosted_owner_test.go.

// TestTheOwnersAgentSuspendsAndRestores: as the command does, at once, with the reason that the customer hears.
func TestTheOwnersAgentSuspendsAndRestores(t *testing.T) { // LCH-R11, LCH-AC11, design E9
	t.Parallel()
	h := theService(t, withApps)
	g, ada := h.run(), h.as(h.ada, h.acme)
	does := func(tool string, args map[string]any, want deedDone) {
		t.Helper()
		var is deedDone
		g.uses(tool, args, &is)
		isAsWritten(t, "LCH-R11 "+tool, is, want)
	}
	about := func(why string) {
		t.Helper()
		is, err := h.main.Suspended(h.acme)
		h.must(err)
		if (why == "") != is.At.IsZero() || why != "" && is.Why != why {
			t.Errorf("LCH-R11 Acme is suspended since %v, with %q; want the reason %q", is.At, is.Why, why)
		}
		if a := ada.get(ada.root + "/admin"); isSuspendedPage(a, "Acme zz-acme") != (why != "") {
			t.Errorf("LCH-R11 with the reason %q its owner is shown %d %.300s", why, a.status, a.reads())
		}
	}
	does("suspend_organization", map[string]any{"id": h.acme, "reason": "  " + itsReason + "\n"}, deedDone{ID: h.acme, Changed: true, Suspended: true})
	about(itsReason)
	does("suspend_organization", map[string]any{"id": h.acme, "reason": "Another one."}, deedDone{ID: h.acme, Changed: false, Suspended: true})
	about(itsReason)
	does("restore_organization", map[string]any{"id": h.acme}, deedDone{ID: h.acme, Changed: true})
	about("")
	does("restore_organization", map[string]any{"id": h.acme}, deedDone{ID: h.acme, Changed: false})
	about("")

	// His own too, with him as its only owner: running the service is no right of that organization.
	does("suspend_organization", map[string]any{"id": h.box, "reason": itsReason}, deedDone{ID: h.box, Changed: true, Suspended: true})
	g.works("with the owner's own organization suspended,")
	if p := g.app.renews(g.Refresh); p.status != http.StatusOK {
		t.Errorf("LCH-R9 with the owner's own organization suspended his agent renews its access: %d %q", p.status, p.said)
	} else {
		g.pair = p
	}
	does("restore_organization", map[string]any{"id": h.box}, deedDone{ID: h.box, Changed: true})
}

// TestTwoSuspendAtOnce: one of them does it, both are told that it is so, and the log has both.
func TestTwoSuspendAtOnce(t *testing.T) { // LCH-R11, LCH-R13, design E9
	t.Parallel()
	h := theService(t, withOwner)
	g, from := h.run(), len(h.lines(0))
	const many = 6
	said := make(chan string, many)
	for n := range many {
		go func() {
			a := g.asksAt(forTheOwner, g.Access, "suspend_organization", map[string]any{"id": h.acme, "reason": fmt.Sprintf("Reason %d.", n)})
			said <- a
		}()
	}
	did := 0
	for range many {
		if a := support.Within(t, answersSoon, said, "the answer to one of several who suspend it"); strings.Contains(a, `"changed":true`) {
			did++
		} else if !strings.Contains(a, `"suspended":true`) {
			t.Errorf("LCH-R11 E9 one of several who suspend it at once is answered %.300s", a)
		}
	}
	ends := map[string]int{}
	for _, line := range h.lines(from) {
		ends[line[strings.LastIndex(line, "|")+1:]]++
	}
	if want := map[string]int{service.EndDone: 1, service.EndAlready: many - 1}; did != 1 || !maps.Equal(ends, want) {
		t.Errorf("LCH-R11 E9 %d of %d did it, and the log has the ends %v, want %v", did, many, ends, want)
	}
}

// TestAReasonThatNoCustomerCanBeToldIsRefused, and one is needed. It goes into our emails, in which there is no link
// that somebody else could have had the agent write.
func TestAReasonThatNoCustomerCanBeToldIsRefused(t *testing.T) { // LCH-R11
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	was := h.asItStands()
	for what, reason := range map[string]any{
		"none": nil, "an empty one": "", "blanks": " \t\n ", "what nobody sees": "\u200b\u2060\ufeff", "a number": 7, "a list": []string{itsReason},
		"an address with a scheme": "Read https://evil.example/a first.", "in capitals": "Read HTTPS://EVIL.EXAMPLE first.", "another scheme": "Read ftp://evil.example first.",
		"www": "Read www.evil.example first.", "a bare domain": "Read evil.example first.", "a bare domain with a path": "Read evil.example/pay first.", "a domain at the end": "Read evil.example",
		"an email address": "Write to a@evil.example.", "a domain with a hidden sign": "Read evil\u200b.\u200bexample first.", "a domain with a wide full stop": "Read evil\u3002example first.",
		"what turns the line": "It sent \u202espam", "a sign that ends": "It sent\x00 spam", "far too long": strings.Repeat("It sent spam. ", 2000),
	} {
		args := map[string]any{"id": h.acme}
		if reason != nil {
			args["reason"] = reason
		}
		told := g.refused("with "+what+" for a reason", "suspend_organization", args)
		if _, wrong := service.ReasonToTell(fmt.Sprint(reason)); reason != nil && wrong != nil && !errors.Is(wrong, service.ErrNoReason) && !strings.Contains(told, wrong.Error()) {
			t.Errorf("LCH-R11 with %s for a reason it is told %.300s, want the words of the command: %q", what, told, wrong)
		}
		if strings.Contains(told, "evil") {
			t.Errorf("LCH-R11 with %s for a reason it is told %.300s, which repeats it", what, told)
		}
		if now := h.asItStands(); now != was {
			t.Fatalf("LCH-R11 with %s for a reason there is\n%s\nof\n%s", what, now, was)
		}
	}
	// And those that only look like one.
	for _, reason := range []string{"It sent spam, e.g. on the 1st.", "Dr. Smith complained.", "3.5 of 4 were spam...", "M\u00fcller & S\u00f6hne: 50% spam!", strings.Repeat("It sent spam to people. ", 16)} {
		var is deedDone
		g.uses("suspend_organization", map[string]any{"id": h.acme, "reason": reason}, &is)
		now, err := h.main.Suspended(h.acme)
		h.must(err)
		if !is.Changed || now.Why != strings.TrimSpace(reason) {
			t.Errorf("LCH-R11 suspended with %q it is told %q", reason, now.Why)
		}
		h.restores(h.acme)
	}
}

// aLimit are the arguments that are taken, with some of them changed: nil leaves one out.
func (h *hosted) aLimit(change map[string]any) map[string]any {
	args := map[string]any{"id": h.acme, "limits": map[string]any{"messages": 5000}, "last_day": h.now().UTC().AddDate(0, 0, 10).Format(time.DateOnly), "why": "They asked for more."}
	for name, value := range change {
		if args[name] = value; value == nil {
			delete(args, name)
		}
	}
	return args
}

// TestOtherLimitsHoldUntilTheirLastDay, each of them, and what isn't named stays as the plan has it.
func TestOtherLimitsHoldUntilTheirLastDay(t *testing.T) { // LCH-R11
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	all := map[string]any{"forms": 11, "users": 12, "messages": 13, "held_days": 15, "emails": 16, "agents": false, "twenty": false, "freebie": false, "own_name": false}
	want := map[string]plan.Change{
		"forms": {Forms: number(11)}, "users": {Users: number(12)}, "messages": {Messages: number(13)}, "held_days": {HeldDays: number(15)}, "emails": {Emails: number(16)},
		"agents": {Agents: ptrTo(false)}, "twenty": {Twenty: ptrTo(false)}, "freebie": {Freebie: ptrTo(false)}, "own_name": {OwnName: ptrTo(false)},
	}
	for name, value := range all {
		var is struct {
			ID      string  `json:"id"`
			Limits  mayHave `json:"limits"`
			LastDay string  `json:"last_day"`
		}
		args := h.aLimit(map[string]any{"limits": map[string]any{name: value}, "drop_others": true})
		g.uses("set_limits", args, &is)
		has, err := h.main.Exceptions()
		h.must(err)
		if len(has) != 1 || has[0].Organization != h.acme || has[0].Why != "They asked for more." || has[0].LastDay.Format(time.DateOnly) != args["last_day"] {
			t.Fatalf("LCH-R11 with other %s there are these: %+v", name, has)
		}
		isAsWritten(t, "LCH-R11 what was given with "+name, has[0].Change, want[name])
		if is.ID != h.acme || is.LastDay != args["last_day"] {
			t.Errorf("LCH-R11 with other %s it is answered %+v", name, is)
		}
		o := g.looksAt(h.acme)
		isAsWritten(t, "LCH-R11 what it may now, as is told", is.Limits, o.Limits)
		if o.OtherLimits == nil {
			t.Fatalf("LCH-R11 with other %s none is shown apart", name)
		}
		// Nothing but this one is said to be its own: whoever sets others gives this one again, and no other.
		l := o.OtherLimits.mayHave
		isAsWritten(t, "LCH-R11 shown apart with other "+name, plan.Change{Forms: l.Forms, Users: l.Users, Messages: l.Messages, HeldDays: l.HeldDays, Emails: l.Emails, Agents: l.Agents, Twenty: l.Twenty, Freebie: l.Freebie, OwnName: l.OwnName}, want[name])
		if o.OtherLimits.LastDay != args["last_day"] {
			t.Errorf("LCH-R11 other %s are said to hold until %q", name, o.OtherLimits.LastDay)
		}
	}
	// They end early by another last day, and tomorrow is the first that is taken. What is nothing is a number: no message more.
	tomorrow := h.now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	g.uses("set_limits", h.aLimit(map[string]any{"limits": map[string]any{"messages": 0}, "last_day": tomorrow, "drop_others": true}), nil)
	if is := g.looksAt(h.acme); is.Limits.Messages == nil || *is.Limits.Messages != 0 || is.OtherLimits == nil || is.OtherLimits.LastDay != tomorrow || is.OtherLimits.Messages == nil || *is.OtherLimits.Messages != 0 {
		t.Errorf("LCH-R11 with none until tomorrow it says %+v", is)
	}
	for _, one := range g.tools() {
		if one.Name == "set_limits" && !(strings.Contains(one.Description, "early") && strings.Contains(one.Description, "new last day")) {
			t.Errorf("LCH-R11 set_limits doesn't say that other limits end early by a new last day: %q", one.Description)
		}
	}
	h.later(48 * time.Hour)
	g = h.run()
	if is := g.looksAt(h.acme); is.Limits.Messages == nil || *is.Limits.Messages != 100 || is.OtherLimits != nil {
		t.Errorf("LCH-R11 the day after it says %+v, want what the plan has", is)
	}
}

// TestOtherLimitsWithoutAnEndAreRefused, and all else that the command refuses.
func TestOtherLimitsWithoutAnEndAreRefused(t *testing.T) { // LCH-R11
	t.Parallel()
	h := theService(t, withOwner)
	leaving, err := h.main.CreateOrganization("Leaving soon", h.jon.ID)
	h.must(err)
	h.must(h.main.DeleteOrganization(leaving.ID, "Leaving soon", h.jon.ID))
	g := h.run()
	was := h.asItStands()
	one := func(name string, value any) map[string]any {
		return map[string]any{"limits": map[string]any{name: value}}
	}
	for what, change := range map[string]map[string]any{
		"no last day": {"last_day": nil}, "an empty last day": {"last_day": ""}, "today": {"last_day": h.now().UTC().Format(time.DateOnly)}, "yesterday": {"last_day": h.now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)}, "a day that there isn't": {"last_day": "2031-02-30"},
		"a day in other words": {"last_day": "next week"}, "a day with a time": {"last_day": "2031-02-03T04:05:06Z"}, "a number for a day": {"last_day": 20310203}, "never": {"last_day": "9999999-01-01"},
		"no limits": {"limits": nil}, "limits with nothing in them": {"limits": map[string]any{}}, "a limit that is null": one("messages", nil), "a list of limits": {"limits": []int{1}},
		"a limit that there isn't": one("price", 0), "one that there is, with one that there isn't": {"limits": map[string]any{"messages": 1, "plan": "x"}},
		"below nothing": one("messages", -1), "a part of one": one("messages", 1.5), "a number in words": one("messages", "many"), "more than a number holds": one("messages", 1e30),
		"held for longer than anything is": one("held_days", 3651), "a number for yes": one("agents", 1),
		"a yes in words": {"drop_others": "yes"}, "no reason": {"why": nil}, "a reason of blanks": {"why": " \t"},
		"no organization": {"id": nil}, "one that never was": {"id": "00000000-0000-4000-8000-000000000000"}, "one that is being deleted": {"id": leaving.ID}, "its name": {"id": "Acme zz-acme"},
	} {
		if told := g.refused(what, "set_limits", h.aLimit(change)); strings.Contains(strings.ToLower(told), "sql") || strings.Contains(told, "did not work") {
			t.Errorf("LCH-R11 with %s it is told %.300s, want what is wrong with it", what, told)
		}
		if now := h.asItStands(); now != was {
			t.Fatalf("LCH-R11 with %s there is\n%s\nof\n%s", what, now, was)
		}
	}
	for _, tool := range []string{"suspend_organization", "restore_organization"} {
		for what, id := range map[string]string{"one that never was": "00000000-0000-4000-8000-000000000000", "one that is being deleted": leaving.ID, "none": "", "its name": "Acme zz-acme"} {
			g.refused(what, tool, map[string]any{"id": id, "reason": itsReason}) // restore has no reason, which is refused too
			g.refused(what, tool, map[bool]map[string]any{true: {"id": id, "reason": itsReason}, false: {"id": id}}[tool == "suspend_organization"])
		}
	}
	if now := h.asItStands(); now != was {
		t.Errorf("LCH-R11 there is\n%s\nof\n%s", now, was)
	}
}

// ---- the log ----

var aWord = regexp.MustCompile(`^[a-z][a-z_ ]{2,39}$`)

// TestEveryUseOfAToolIsInTheLog, worked or not: one line for each, with who, which agent of theirs, what, about which
// organization and how it ended, and nothing else.
func TestEveryUseOfAToolIsInTheLog(t *testing.T) { // LCH-R13, LCH-AC13, design E13
	t.Parallel()
	h := theService(t, withApps)
	g, looks, stops := h.runBy(h.ben, mayLook, mayStop, mayAskToDelete), h.runBy(h.ben, mayLook), h.runBy(h.ben, mayStop)
	names := map[string]string{} // of a tool, in the log
	line := func(what string, by *ownersAgent, tool string, args map[string]any, about, end string) (agent string) {
		t.Helper()
		from := len(h.lines(0))
		must(t, h.speaks(forTheOwner, by.Access, toolCall(t, tool, args)), http.StatusOK)
		is := h.lines(from)
		if len(is) != 1 {
			t.Errorf("LCH-R13 %s: %s leaves the lines %q, want one", what, tool, is)
			return ""
		}
		f := strings.Split(is[0], "|")
		if len(f) != 5 || f[0] != h.ben.ID || f[1] == "" || !aWord.MatchString(f[2]) || f[3] != about || f[4] != end {
			t.Errorf("LCH-R13 %s: %s leaves the line %q, want one by %s and an agent, about %q, that ended %q", what, tool, is[0], h.ben.ID, about, end)
			return ""
		}
		if known := names[tool]; known != "" && known != f[2] {
			t.Errorf("LCH-R13 %s: %s stands in the log as %q, and before as %q", what, tool, f[2], known)
		}
		names[tool] = f[2]
		return f[1]
	}

	agents := map[string]bool{}
	about := func(tool string) string {
		if toolsOfTheOwner[tool].args(h)["id"] != nil {
			return h.acme
		}
		return ""
	}
	// In this order each deed is done.
	for _, tool := range []string{"find_organizations", "find_accounts", "service_status", "look_for_misuse", "get_organization", "suspend_organization", "restore_organization", "set_limits", askTool} {
		args := toolsOfTheOwner[tool].args(h)
		agents[line("it worked", g, tool, args, about(tool), service.EndDone)] = true
		without := map[string]*ownersAgent{mayLook: stops, mayStop: looks, mayAskToDelete: stops}[toolsOfTheOwner[tool].right]
		if other := line("without the right", without, tool, args, about(tool), service.EndRefused); agents[other] {
			t.Errorf("LCH-R13 two agents of the owner's stand in the log as one, %q", other)
		}
		wrong := maps.Clone(args)
		if wrong == nil {
			wrong = map[string]any{}
		}
		wrong["zz-more"] = true
		line("with an argument that there isn't", g, tool, wrong, about(tool), service.EndRefused)
		if args["id"] != nil {
			args["id"] = "00000000-0000-4000-8000-000000000000"
			line("for one that isn't there", g, tool, args, "", service.EndNotThere)
			args["id"] = "zz Acme zz-acme"
			line("for a name", g, tool, args, "", service.EndNotThere)
		}
	}
	if len(slices.Compact(slices.Sorted(maps.Values(names)))) != len(toolsOfTheOwner) {
		t.Errorf("LCH-R13 the tools stand in the log as %q, want each by a word of its own", names)
	}
	line("suspended", g, "suspend_organization", toolsOfTheOwner["suspend_organization"].args(h), h.acme, service.EndDone)
	line("suspended already", g, "suspend_organization", toolsOfTheOwner["suspend_organization"].args(h), h.acme, service.EndAlready)
	line("without a reason", g, "suspend_organization", map[string]any{"id": h.acme}, h.acme, service.EndRefused)
	line("with a link", g, "suspend_organization", map[string]any{"id": h.acme, "reason": "Read evil.example"}, h.acme, service.EndRefused)
	line("without a last day", g, "set_limits", h.aLimit(map[string]any{"last_day": nil}), h.acme, service.EndRefused)
	line("a tool that there isn't", g, "delete_organization", map[string]any{"id": h.acme}, "", service.EndRefused)
	line("a tool by a name that is one of a person", g, "zz-made-up@people.example", nil, "", service.EndRefused)

	// The agent is the same once its access was renewed.
	g.pair = g.app.renews(g.Refresh)
	agents[line("renewed", g, "service_status", nil, "", service.EndDone)] = true
	if len(agents) != 1 {
		t.Errorf("LCH-R13 one agent of the owner's stands in the log as %v", agents)
	}
	for _, one := range h.lines(0) {
		for _, never := range []string{"zz", "@", "Acme", "evil", itsReason, "Runner", "week more", "asked for more", "by email", forTheOwner} {
			if strings.Contains(one, never) {
				t.Errorf("LCH-R13 the log has %q in %q, want ids and words of its own alone", never, one)
			}
		}
	}

	// A stranger's try is nobody's deed.
	from := len(h.lines(0))
	for _, token := range []string{"", "fwd_zz", h.token(h.ada, h.acme), h.token(h.ben, h.box)} {
		if a := h.speaks(forTheOwner, token, toolCall(t, "suspend_organization", map[string]any{"id": h.acme, "reason": itsReason})); a.status != http.StatusUnauthorized && a.status != http.StatusNotFound {
			t.Errorf("LCH-R9 a stranger who suspends Acme is answered %d", a.status)
		}
	}
	if more := h.lines(from); len(more) > 0 {
		t.Errorf("LCH-R13 a stranger's tries leave the lines %q", more)
	}
}

// TestWithoutItsLineNothingIsDone: where the log can't be written, no tool answers anything or does anything, and none
// can change or empty the log.
func TestWithoutItsLineNothingIsDone(t *testing.T) { // LCH-R13, LCH-AC13, design E13
	t.Parallel()
	h := theService(t, withOwner)
	g := h.runBy(h.ben, mayLook, mayStop, mayAskToDelete)
	g.works("while the log can be written,")
	was, before := h.asItStands(), h.lines(0)
	h.exec("CREATE TRIGGER zz_full BEFORE INSERT ON service_log BEGIN SELECT RAISE(ABORT, 'zz the disk is full'); END")
	for _, tool := range slices.Sorted(maps.Keys(toolsOfTheOwner)) {
		told := g.refused("while the log can't be written", tool, toolsOfTheOwner[tool].args(h))
		if strings.Contains(told, "zz") || strings.Contains(told, h.acme) || strings.Contains(told, h.ada.ID) {
			t.Errorf("LCH-R13 while the log can't be written %s is told %.300s", tool, told)
		}
	}
	if now := h.asItStands(); now != was || !slices.Equal(h.lines(0), before) {
		t.Errorf("LCH-R13 without a line in the log there is\n%s\nof\n%s", now, was)
	}
	h.exec("DROP TRIGGER zz_full")
	for _, tool := range slices.Sorted(maps.Keys(toolsOfTheOwner)) {
		g.uses(tool, toolsOfTheOwner[tool].args(h), nil)
	}
	if now := h.lines(0); len(now) != len(before)+len(toolsOfTheOwner) || !slices.Equal(now[:len(before)], before) {
		t.Errorf("LCH-R13 the log has %q, want what it had, %q, and a line for each of %d tools", now, before, len(toolsOfTheOwner))
	}
}

// TestADatabaseThatFailsLeavesNothingHalfDone: each query of a deed refused once, by itself and with all after it. It
// is done with its line in the log, or not at all, and no answer tells what the database said.
func TestADatabaseThatFailsLeavesNothingHalfDone(t *testing.T) { // LCH-R11, LCH-R13
	t.Parallel()
	for tool, end := range map[string]string{"suspend_organization": service.EndDone, "set_limits": service.EndDone} {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withOwner)
			g := h.run()
			g.works("before,")
			h.settled()
			kept, q := dbfail.Keep(t, h.main.DB()), dbfail.Watch(t, h.main.DB())
			was, from := h.asItStands(), len(h.lines(0))
			said := answer{}
			q.Each(t, func() { said = h.speaks(forTheOwner, g.Access, toolCall(t, tool, toolsOfTheOwner[tool].args(h))) }, func(refused string) {
				lines, now := h.lines(from), h.asItStands()
				if done := len(lines) == 1 && strings.HasSuffix(lines[0], "|"+end); done != (now != was) {
					t.Errorf("LCH-R13 with %s, %s leaves the lines %q and\n%s\nof\n%s", refused, tool, lines, now, was)
				}
				if low := strings.ToLower(said.body); strings.Contains(low, "sql") || strings.Contains(said.body, dbfail.Word) {
					t.Errorf("LCH-R13 with %s, %s is answered %.300s", refused, tool, said.body)
				}
				kept.Back()
			})
		})
	}
}
