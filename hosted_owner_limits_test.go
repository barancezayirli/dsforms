package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// The other limits that an organization has already, as the owner's agent sets new ones (T71 of phase 6; LCH-R11). New
// ones replace them, and three of four talks with a small model lost some that way, and said that nothing else had
// changed: planning/qa/phase-6/t71/agents/third. So a call that would lose one is refused before anything is done.

const setsLimits = "set_limits"

// isGiven gives an organization other limits as the command does, in place of all it had.
func (h *hosted) isGiven(id string, c plan.Change, last time.Time) {
	h.t.Helper()
	h.must(h.main.SetException(service.Exception{Organization: id, Exception: plan.Exception{Change: c, LastDay: last}, Why: "By command."}))
}

// theirs are the other limits that are kept of an organization.
func (h *hosted) theirs(id string) (e service.Exception) {
	h.t.Helper()
	all, err := h.main.Exceptions()
	h.must(err)
	if i := slices.IndexFunc(all, func(one service.Exception) bool { return one.Organization == id }); i >= 0 {
		return all[i]
	}
	return e
}

// wouldLose is what it is told of the limits that a call leaves out.
func wouldLose(limits, until string) string {
	return "It already has other limits: " + limits + " until " + until + ". Name them again to keep them, or set drop_others." +
		" All of them then end on the last_day that you give: if that is another day, tell the person first."
}

// TestALimitThatWouldBeLostIsRefused: each of the nine, by the name under which it is given again. Nothing is changed,
// and the log has the refusal. With a yes it goes.
func TestALimitThatWouldBeLostIsRefused(t *testing.T) { // LCH-R11, LCH-R13, LCH-AC10
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	last := h.now().UTC().AddDate(0, 0, 200)
	until := last.Format(time.DateOnly)
	forms, messages := map[string]any{"forms": 3}, map[string]any{"messages": 4000}
	for _, one := range []struct {
		kept  plan.Change
		named string // as it is told
		asks  map[string]any
	}{
		{plan.Change{Forms: number(12)}, "12 forms", messages},
		{plan.Change{Users: number(13)}, "13 users", messages},
		{plan.Change{Messages: number(14)}, "14 messages", forms},
		{plan.Change{Messages: number(0)}, "0 messages", forms}, // none at all is a limit, too
		{plan.Change{HeldDays: number(15)}, "15 held_days", messages},
		{plan.Change{Emails: number(16)}, "16 emails", messages},
		{plan.Change{Agents: ptrTo(false)}, "agents false", messages},
		{plan.Change{Twenty: ptrTo(true)}, "twenty true", messages},
		{plan.Change{Freebie: ptrTo(false)}, "freebie false", messages},
		{plan.Change{OwnName: ptrTo(true)}, "own_name true", messages},
	} {
		h.isGiven(h.acme, one.kept, last)
		was, from := h.theirs(h.acme), len(h.lines(0))
		for what, change := range map[string]map[string]any{"nothing said of it": {"limits": one.asks}, "a no": {"limits": one.asks, "drop_others": false}} {
			if told := g.refused(one.named+", "+what, setsLimits, h.aLimit(change)); !strings.Contains(told, wouldLose(one.named, until)) {
				t.Errorf("LCH-R11 with %s and %s it is told %.400s, want %q", one.named, what, told, wouldLose(one.named, until))
			}
			isAsWritten(t, "LCH-R11 what it has after the refusal, with "+one.named, h.theirs(h.acme), was)
		}
		if is, want := h.linesOf(from, h.acme), []string{"set limits|" + service.EndRefused, "set limits|" + service.EndRefused}; !slices.Equal(is, want) {
			t.Errorf("LCH-R13 with %s the log has %q, want %q", one.named, is, want)
		}
		h.isGiven(h.acme, one.kept, last)
		from = len(h.lines(0))
		g.uses(setsLimits, h.aLimit(map[string]any{"limits": one.asks, "drop_others": true}), nil)
		want := plan.Change{Messages: number(4000)}
		if one.asks["forms"] != nil {
			want = plan.Change{Forms: number(3)}
		}
		isAsWritten(t, "LCH-R11 what it has after a yes, before it had "+one.named, h.theirs(h.acme).Change, want)
		if is, want := h.linesOf(from, h.acme), []string{"set limits|" + service.EndDone}; !slices.Equal(is, want) {
			t.Errorf("LCH-R13 after a yes the log has %q, want %q", is, want)
		}
	}
}

// TestOnlyWhatACallLeavesOutIsNamed: of three it names one again with another number, so two would be lost.
func TestOnlyWhatACallLeavesOutIsNamed(t *testing.T) { // LCH-R11
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	last := h.now().UTC().AddDate(0, 0, 200)
	h.isGiven(h.acme, plan.Change{Forms: number(12), Messages: number(2000), Agents: ptrTo(false)}, last)
	want := wouldLose("12 forms and agents false", last.Format(time.DateOnly))
	if told := g.refused("one of three named", setsLimits, h.aLimit(map[string]any{"limits": map[string]any{"messages": 4000}})); !strings.Contains(told, want) {
		t.Errorf("LCH-R11 it is told %.400s, want %q", told, want)
	}
	// It names them again, as it was told to, and is taken.
	g.uses(setsLimits, h.aLimit(map[string]any{"limits": map[string]any{"messages": 4000, "forms": 12, "agents": false}}), nil)
	isAsWritten(t, "LCH-R11 with all named", h.theirs(h.acme).Change, plan.Change{Forms: number(12), Messages: number(4000), Agents: ptrTo(false)})
}

