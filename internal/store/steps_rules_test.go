package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the list of steps allows, whichever page or agent writes it (T34 of phase 4; design E8, E9,
// E43, E66, E68). The driver is box, in waiting_test.go.

// tenOf is n emails, as has takes them.
func tenOf(n int) (all []string) {
	for i := range n {
		all = append(all, fmt.Sprintf("email p%d@example.com", i+1))
	}
	return all
}

// TestAFormHasTenStepsAtMost, those that are off among them. Two who add the tenth at the same
// moment get one.
func TestAFormHasTenStepsAtMost(t *testing.T) { // ACT-AC2, E43
	t.Parallel()
	b := newBox(t, filepath.Join(t.TempDir(), "data.db"))
	b.has("f2", tenOf(10)...) // another form's are its own
	b.has("f1", append(tenOf(8), "-slack https://hooks.example/off")...)
	var both sync.WaitGroup
	said := make([]error, 6)
	for i := range said {
		both.Go(func() {
			_, said[i] = b.AddStep(Step{FormID: "f1", Kind: StepWebhook, On: true, Target: fmt.Sprint("https://crm.example/", i)})
		})
	}
	both.Wait()
	added := 0
	for _, err := range said {
		switch {
		case err == nil:
			added++
		case !errors.Is(err, ErrStepsFull):
			t.Errorf("ACT-AC2 the eleventh step is answered %v, want ErrStepsFull", err)
		}
	}
	b.want("ACT-AC2 of six at once for the tenth place, added", added, 1)
	before := b.listed("f1")
	b.want("ACT-AC2 the steps", len(strings.Split(before, ", ")), 10)
	if made, err := b.AddStep(Step{FormID: "f1", Kind: StepPage, On: true, Target: "/thanks"}); !errors.Is(err, ErrStepsFull) || made != (Step{}) {
		t.Errorf("E43 a page as the eleventh is answered %+v, %v; want none and ErrStepsFull", made, err)
	}
	b.want("ACT-AC2 the steps after a refusal", b.listed("f1"), before)
	all, err := b.Steps("f1")
	b.must(err)
	b.must(b.SaveStep(Step{ID: all[3].ID, FormID: "f1", Kind: StepEmail, On: true, Target: "new@example.com"}))
	b.must(b.RemoveStep(all[0].ID))
	if _, err := b.AddStep(Step{FormID: "f1", Kind: StepPage, On: true, Target: "/thanks"}); err != nil {
		t.Errorf("ACT-AC2 once one of the ten is removed, another is refused: %v", err)
	}
}

// TestAnOldSettingMakesNoEleventhStep: Basics types a first address where ten others stand.
func TestAnOldSettingMakesNoEleventhStep(t *testing.T) { // ACT-AC1, ACT-AC2, E43, E68
	t.Parallel()
	b := inMemoryBox(t)
	b.must(b.CreateForm(Form{ID: "f9", Name: "Full"}))
	for i := range 10 {
		b.has("f9", fmt.Sprint("webhook https://crm.example/", i))
	}
	before := b.listed("f9")
	if err := b.SaveBasics("f9", "zz-renamed", "ada@example.com"); !errors.Is(err, ErrStepsFull) {
		t.Errorf("E43 an eleventh step, from Basics, is answered %v, want ErrStepsFull", err)
	}
	b.want("E43 the steps", b.listed("f9"), before)
	f, err := b.GetForm("f9")
	b.must(err)
	b.want("ACT-AC2 the name, of which nothing was said to be saved", f.Name, "Full")
}

// TestAFormShowsOnePage: a second one is refused, also while the first is off, also at the same
// moment, and by a change of the kind.
func TestAFormShowsOnePage(t *testing.T) { // ACT-AC2, E66
	t.Parallel()
	b := newBox(t, filepath.Join(t.TempDir(), "data.db"))
	b.has("f2", "page /other")
	var both sync.WaitGroup
	said := make([]error, 6)
	for i := range said {
		both.Go(func() {
			_, said[i] = b.AddStep(Step{FormID: "f1", Kind: StepPage, On: true, Target: fmt.Sprint("/thanks/", i)})
		})
	}
	both.Wait()
	b.want("ACT-AC2 pages added by six at once", len(slices.DeleteFunc(slices.Clone(said), func(err error) bool { return err != nil })), 1)
	for _, err := range said {
		if err != nil && !errors.Is(err, ErrStepTwice) {
			t.Errorf("E66 a second page is answered %v, want ErrStepTwice", err)
		}
	}
	all, err := b.Steps("f1")
	b.must(err)
	page := all[0]
	page.On = false
	b.must(b.SaveStep(page))
	if _, err := b.AddStep(Step{FormID: "f1", Kind: StepPage, On: true, Target: "/second"}); !errors.Is(err, ErrStepTwice) {
		t.Errorf("E66 a second page beside one that is off is answered %v, want ErrStepTwice", err)
	}
	mail := b.has("f1", mailTo)[0]
	if err := b.SaveStep(Step{ID: mail, FormID: "f1", Kind: StepPage, On: true, Target: "/second"}); !errors.Is(err, ErrStepTwice) {
		t.Errorf("E66 an email made a second page is answered %v, want ErrStepTwice", err)
	}
	b.has("f1", mailTo, mailTo, chatTo, chatTo) // any number of the others
}

// TestWhatWaitedOfAStepThatWasOffNeverRuns, however soon the step is on again. One that is under
// way says what came of it, and is not tried once more.
func TestWhatWaitedOfAStepThatWasOffNeverRuns(t *testing.T) { // ACT-AC9, E8, E9
	t.Parallel()
	for name, tc := range map[string]struct {
		begun bool // somebody is at it when the step is switched off
		ends  func(b *box, run string) error
		ran   string // without the tries: one that is cut short may be counted, or given back
	}{
		"it waits":                  {false, nil, "slack left_out off "},
		"it is under way and works": {true, func(b *box, run string) error { return b.RunDone(run, "Sent", b.now) }, "slack done "},
		"it is under way and is to wait": {true, func(b *box, run string) error {
			return b.RunFailed(run, "", "No answer", b.now, b.now.Add(time.Minute))
		}, "slack left_out off "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			step := Step{ID: b.has("f1", chatTo)[0], FormID: "f1", Kind: StepSlack, On: true, Target: "https://hooks.example/a"}
			turn := func(on bool) { step.On = on; b.must(b.SaveStep(step)) }
			b.comes("m1", 9)
			run := ""
			if tc.begun {
				run = b.claims("m1", StepSlack).ID
			}
			turn(false)
			b.comes("m2", 9)
			turn(true)
			b.comes("m3", 9)
			if tc.ends != nil {
				b.must(tc.ends(b, run))
			}
			b.now = b.now.Add(time.Hour)
			if got := b.ran("m1"); !strings.HasPrefix(got, tc.ran) {
				t.Errorf("ACT-AC9 of the message that waited: %q, want %q", got, tc.ran)
			}
			b.want("ACT-AC9 of one that came while it was off", b.ran("m2"), "")
			b.want("ACT-AC9 of one that came after", b.ran("m3"), "slack waits 0")
			due, _, err := b.DueRuns(b.now, 0)
			b.must(err)
			if len(due) != 1 || due[0].SubmissionID != "m3" {
				t.Errorf("ACT-AC9 to be done: %+v, want that of the last message alone", due)
			}
		})
	}
}

