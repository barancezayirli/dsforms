package store

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/tags"
)

// The page of a step saves where it goes and for which messages it runs in one write (T52; TAG-R3,
// TAG-AC4, design E4, E7 and E9). By chance, with everything else, it is changed in tags_play_test.go.

// changeOf is a step of a form as its page has it, for a test to change.
func (b *box) changeOf(id string) Step {
	b.t.Helper()
	for _, form := range []string{"f1", "f2"} {
		all, err := b.Steps(form)
		b.must(err)
		for _, one := range all {
			if one.ID == id {
				return one
			}
		}
	}
	b.t.Fatalf("there is no step %s", id)
	return Step{}
}

func TestThePageOfAStepSavesForWhichMessagesItRuns(t *testing.T) { // TAG-R3, TAG-AC4
	t.Parallel()
	b := inMemoryBox(t)
	id := b.has("f1", mailTo, chatTo)[0]
	b.has("f2", mailTo)
	for _, tc := range []struct {
		what, tag, target, steps, off string
	}{
		{"for a tag that nobody used yet", " Sales   LEAD ", "ada@example.com", "email ada@example.com for sales lead", ""},
		{"the same again", "sales lead", "ada@example.com", "email ada@example.com for sales lead", ""},
		{"another address with it", "SALES lead", "bea@example.com", "email bea@example.com for sales lead", ""},
		{"another tag", "big order", "bea@example.com", "email bea@example.com for big order", ""},
		{"every message", "", "bea@example.com", "email bea@example.com", "bea@example.com"},
		{"every message again", "", "ada@example.com", "email ada@example.com", "ada@example.com"},
		{"a tag and an address at once", "größe", "dana@example.com", "email dana@example.com for größe", ""},
	} {
		one := b.changeOf(id)
		one.OnlyTag, one.Target = tc.tag, tc.target
		b.must(b.ChangeStep(one))
		b.want("TAG-AC4 "+tc.what, b.listedNow("f1"), tc.steps+", "+chatTo)
		b.want("TAG-AC4 "+tc.what+", the other form", b.listedNow("f2"), mailTo)
		f, err := b.GetForm("f1")
		b.must(err)
		b.want("TAG-R3 "+tc.what+", the address of the form", f.EmailTo, tc.off)
	}
	// What the page does not have stays: that it is off, its place, and who set it up.
	b.must(second(b.DB().Exec("UPDATE steps SET added_by = ? WHERE id = ?", anAgent, id)))
	b.must(b.SwitchOffStep(id))
	b.must(b.ShiftStep(id, 1))
	for _, tag := range []string{forLead, ""} {
		b.must(b.ChangeStep(Step{ID: id, Kind: StepPage, On: true, Waits: true, Place: 1, Target: "ada@example.com", OnlyTag: tag, AddedBy: "zz-other"}))
		now := b.changeOf(id)
		if now.On || now.Waits || now.Place != 2 || now.Kind != StepEmail || now.AddedBy != anAgent || now.OnlyTag != tag {
			t.Errorf("TAG-AC4 saved for %q it is %+v; want the email, off, at 2, of %q", tag, now, anAgent)
		}
		b.must(b.SwitchOnStep(id))
		b.must(b.SwitchOffStep(id))
	}
}

func TestWhatGoesWhereIsSavedWithTheTag(t *testing.T) { // TAG-AC4, ACT-R9
	t.Parallel()
	b := inMemoryBox(t)
	id := b.has("f1", "twenty")[0]
	was := b.changeOf(id)
	was.Fields, was.OnlyTag = MapTo([]Mapped{{From: "phone", To: ToNote}}), forLead
	b.must(b.ChangeStep(was))
	if now := b.changeOf(id); now.OnlyTag != forLead || now.Fields.column() != was.Fields.column() {
		t.Errorf("TAG-AC4 it is %+v, want it for %q with %+v", now, forLead, was.Fields)
	}
}