// TestWhereNothingIsLostNoYesIsNeeded, and none is asked for.
func TestWhereNothingIsLostNoYesIsNeeded(t *testing.T) { // LCH-R11
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	now := h.now().UTC()
	twelve := plan.Change{Forms: number(12)}
	in := func(days int) time.Time { return now.AddDate(0, 0, days) }
	for what, one := range map[string]struct {
		before func()
		change map[string]any
		want   plan.Change
	}{
		"it has none":                      {func() {}, nil, plan.Change{Messages: number(5000)}},
		"it has none, and a yes is said":   {func() {}, map[string]any{"drop_others": true}, plan.Change{Messages: number(5000)}},
		"the same with another number":     {func() { h.isGiven(h.acme, twelve, in(200)) }, map[string]any{"limits": map[string]any{"forms": 9}}, plan.Change{Forms: number(9)}},
		"the same until a later day":       {func() { h.isGiven(h.acme, twelve, in(5)) }, map[string]any{"limits": map[string]any{"forms": 12}}, twelve},
		"the same until an earlier day":    {func() { h.isGiven(h.acme, twelve, in(200)) }, map[string]any{"limits": map[string]any{"forms": 12}}, twelve},
		"the same and one more":            {func() { h.isGiven(h.acme, twelve, in(200)) }, map[string]any{"limits": map[string]any{"forms": 12, "users": 7}}, plan.Change{Forms: number(12), Users: number(7)}},
		"one whose last day was yesterday": {func() { h.isGiven(h.acme, twelve, in(-1)) }, nil, plan.Change{Messages: number(5000)}},
		"somebody else has another":        {func() { h.isGiven(h.box, twelve, in(200)) }, nil, plan.Change{Messages: number(5000)}},
	} {
		h.exec("DELETE FROM exceptions")
		one.before()
		args := h.aLimit(one.change)
		g.uses(setsLimits, args, nil)
		is := h.theirs(h.acme)
		isAsWritten(t, "LCH-R11 "+what+", it has", is.Change, one.want)
		if is.LastDay.Format(time.DateOnly) != args["last_day"] {
			t.Errorf("LCH-R11 %s: it holds until %v, want %v", what, is.LastDay, args["last_day"])
		}
	}
	isAsWritten(t, "LCH-R11 the limits of nobody", h.theirs("nobody").Change, plan.Change{})
	// On its last day one still holds.
	h.exec("DELETE FROM exceptions")
	h.isGiven(h.acme, twelve, now)
	if told, want := g.refused("one whose last day is today", setsLimits, h.aLimit(nil)), wouldLose("12 forms", now.Format(time.DateOnly)); !strings.Contains(told, want) {
		t.Errorf("LCH-R11 on the last day it is told %.400s, want %q", told, want)
	}
}

// TestLimitsThatCanNotBeReadAreNotReplacedUnseen: nobody can say what would be lost, so it takes a yes.
func TestLimitsThatCanNotBeReadAreNotReplacedUnseen(t *testing.T) { // LCH-R11, LCH-R13
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	for what, broken := range map[string]string{"a last day that is none": "last_day = 'zz-soon'", "a number below zero": "forms = -1"} {
		h.isGiven(h.acme, plan.Change{Forms: number(12)}, h.now().UTC().AddDate(0, 0, 200))
		h.exec("UPDATE exceptions SET "+broken+" WHERE organization_id = ?", h.acme)
		kept := func() string {
			return value(t, h.main.DB(), "SELECT group_concat(organization_id || ' ' || coalesce(forms, '') || ' ' || coalesce(messages, '') || ' ' || last_day || ' ' || why) FROM exceptions")
		}
		was, from := kept(), len(h.lines(0))
		// Also where all of them are named: a part that can't be read isn't seen to be named.
		for _, limits := range []map[string]any{{"messages": 4000}, {"forms": 12}} {
			told := g.refused(what, setsLimits, h.aLimit(map[string]any{"limits": limits}))
			if !strings.Contains(told, "can't be read") || !strings.Contains(told, "drop_others") || strings.Contains(told, "zz-") || strings.Contains(told, "-1") {
				t.Errorf("LCH-R11 with %s it is told %.400s, want that they can't be read, and drop_others", what, told)
			}
			if now := kept(); now != was {
				t.Errorf("LCH-R11 with %s there is %q after the refusal, want %q", what, now, was)
			}
		}
		if is, want := h.linesOf(from, h.acme), []string{"set limits|" + service.EndRefused, "set limits|" + service.EndRefused}; !slices.Equal(is, want) {
			t.Errorf("LCH-R13 with %s the log has %q, want %q", what, is, want)
		}
		g.uses(setsLimits, h.aLimit(map[string]any{"drop_others": true}), nil)
		isAsWritten(t, "LCH-R11 after "+what+" and a yes it has", h.theirs(h.acme).Change, plan.Change{Messages: number(5000)})
	}
}