// TestTheFirstAddressIsTheFirstStep: typed in Basics, where there was none.
func TestTheFirstAddressIsTheFirstStep(t *testing.T) { // ACT-AC1, E68
	t.Parallel()
	b := inMemoryBox(t)
	b.must(b.CreateForm(Form{ID: "f9", Name: "Quotes"}))
	b.has("f9", chatTo, "-"+hookTo, "page /thanks")
	was := b.listed("f9")
	b.must(b.SaveBasics("f9", "Quotes", "ada@example.com"))
	b.want("E68 the steps", b.listed("f9"), "email ada@example.com, "+was)
	b.has("f9", "email second@example.com")
	b.must(b.SaveBasics("f9", "Quotes", "new@example.com"))
	b.want("E68 the steps", b.listed("f9"), "email new@example.com, "+was+", email second@example.com")
	b.must(b.SaveBasics("f9", "Quotes", ""))
	b.want("E68 the steps", b.listed("f9"), was+", email second@example.com")
	f, err := b.GetForm("f9")
	b.must(err)
	b.want("E68 what Basics shows then", f.EmailTo, "second@example.com")
}

// TestWhatEndedInOneSecondIsInTheOrderOfTheMessages: a time has no parts of a second, and a busy
// form has two in one.
func TestWhatEndedInOneSecondIsInTheOrderOfTheMessages(t *testing.T) { // ACT-AC1, E65
	t.Parallel()
	for name, tc := range map[string]struct {
		ends  string // of a message each, from the oldest: "+" one that worked, "-" one that failed
		fails int
	}{
		"the newest failed": {"+-", 1}, "two failed since": {"-+--", 2}, "the newest worked": {"-+", 0}, "all failed": {"--", 2},
	} {
		for how, is := range map[string]struct{ last, atOnce bool }{"in their order": {}, "the newest first": {last: true},
			"of messages of one second": {atOnce: true}, "of messages of one second, the newest first": {true, true}} {
			b := inMemoryBox(t)
			step := b.has("f1", chatTo)[0]
			for n := range tc.ends {
				if !is.atOnce {
					b.later()
				}
				_, err := b.TakeSubmission(b.typed(fmt.Sprint("m", n), "f1"), b.limits(100, 100))
				b.must(err)
			}
			for n := range tc.ends {
				if is.last {
					n = len(tc.ends) - 1 - n
				}
				id := b.claims(fmt.Sprint("m", n), StepSlack).ID
				if tc.ends[n] == '+' {
					b.must(b.RunDone(id, "Sent", b.now))
				} else {
					b.must(b.RunFailed(id, "", "No answer", b.now, time.Time{}))
				}
			}
			got, err := b.Failing("f1")
			b.must(err)
			b.want(fmt.Sprintf("E65 %s, ended in one second, %s: failed since the last that worked", name, how), got[step], tc.fails)
		}
	}
}