func TestWhatCantBeSavedOfAStepLeavesItAsItWas(t *testing.T) { // TAG-R3, TAG-R6, E7, E9
	t.Parallel()
	b := inMemoryBox(t)
	mail, page := b.has("f1", mailTo)[0], b.has("f1", "page /thanks")[0]
	waits := b.waitsFor(forLead, "f1", hookTo)[0]
	b.comes("m1", 9)
	before, runs := b.listedNow("f1"), b.ran("m1")
	for what, tc := range map[string]struct {
		id, tag string
		is      func(err error) bool
	}{
		"blanks for a tag":            {mail, "  ", isRefused},
		"a line in the tag":           {mail, "sales\nlead", isRefused},
		"a tag of 41 letters":         {mail, strings.Repeat("a", 41), isRefused},
		"the page for a tag":          {page, forLead, isErr(ErrPageForTag)},
		"one that waits, as it is":    {waits, forLead, isErr(ErrStepWaits)},
		"one that waits, for all":     {waits, "", isErr(ErrStepWaits)},
		"one that waits, other tag":   {waits, "big order", isErr(ErrStepWaits)},
		"one that isn't there":        {"zz-none", "", isErr(ErrNotFound)},
		"one that isn't there, a tag": {"zz-none", forLead, isErr(ErrNotFound)},
	} {
		if err := b.ChangeStep(Step{ID: tc.id, Target: "zz@example.com", OnlyTag: tc.tag, On: true}); !tc.is(err) {
			t.Errorf("TAG-R3 %s: %v", what, err)
		}
		b.want("TAG-R3 the steps after "+what, b.listedNow("f1"), before)
		b.want("TAG-R3 the runs after "+what, b.ran("m1"), runs)
	}
}

func isRefused(err error) bool {
	var why tags.Refusal
	return errors.As(err, &why)
}

func isErr(want error) func(error) bool { return func(err error) bool { return errors.Is(err, want) } }

// anyWay are the two ways to give a step its first tag.
var anyWay = map[string]func(b *box, one Step) error{
	"with its page": func(b *box, one Step) error { return b.ChangeStep(one) },
	"whole":         func(b *box, one Step) error { return b.SaveStep(one) },
}

// TestWhatWaitsOfAStepForEveryMessageStillGoesOut: nobody tags a message that came before the step
// was for a tag, so to leave it out would lose it (the default of the epic). It goes out once, and
// later messages wait for the tag.
func TestWhatWaitsOfAStepForEveryMessageStillGoesOut(t *testing.T) { // TAG-R3, TAG-AC4
	t.Parallel()
	ends := map[string]func(b *box, run string) error{
		"it waits":                nil,
		"it fails":                func(b *box, run string) error { return b.RunFailed(run, "", "It did not answer", b.now, b.now) },
		"it is put off":           func(b *box, run string) error { return b.RunFailed(run, WhyPutOff, "", b.now, b.now) },
		"its claim is given back": func(b *box, run string) error { return b.RunPutBack(run, time.Time{}) },
		"its claim is over":       func(b *box, _ string) error { b.now = b.now.Add(ClaimedFor + time.Minute); return nil },
	}
	for way, saves := range anyWay {
		for how, end := range ends {
			for when, tagged := range map[string]string{"never tagged": "", "tagged before": "before", "tagged after": "after"} {
				t.Run(way+", "+how+", "+when, func(t *testing.T) {
					t.Parallel()
					b := inMemoryBox(t)
					b.aWhileAgo()
					id := b.has("f1", mailTo)[0]
					b.comes("old", 9)
					if tagged == "before" {
						b.tags("old", forLead)
					}
					if end != nil {
						b.claims("old", StepEmail)
					}
					one := b.changeOf(id)
					one.OnlyTag = "Sales Lead"
					b.must(saves(b, one))
					if tagged == "after" {
						b.tags("old", forLead)
					}
					if end != nil {
						b.must(end(b, b.runOf("old", StepEmail).ID))
					}
					b.want("TAG-R3 what is owed still", b.due(), "old email")
					run := b.claims("old", StepEmail)
					b.want("TAG-R3 it goes to", run.Target, "ada@example.com")
					b.must(b.RunDone(run.ID, "Sent", b.now))
					if tagged != "" { // the tag once more
						b.untags("old", forLead)
						b.tags("old", forLead)
					}
					b.want("TAG-R3 nothing for a second time", b.due(), "")
					if got := b.ran("old"); !strings.HasPrefix(got, "email done ") || strings.Contains(got, ",") {
						t.Errorf("TAG-R3 the runs of the old message are %q, want the one that is done", got)
					}

					b.now = time.Now().UTC().Truncate(time.Second).Add(time.Hour)
					b.comes("new", 9)
					b.want("TAG-R3 a later one without the tag", b.ran("new"), "")
					b.tags("new", forLead)
					b.want("TAG-R3 a later one with it", b.due(), "new email")
				})
			}
		}
	}
}