// TestTwoAgentsAtOnceLoseNoLimit: another gives it 12 forms before any query of a call, as another program that has the
// same file. What the other wrote is in the end there, or its write had to wait: it is never lost with nobody told.
func TestTwoAgentsAtOnceLoseNoLimit(t *testing.T) { // LCH-R11
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	g.works("before,")
	h.settled()
	other, last := anotherTo(t, h.main.DB()), h.now().UTC().AddDate(0, 0, 200).Format(time.DateOnly)
	if _, err := other.ExecContext(context.Background(), "PRAGMA busy_timeout = 0"); err != nil {
		t.Fatal(err)
	}
	q := dbfail.Watch(t, h.main.DB())
	call := toolCall(t, setsLimits, h.aLimit(map[string]any{"limits": map[string]any{"messages": 4000}}))
	met := map[string]bool{}
	for n := 1; ; n++ {
		if n == 80 {
			t.Fatal("LCH-R11 one call asks the database 80 times")
		}
		wrote := false
		var said answer
		asked := q.During(func(at int) bool {
			if at != n {
				return false
			}
			_, err := other.ExecContext(context.Background(), "INSERT INTO exceptions (organization_id, forms, why, last_day) VALUES (?, 12, 'The other.', ?) "+
				"ON CONFLICT (organization_id) DO UPDATE SET forms = 12, messages = NULL, why = excluded.why, last_day = excluded.last_day", h.acme, last)
			if wrote = err == nil; !wrote && !strings.Contains(err.Error(), "locked") {
				t.Errorf("LCH-R11 the other can't write before query %d: %v", n, err)
			}
			return false
		}, func() { said = h.speaks(forTheOwner, g.Access, call) })
		if asked < n {
			break
		}
		var is service.Exception
		q.Unwatched(func() { is = h.theirs(h.acme); h.exec("DELETE FROM exceptions") })
		refused := strings.Contains(said.body, "It already has other limits: 12 forms until "+last)
		switch {
		case wrote && (is.Forms == nil || *is.Forms != 12):
			t.Errorf("LCH-R11 the other wrote 12 forms before query %d of %d, and they are lost: there is %+v, and it is told %.300s", n, asked, is, said.body)
		case refused && (!wrote || is.Messages != nil):
			t.Errorf("LCH-R11 it is refused at query %d of %d, and there is %+v (the other wrote: %t)", n, asked, is, wrote)
		case !refused && !wrote && (is.Messages == nil || *is.Messages != 4000):
			t.Errorf("LCH-R11 with the other held off at query %d of %d there is %+v, and it is told %.300s", n, asked, is, said.body)
		}
		met[map[bool]string{true: "refused", false: "done"}[refused]] = true
	}
	if !met["refused"] || !met["done"] {
		t.Errorf("LCH-R11 it ended in %v, want once refused and once done", met)
	}
}

// TestTheOwnersAgentIsToldThatALimitCanBeLost, before it calls, and whose yes it takes. "What is left out stays as usual"
// was understood as "stays as it is".
func TestTheOwnersAgentIsToldThatALimitCanBeLost(t *testing.T) { // LCH-R11, LCH-AC10
	t.Parallel()
	h := theService(t, withOwner)
	const (
		replaces = "It replaces the other limits that were set before, so give those again that are to stay: where one would be lost it is refused, and says which."
		theirYes = "true to take away the other limits that it has now and that aren't given again: only where the person you work for has said that these go"
		leftOut  = "the limits to set; what is left out is as the plan has it, also where it was another before"
	)
	all := h.run().tools()
	i := slices.IndexFunc(all, func(one tool) bool { return one.Name == setsLimits })
	if i < 0 {
		t.Fatal("LCH-R11 there is no set_limits")
	}
	if !strings.Contains(all[i].Description, replaces) {
		t.Errorf("LCH-R11 it says of itself %q, and not %q", all[i].Description, replaces)
	}
	for name, want := range map[string]string{"drop_others": theirYes, "limits": leftOut} {
		is, _ := all[i].Input.Properties[name].(map[string]any)
		if is["description"] != want {
			t.Errorf("LCH-R11 it says of %s %q, want %q", name, is["description"], want)
		}
	}
	if slices.Contains(all[i].Input.Required, "drop_others") {
		t.Error("LCH-R11 it can't be called without drop_others")
	}
	raw, err := os.ReadFile("docs/hosted.md")
	h.must(err)
	guide := strings.Join(strings.Fields(string(raw)), " ")
	for _, says := range []string{
		"`set_limits` gives the organization other limits than its plan until a day, as an [exception](#plans-and-exceptions) does",
		"It is refused where the organization would lose one that it has now, unless the agent says `drop_others`",
	} {
		if !strings.Contains(guide, says) {
			t.Errorf("LCH-R11 docs/hosted.md doesn't say %q", says)
		}
	}
}