// TestBasicsIsSavedOverWhatWasShown, and over nothing else.
func TestBasicsIsSavedOverWhatWasShown(t *testing.T) { // ACT-AC4, E68
	t.Parallel()
	const two = "slack https://hooks.example/a, -email off@example.com, email ada@example.com, email bea@example.com"
	for what, tc := range map[string]struct {
		shown, typed string
		steps        string // after it, "" where it is refused
	}{
		"another address, over the one shown":       {"ada@example.com", "new@example.com", strings.Replace(two, "ada@", "new@", 1)},
		"none, over the one shown":                  {"ada@example.com", "", strings.Replace(two, "email ada@example.com, ", "", 1)},
		"the one shown, which is the first":         {"ada@example.com", "ada@example.com", two},
		"the one shown, which is the first no more": {"bea@example.com", "bea@example.com", two},
		"the one shown, which is off":               {"off@example.com", "off@example.com", two},
		"none, where none was shown":                {"", "", two},
		"another address, over one that is off":     {"off@example.com", "new@example.com", ""},
		"another address, over the second":          {"bea@example.com", "new@example.com", ""},
		"another address, over none":                {"", "new@example.com", ""},
		"none, over one that is gone":               {"gone@example.com", "", ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.must(b.CreateForm(Form{ID: "f9", Name: "Quotes"}))
			b.has("f9", strings.Split(two, ", ")...)
			err := b.SaveBasicsSeen("f9", "zz-new", tc.typed, tc.shown)
			name, steps := "zz-new", tc.steps
			if tc.steps == "" {
				name, steps = "Quotes", two
				if !errors.Is(err, ErrAddressChanged) {
					t.Errorf("ACT-AC4 it is answered %v, want ErrAddressChanged", err)
				}
			} else {
				b.must(err)
			}
			f, err := b.GetForm("f9")
			b.must(err)
			b.want("ACT-AC4 the name", f.Name, name)
			b.want("ACT-AC4 the steps", b.listed("f9"), steps)
		})
	}
	b := inMemoryBox(t)
	if err := b.SaveBasicsSeen("gone", "n", "", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-AC52 Basics of a form that is not there: %v, want ErrNotFound", err)
	}
}

// TestWhichStepsFailIsAskedOfTheirRunsAlone: a form's settings ask it each time they are shown, and the
// runs of all forms are in one table. Nothing is read through for it, nor for switching a step off.
func TestWhichStepsFailIsAskedOfTheirRunsAlone(t *testing.T) { // T34, E12, ACT-AC1
	t.Parallel()
	b, path := inFile(t)
	step := b.has("f1", chatTo)[0]
	b.comes("m1", 100)
	b.must(b.RunFailed(b.claims("m1", StepSlack).ID, "", "No answer", b.now, time.Time{}))
	b.comes("m2", 100)
	asks, w := b.working(path)
	for what, do := range map[string]func() error{
		"which steps fail": func() error { return second(asks.Failing("f1")) },
		"switching it off": func() error { return asks.SwitchOffStep(step) },
	} {
		w.asked = nil
		b.must(do())
		of := 0
		for _, q := range slices.Clone(w.asked) {
			if !strings.Contains(q.text, "FROM runs") && !strings.HasPrefix(q.text, "UPDATE runs") {
				continue
			}
			of++
			for _, how := range b.steps(q) {
				if strings.HasPrefix(how, "SCAN") || strings.Contains(how, "AUTOMATIC") {
					t.Errorf("E12 %s reads through a table (%s): %s", what, how, q.text)
				}
			}
		}
		if of == 0 {
			t.Errorf("%s asks nothing of the runs, so this tests nothing: %v", what, w.asked)
		}
	}
}