// TestWhatWaitsForATagStillGoesOutOnceTheStepIsForEveryMessage: the rule only got wider.
func TestWhatWaitsForATagStillGoesOutOnceTheStepIsForEveryMessage(t *testing.T) { // TAG-R3
	t.Parallel()
	b := inMemoryBox(t)
	b.aWhileAgo()
	id := b.hasFor(forLead, "f1", mailTo)[0]
	b.comes("without", 9)
	b.comes("with", 9)
	b.tags("with", forLead)
	b.comes("under way", 9)
	b.tags("under way", forLead)
	b.claims("under way", StepEmail)
	b.comes("spam meanwhile", 9)
	b.tags("spam meanwhile", forLead)
	b.must(second(b.HoldByHand("spam meanwhile", "ada", b.limits(9, 9))))
	one := b.changeOf(id)
	one.OnlyTag = ""
	b.must(b.ChangeStep(one))
	b.release(9, "spam meanwhile")
	b.must(b.RunFailed(b.runOf("under way", StepEmail).ID, "", "It did not answer", b.now, b.now))
	b.want("TAG-R3 what is owed still", b.due(), "with email, under way email, spam meanwhile email")
	b.want("TAG-R3 one from before that never had the tag", b.ran("without"), "")
	b.tags("without", forLead)
	b.want("TAG-R3 and gets it now", b.ran("without"), "")
	b.now = time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	b.comes("new", 9)
	b.want("TAG-R3 a later one", b.ran("new"), "email waits 0")
	b.tags("new", forLead)
	b.want("TAG-R3 a later one that gets the tag", b.ran("new"), "email waits 0")
}

// TestWhatCameBeforeAStepWasForEveryMessageDoesNotGetIt, however it comes to the inbox after the change.
// The step beside it was for every message all the time, and is done for each.
func TestWhatCameBeforeAStepWasForEveryMessageDoesNotGetIt(t *testing.T) { // TAG-R3, E4
	t.Parallel()
	for from, tc := range map[string]struct{ comes, in func(b *box) }{
		"it was in the inbox": {func(b *box) { b.comes("old", 9) }, func(*box) {}},
		"held as it came":     {func(b *box) { b.spam("old", 9) }, func(b *box) { b.release(9, "old") }},
		"marked as spam": {func(b *box) {
			b.comes("old", 9)
			b.must(second(b.HoldByHand("old", "ada", b.limits(9, 9))))
		}, func(b *box) { b.release(9, "old") }},
		"marked as spam after the change": {func(b *box) { b.comes("old", 9) }, func(b *box) {
			b.must(second(b.HoldByHand("old", "ada", b.limits(9, 9))))
			b.release(9, "old")
		}},
		"it was over the limit": {func(b *box) { b.comes("old", 0) }, func(b *box) { b.letIn(9) }},
	} {
		t.Run(from, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.aWhileAgo()
			id := b.hasFor(forLead, "f1", mailTo)[0]
			b.hasFor("", "f1", chatTo)
			tc.comes(b)
			one := b.changeOf(id)
			one.OnlyTag = ""
			b.must(b.ChangeStep(one))
			b.now = time.Now().UTC().Truncate(time.Second).Add(time.Hour)
			tc.in(b)
			b.want("TAG-R3 the step for every message since", b.ran("old"), "slack waits 0")
			b.tags("old", forLead)
			b.want("TAG-R3 with the tag that it was for", b.ran("old"), "slack waits 0")
			b.want("TAG-R3 what is due", b.due(), "old slack")
			b.spam("new", 9)
			b.release(9, "new")
			b.want("TAG-R3 one that came since, and was held", b.ran("new"), "email waits 0, slack waits 0")
		})
	}
}

// TestAnotherTagOnThePageLeavesOutWhatWaits, as SaveStep does (T47).
func TestAnotherTagOnThePageLeavesOutWhatWaits(t *testing.T) { // TAG-R3, E9
	t.Parallel()
	b := inMemoryBox(t)
	b.aWhileAgo()
	id := b.hasFor("big order", "f1", mailTo)[0]
	b.comes("old", 9)
	b.tags("old", "big order", forLead)
	one := b.changeOf(id)
	one.Target = "bea@example.com"
	b.must(b.ChangeStep(one))
	b.want("TAG-R3 another address alone", b.ran("old"), "email waits 0")
	one.OnlyTag = forLead
	b.must(b.ChangeStep(one))
	b.want("TAG-R3 another tag", b.ran("old"), "email left_out other_tag 0")
	b.want("TAG-R3 it says", b.runOf("old", StepEmail).Said, "The step is for another tag now")
	b.untags("old", forLead)
	b.tags("old", forLead)
	b.want("TAG-R3 with the new tag once more", b.due(), "")
}

// TestAMessageThatComesAsTheStepGetsATag is done once or waits for the tag, never both, and none
// of the two waits for the other for long.
func TestAMessageThatComesAsTheStepGetsATag(t *testing.T) { // TAG-R3
	t.Parallel()
	b, path := inFile(t)
	other := openWork(t, path)
	id := b.has("f1", mailTo)[0]
	one := b.changeOf(id)
	var all sync.WaitGroup
	var saved, came error
	all.Go(func() {
		for n := range 20 {
			one.OnlyTag = []string{forLead, ""}[n%2]
			saved = errors.Join(saved, b.ChangeStep(one))
		}
	})
	all.Go(func() {
		for n := range 40 {
			_, err := other.TakeSubmission(b.typed(fmt.Sprint("m", n), "f1"), NoLimit())
			came = errors.Join(came, err)
		}
	})
	all.Wait()
	b.must(errors.Join(saved, came))
	b.want("TAG-R3 the step in the end", b.listedNow("f1"), mailTo)
	for n := range 40 {
		if got := b.ran(fmt.Sprint("m", n)); got != "" && got != "email waits 0" {
			t.Errorf("TAG-R3 the runs of m%d are %q", n, got)
		}
	}
	if n := b.oneNumber("SELECT count(*) FROM (SELECT 1 FROM runs GROUP BY submission_id, step_id HAVING count(*) > 1)"); n != 0 {
		t.Errorf("TAG-R3 %d messages have two runs of the step", n)
	}
}

// TestNoHalfOfAChangeIsKept: the last thing that is written is the form, for the version before,
// and there the disk is full. The sweep over every method is in failing_test.go.
func TestNoHalfOfAChangeIsKept(t *testing.T) { // TAG-R3
	t.Parallel()
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	b := &box{Store: s, t: t, now: noon}
	b.must(s.CreateForm(Form{ID: "f1", Name: "Form f1"}))
	id := b.hasFor("big order", "f1", mailTo)[0]
	b.comes("m1", 9)
	b.tags("m1", "big order")
	b.must(second(s.DB().Exec("CREATE TRIGGER zz_full BEFORE UPDATE ON forms BEGIN SELECT RAISE(ABORT, 'zz-full'); END")))
	one := b.changeOf(id)
	one.OnlyTag, one.Target = "", "zz@example.com"
	if err := b.ChangeStep(one); err == nil || !strings.Contains(err.Error(), "zz-full") {
		t.Errorf("TAG-R3 the write to its form is refused, and it says %v", err)
	}
	b.want("TAG-R3 the step after it", b.listedNow("f1"), mailTo+" for big order")
	b.want("TAG-R3 its run after it", b.ran("m1"), "email waits 0")
}
