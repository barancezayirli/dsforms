package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// A person or an agent puts tags on a message, and a step can run for one alone (T47; TAG-R1,
// TAG-R3, TAG-AC5, design E1 to E6). The driver is box, in waiting_test.go and runs_test.go. What a
// tag may be is in internal/tags, and which messages a list has by them in tags_list_test.go.

// hasFor gives a form steps for a tag alone, as has does. They are made at the time of the clock.
func (b *box) hasFor(tag, form string, list ...string) (ids []string) {
	b.t.Helper()
	for _, one := range list {
		kind, target, _ := strings.Cut(one, " ")
		kind, off := strings.CutPrefix(kind, "-")
		made, err := b.AddStep(Step{FormID: form, Kind: StepKind(kind), On: !off, Target: target, OnlyTag: tag, AddedAt: b.now})
		b.must(err)
		ids = append(ids, made.ID)
	}
	return ids
}

// tags has a person put tags on a message, a minute later.
func (b *box) tags(id string, names ...string) {
	b.t.Helper()
	for _, name := range names {
		if added, err := b.Tag(id, name, false, b.later()); err != nil || !added {
			b.t.Fatalf("the tag %q on %s: %v, %v", name, id, added, err)
		}
	}
}

// untags has a person take tags off, a minute later.
func (b *box) untags(id string, names ...string) {
	b.t.Helper()
	for _, name := range names {
		if gone, err := b.Untag(id, name, b.later()); err != nil || !gone {
			b.t.Fatalf("the tag %q off %s: %v, %v", name, id, gone, err)
		}
	}
}

// tagged is the tags of a message in their order, "Sales lead, big order by an agent".
func (b *box) tagged(id string) string {
	b.t.Helper()
	all, err := b.TagsOf([]string{id})
	b.must(err)
	var out []string
	for _, one := range all[id] {
		if one.ByAgent {
			one.Name += " by an agent"
		}
		out = append(out, one.Name)
	}
	return strings.Join(out, ", ")
}

// marked has somebody mark a message as spam, a minute later.
func (b *box) marked(id string) {
	b.t.Helper()
	b.must(second(b.HoldByHand(id, "ada", Allow(b.later(), 99, 99, 14))))
}

// tagRows is how many tags of a message the database has, asked past the store.
func (b *box) tagRows(id string) string {
	b.t.Helper()
	return value(b.t, b.Store, "SELECT COUNT(*) FROM tags WHERE submission_id = ?", id)
}

const forLead = "sales lead"

func TestATagHasTheStepsForItWait(t *testing.T) { // TAG-R3, TAG-AC5, E1
	t.Parallel()
	b := inMemoryBox(t)
	b.has("f1", chatTo)
	b.hasFor(forLead, "f1", mailTo, hookTo, "-discord https://discord.example/off")
	b.hasFor("big order", "f1", "email orders@example.com")
	b.hasFor(forLead, "f2", "email other@example.com")
	b.comes("m1", 9)
	b.comes("m2", 9)
	b.want("TAG-R3 as it arrives its runs are those for every message", b.ran("m1"), "slack waits 0")
	b.tags("m1", "Sales Lead")
	b.want("TAG-AC5 with the tag", b.ran("m1"), "slack waits 0, email waits 0, webhook waits 0")
	b.want("TAG-AC5 of a message without it", b.ran("m2"), "slack waits 0")
	b.want("TAG-AC5 to be done now", b.due(), "m1 slack, m2 slack, m1 email, m1 webhook")
	b.want("TAG-AC5 it goes to", b.claims("m1", StepEmail).Target, "ada@example.com")
	b.must(b.RunDone(b.runOf("m1", StepEmail).ID, "Sent", b.now))
	b.want("TAG-AC5 once it is done", b.ran("m1"), "slack waits 0, email done 1, webhook waits 0")
	b.want("TAG-R1 its tags", b.tagged("m1"), "Sales Lead")

	b.must(second(b.Tag("m2", "big order", true, b.later())))
	b.want("TAG-AC5 by an agent too", b.ran("m2"), "slack waits 0, email waits 0")
	b.want("TAG-AC5 the step for that tag alone", b.claims("m2", StepEmail).Target, "orders@example.com")
	b.want("TAG-R1 it is seen who put it there", b.tagged("m2"), "big order by an agent")

	b.comes("m3", 9)
	b.tags("m3", "a question")
	b.want("TAG-AC5 a tag that no step is for", b.ran("m3"), "slack waits 0")
}

func TestATagOnAMessageSaysWhenAndInWhichOrder(t *testing.T) { // TAG-R1
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("m1", 9)
	b.comes("m2", 9)
	at := b.later()
	for _, name := range []string{"zebra", "Apple", "mango"} { // in one second
		b.must(second(b.Tag("m1", name, false, at)))
	}
	b.want("TAG-R1 the tags as they were put there", b.tagged("m1"), "zebra, Apple, mango")
	all, err := b.TagsOf([]string{"m1", "m2", "gone"})
	b.must(err)
	if len(all) != 1 || len(all["m1"]) != 3 || all["m1"][1] != (Tagged{Key: "apple", Name: "Apple", At: at}) {
		t.Errorf("TAG-R1 the tags are %+v, want three on m1 at %v and nothing of the others", all, at)
	}
}

// TestATagAndItsRunsAreOneWrite: a program that ends in between leaves both or neither, and the
// next one finds what waits.
func TestATagAndItsRunsAreOneWrite(t *testing.T) { // TAG-R3, E1
	t.Parallel()
	path := filepath.Join(t.TempDir(), "work.db")
	commits := dbfail.CommitsOf(t, path)
	b := newBox(t, path)
	b.hasFor(forLead, "f1", mailTo, chatTo, hookTo)
	b.comes("m1", 9)
	kept := dbfail.Keep(t, b.DB())
	if _, err := b.DB().Exec("CREATE TRIGGER zz BEFORE INSERT ON runs WHEN NEW.kind = 'webhook' BEGIN SELECT RAISE(ABORT, 'zz-full'); END"); err != nil {
		t.Fatal(err)
	}
	if added, err := b.Tag("m1", forLead, false, b.now); added || err == nil || !strings.Contains(err.Error(), "zz-full") {
		t.Errorf("TAG-R3 its third run can't be written, and it says %v, %v; want the reason", added, err)
	}
	if _, err := b.DB().Exec("DROP TRIGGER zz"); err != nil {
		t.Fatal(err)
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("TAG-R3 its third run can't be written, and this is there all the same:\n%s", changed)
	}
	commits.Refuse(func() bool { return true })
	added, err := b.Tag("m1", forLead, false, b.now)
	commits.Refuse(nil)
	if changed := kept.Changed(); added || err == nil || changed != "" {
		t.Errorf("TAG-R3 the program ends as it is to be kept: %v, %v, and this is there:\n%s", added, err, changed)
	}
	if n := commits.During(func() { added, err = b.Tag("m1", forLead, false, b.now) }); n != 1 || err != nil || !added {
		t.Errorf("TAG-R3 a tag with three runs is kept in %d writes, want one: %v, %v", n, added, err)
	}
	next := &box{Store: openWork(t, path), t: t, now: b.now}
	b.want("TAG-R3 the next program has to do", next.due(), "m1 email, m1 slack, m1 webhook")
	b.want("TAG-R3 the next program sees the tag", next.tagged("m1"), forLead)
}

func TestTheSameTagAgainIsOneTagWithOneRun(t *testing.T) { // TAG-AC5, E2
	t.Parallel()
	b := inMemoryBox(t)
	b.hasFor(forLead, "f1", mailTo)
	b.comes("m1", 9)
	b.tags("m1", "Sales lead")
	again := func(when, runs string) {
		t.Helper()
		for _, name := range []string{"Sales lead", "SALES LEAD", "  sales   lead "} {
			for _, agent := range []bool{false, true} {
				if added, err := b.Tag("m1", name, agent, b.later()); added || err != nil {
					t.Errorf("TAG-AC5 %s, %q once more: %v, %v; want nothing new and no error", when, name, added, err)
				}
			}
		}
		b.want("TAG-AC5 "+when+" its tags", b.tagged("m1"), "Sales lead")
		b.want("TAG-AC5 "+when+" its rows", b.tagRows("m1"), 1)
		b.want("TAG-AC5 "+when+" its runs", b.ran("m1"), runs)
	}
	again("while its run waits", "email waits 0")
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	again("once it is done", "email done 1")
	b.untags("m1", "sales LEAD")
	b.want("TAG-R1 taken away", b.tagged("m1"), "")
	b.tags("m1", "Sales  Lead")
	b.want("TAG-AC5 put there once more, what was done", b.ran("m1"), "email done 1")
	b.want("TAG-AC5 to be done then", b.due(), "")
}

// TestAFormHasOneSpellingOfATag: the first one, as long as a message of it has the tag.
func TestAFormHasOneSpellingOfATag(t *testing.T) { // TAG-AC5, E2
	t.Parallel()
	b := inMemoryBox(t)
	for _, id := range []string{"m1", "m2", "m3", "m4"} {
		b.comes(id, 9)
	}
	b.must(second(b.TakeSubmission(b.typed("other", "f2"), b.limits(9, 9))))
	b.tags("m1", "Sales  Lead")
	b.tags("m2", "SALES LEAD")
	b.tags("other", "sales lead")
	b.want("TAG-AC5 the first", b.tagged("m1"), "Sales Lead")
	b.want("TAG-AC5 the second is shown as the first", b.tagged("m2"), "Sales Lead")
	b.want("TAG-AC5 another form has its own", b.tagged("other"), "sales lead")
	b.must(b.DeleteSubmission("m1"))
	b.tags("m3", "sales lead")
	b.want("TAG-AC5 after the first message is deleted", b.tagged("m3"), "Sales Lead")
	b.untags("m2", "sales lead")
	b.untags("m3", "sales lead")
	b.tags("m4", "sales LEAD")
	b.want("TAG-AC5 once no message had it any more", b.tagged("m4"), "sales LEAD")
}

// TestTheSameTagByManyAtOnce: two pages, an agent and one who takes it away, each by a program of
// its own. Whoever is first, there is one tag at most and one run.
func TestTheSameTagByManyAtOnce(t *testing.T) { // TAG-AC5, E2
	t.Parallel()
	puts := func(b *box, name string, agent bool) func(*Store) error {
		return func(s *Store) error { return second(s.Tag("m1", name, agent, b.now)) }
	}
	for name, tc := range map[string]struct {
		others func(b *box) []func(*Store) error
		ends   map[string]string // the tags → what became of the run
	}{
		"by three at once": {func(b *box) []func(*Store) error {
			return []func(*Store) error{puts(b, "SALES LEAD", true), puts(b, "Sales  lead", false)}
		}, map[string]string{"sales lead": "email waits 0", "SALES LEAD by an agent": "email waits 0", "Sales lead": "email waits 0"}},
		"while it is taken away": {func(b *box) []func(*Store) error {
			return []func(*Store) error{func(s *Store) error { return second(s.Untag("m1", forLead, b.now)) }}
		}, map[string]string{"sales lead": "email waits 0", "": "email left_out untagged 0"}},
		"while it is marked as spam": {func(b *box) []func(*Store) error {
			return []func(*Store) error{func(s *Store) error { return second(s.HoldByHand("m1", "ada", b.limits(9, 9))) }}
		}, map[string]string{"sales lead": "email left_out spam 0", "": ""}},
		"while its step is switched off": {func(b *box) []func(*Store) error {
			all, err := b.Steps("f1")
			b.must(err)
			return []func(*Store) error{func(s *Store) error { return s.SwitchOffStep(all[0].ID) }}
		}, nil}, // the tag is there, and the run left out or none
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, path := inFile(t)
			b.hasFor(forLead, "f1", mailTo)
			b.comes("m1", 9)
			things := append([]func(*Store) error{puts(b, forLead, false)}, tc.others(b)...)
			for _, err := range dbfail.Together(t, b.Store, func() *Store { return openWork(t, path) }, things...) {
				if err != nil && !errors.Is(err, ErrTagHeld) {
					t.Errorf("TAG-AC5 %v", err)
				}
			}
			tagged, ran := b.tagged("m1"), b.ran("m1")
			if tc.ends == nil {
				if tagged != forLead || ran != "" && ran != "email left_out off 0" {
					t.Errorf("TAG-AC5 the tags are %q and the runs %q", tagged, ran)
				}
				return
			}
			if want, may := tc.ends[tagged]; !may || ran != want {
				t.Errorf("TAG-AC5 the tags are %q and the runs %q, want one of %q", tagged, ran, tc.ends)
			}
		})
	}
}

// TestATagIsTakenAwayFromAMessage: what waits because of it is left out, with the tries it had,
// and nothing that was done is undone.
func TestATagIsTakenAwayFromAMessage(t *testing.T) { // TAG-AC5, E3
	t.Parallel()
	b := inMemoryBox(t)
	b.has("f1", "discord https://discord.example/all")
	b.hasFor(forLead, "f1", mailTo, chatTo, hookTo, "email second@example.com")
	b.hasFor("big order", "f1", "discord https://discord.example/orders")
	b.comes("m1", 9)
	b.comes("m2", 9)
	b.tags("m1", forLead, "big order")
	b.tags("m2", forLead)
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	b.must(b.RunFailed(b.claims("m1", StepSlack).ID, "", "It did not answer", b.now, b.now.Add(time.Hour)))
	b.must(b.RunFailed(b.claims("m1", StepWebhook).ID, WhyRefused, "It is gone", b.now, time.Time{}))
	if gone, err := b.Untag("m1", "never there", b.later()); gone || err != nil {
		t.Errorf("TAG-R1 a tag that it has not is taken away: %v, %v", gone, err)
	}
	b.untags("m1", "SALES  lead")
	b.want("TAG-R1 its tags", b.tagged("m1"), "big order")
	b.want("TAG-AC5 its runs", b.ran("m1"),
		"discord waits 0, email done 1, slack left_out untagged 1, webhook failed refused 1, email left_out untagged 0, discord waits 0")
	b.want("TAG-AC5 those of another message", b.ran("m2"), "discord waits 0, email waits 0, slack waits 0, webhook waits 0, email waits 0")
	b.now = b.now.Add(2 * time.Hour)
	if due := b.due(); strings.Contains(due, "m1 slack") || strings.Contains(due, "m1 email") {
		t.Errorf("TAG-AC5 two hours later these are to be done: %s", due)
	}
	// It was a slip: what has not run goes on, and what has does not.
	b.tags("m1", forLead)
	b.want("TAG-AC5 put there once more", b.ran("m1"),
		"discord waits 0, email done 1, slack waits 1, webhook failed refused 1, email waits 0, discord waits 0")
	b.want("TAG-AC5 the try after the first", b.claims("m1", StepSlack).Tries, 2)
}

// TestATagIsTakenAwayWhileItsStepIsUnderWay: what is under way ends, and is not tried again.
func TestATagIsTakenAwayWhileItsStepIsUnderWay(t *testing.T) { // TAG-AC5, E3
	t.Parallel()
	works := func(b *box, id string) error { return b.RunDone(id, "Sent", b.now) }
	fails := func(b *box, id string) error {
		return b.RunFailed(id, "", "It did not answer", b.now, b.now.Add(time.Minute))
	}
	for name, tc := range map[string]struct {
		ends        func(b *box, id string) error
		away, again string // the run once it has ended, and once the tag is there again
	}{
		"it worked":               {works, "email done 1", "email done 1"},
		"it failed":               {fails, "email left_out untagged 1", "email waits 1"},
		"its claim is given back": {func(b *box, id string) error { return b.RunPutBack(id, time.Time{}) }, "email left_out untagged 0", "email waits 0"},
		"nobody lived to say": {func(b *box, id string) error {
			b.now = b.now.Add(ClaimedFor + time.Minute)
			if _, _, mine, err := b.ClaimRun(id, b.now); mine || err != nil {
				return fmt.Errorf("it is tried once more: %v, %w", mine, err)
			}
			return nil
		}, "email left_out untagged 1", "email waits 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.hasFor(forLead, "f1", mailTo)
			b.comes("m1", 9)
			b.tags("m1", forLead)
			run := b.claims("m1", StepEmail)
			b.untags("m1", forLead)
			b.must(tc.ends(b, run.ID))
			b.want("TAG-AC5 ended", b.ran("m1"), tc.away)
			b.now = b.now.Add(time.Hour)
			b.want("TAG-AC5 to be done an hour later", b.due(), "")
			b.tags("m1", forLead)
			b.want("TAG-AC5 with the tag again", b.ran("m1"), tc.again)
		})
	}
	t.Run("and put there again meanwhile", func(t *testing.T) {
		t.Parallel()
		b := inMemoryBox(t)
		b.hasFor(forLead, "f1", mailTo)
		b.comes("m1", 9)
		b.tags("m1", forLead)
		run := b.claims("m1", StepEmail)
		b.untags("m1", forLead)
		b.tags("m1", forLead)
		if _, _, mine, err := b.ClaimRun(run.ID, b.now); mine || err != nil {
			t.Errorf("TAG-AC5 a second worker has it: %v, %v; it would go out twice", mine, err)
		}
		b.must(fails(b, run.ID))
		b.want("TAG-AC5 it is tried again", b.ran("m1"), "email waits 1")
	})
	// "Not spam" has what the mark left out go on, and that must not be what the tag was for.
	t.Run("and marked as spam, and given back", func(t *testing.T) {
		t.Parallel()
		b := inMemoryBox(t)
		b.hasFor(forLead, "f1", mailTo)
		b.comes("m1", 9)
		b.tags("m1", forLead)
		run := b.claims("m1", StepEmail)
		b.untags("m1", forLead)
		b.marked("m1")
		b.must(fails(b, run.ID))
		b.release(99, "m1")
		b.now = b.now.Add(time.Hour)
		if _, _, mine, err := b.ClaimRun(run.ID, b.now); mine || err != nil {
			t.Errorf("TAG-AC5 its step runs without the tag: %v, %v", mine, err)
		}
		b.want("TAG-AC5 to be done", b.due(), "")
	})
}

// TestAMessageFromBeforeTheStepHasNoRunOfIt: to sort what came long ago sends nothing. Times have
// no parts of a second, so one that came in the second in which the step was made is after it.
func TestAMessageFromBeforeTheStepHasNoRunOfIt(t *testing.T) { // TAG-AC5, E4
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("old", 9)
	b.spam("held", 9)
	b.comes("over", 0)
	b.now = b.now.Add(time.Hour)
	b.hasFor(forLead, "f1", mailTo)
	came := func(id string, at time.Time) {
		sub := b.typed(id, "f1")
		sub.CreatedAt = at
		b.want("it comes", must2(b.TakeSubmission(sub, b.limits(9, 9))), InInbox)
	}
	came("before", b.now.Add(-time.Second))
	came("same", b.now)
	came("after", b.now.Add(time.Second))
	b.release(99, "held")
	b.must(second(b.ReleaseWaiting(b.limits(99, 99))))
	for id, want := range map[string]string{
		"old": "", "before": "", "same": "email waits 0", "after": "email waits 0",
		"held": "", "over": "", // they came before, whenever they were let in
	} {
		b.tags(id, forLead)
		b.want("TAG-AC5 the runs of "+id, b.ran(id), want)
		b.untags(id, forLead)
		b.tags(id, forLead)
		b.want("TAG-AC5 with the tag taken off and put there again, those of "+id, b.ran(id), want)
	}
	from := time.Now().Truncate(time.Second)
	made, err := b.AddStep(Step{FormID: "f2", Kind: StepEmail, On: true, Target: "ada@example.com", OnlyTag: forLead})
	b.must(err)
	if made.AddedAt.Before(from) || made.AddedAt.After(time.Now()) {
		t.Errorf("TAG-AC5 nobody said when a step was made, and it is from %v, want now, %v", made.AddedAt, from)
	}
}

func TestSpamKeepsItsTagsAndTheirStepsRunOnce(t *testing.T) { // TAG-AC5, E5
	t.Parallel()
	b := inMemoryBox(t)
	b.hasFor(forLead, "f1", mailTo, chatTo)
	for _, id := range []string{"m1", "m2"} {
		b.comes(id, 9)
	}
	b.tags("m1", "Sales lead")
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	for round := range 3 {
		b.marked("m1")
		b.want("TAG-AC5 the tags of spam", b.tagged("m1"), "Sales lead")
		b.want("TAG-AC5 the runs of spam", b.ran("m1"), "email done 1, slack left_out spam 0")
		b.want("TAG-AC5 to be done while it is spam", b.due(), "")
		b.release(99, "m1")
		b.want(fmt.Sprintf("TAG-AC5 given back for the %d. time, the runs", round+1), b.ran("m1"), "email done 1, slack waits 0")
		b.want("TAG-AC5 the tags", b.tagged("m1"), "Sales lead")
	}
	b.must(b.RunDone(b.claims("m1", StepSlack).ID, "Sent", b.now))

	// One that had no run, with a tag that no step was for.
	b.tags("m2", "big order")
	b.hasFor("big order", "f1", hookTo)
	b.marked("m2")
	b.release(99, "m2")
	b.want("TAG-AC5 a step that was made after its message came", b.ran("m2"), "")
	// One without a tag, and one that the filter had held: those for every message, and no more.
	b.has("f2", "discord https://discord.example/all")
	b.hasFor(forLead, "f2", mailTo)
	b.later()
	b.must(second(b.TakeSubmission(b.typed("n1", "f2"), b.limits(9, 9))))
	b.must(second(b.TakeHeldSubmission(b.typed("h1", "f2"), 9, 6, reasons, b.limits(9, 9))))
	b.marked("n1")
	b.release(99, "n1", "h1")
	b.want("TAG-AC5 given back without a tag", b.ran("n1"), "discord waits 0")
	b.want("TAG-AC5 let in by Not spam", b.ran("h1"), "discord waits 0")
}

// TestWhereNoTagGoes: nothing is written, and it says why. A message that waits over the limit is
// answered as one that never was, as everywhere (TestWhatWaitsCanNotBeReachedByItsID).
func TestWhereNoTagGoes(t *testing.T) { // TAG-R1, E5, E6
	t.Parallel()
	b, _ := inFile(t)
	b.hasFor(forLead, "f1", mailTo)
	b.comes("full", 9)
	for n := range MaxTags {
		b.tags("full", fmt.Sprint("tag ", n))
	}
	b.comes("m1", 9)
	b.comes("spam", 9)
	b.tags("spam", "big order")
	b.marked("spam")
	b.spam("held", 9)
	b.spam("hidden", 0)
	b.comes("over", 0)
	kept := dbfail.Keep(t, b.DB())
	for name, tc := range map[string]struct {
		id, tag string
		says    error // nil is a sentence about the tag
	}{
		"an eleventh tag":           {"full", forLead, ErrTagsFull},
		"held":                      {"held", forLead, ErrTagHeld},
		"held above the allowance":  {"hidden", forLead, ErrTagHeld},
		"marked as spam":            {"spam", forLead, ErrTagHeld},
		"it waits over the limit":   {"over", forLead, ErrSubmissionGone},
		"there is no such message":  {"gone", forLead, ErrSubmissionGone},
		"41 letters":                {"m1", strings.Repeat("a", 41), nil},
		"a line break":              {"m1", "sales\nlead", nil},
		"a link":                    {"m1", "https://zz.example/pay", nil},
		"a sign for the direction":  {"m1", "sales\u202edael", nil},
		"nothing":                   {"m1", " ", nil},
		"a wrong name on held mail": {"held", "sales\nlead", nil},
	} {
		added, err := b.Tag(tc.id, tc.tag, true, b.now)
		if added || err == nil || tc.says != nil && !errors.Is(err, tc.says) {
			t.Errorf("TAG-R1 %s: %v, %v; want it refused with %v", name, added, err, tc.says)
		}
		if err != nil && strings.Contains(err.Error(), tc.tag) && tc.tag != " " {
			t.Errorf("TAG-R1 %s: what was typed stands in %q, and so in a log", name, err)
		}
		if changed := kept.Changed(); changed != "" {
			t.Errorf("TAG-R1 %s: it is refused, and this changed:\n%s", name, changed)
			kept.Back()
		}
	}
	for id, says := range map[string]error{"spam": ErrTagHeld, "over": ErrSubmissionGone, "gone": ErrSubmissionGone} {
		if gone, err := b.Untag(id, "big order", b.now); gone || !errors.Is(err, says) {
			t.Errorf("TAG-R1 a tag is taken off %s: %v, %v; want %v", id, gone, err, says)
		}
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("TAG-R1 of what is held or not there a tag was taken away:\n%s", changed)
	}
	for _, says := range []error{ErrTagHeld, ErrTagsFull} {
		if s := says.Error(); s[0] < 'A' || s[0] > 'Z' || !strings.HasSuffix(s, ".") {
			t.Errorf("TAG-R1 whoever tags reads %q, want a sentence", s)
		}
	}
	// One of the ten once more is no eleventh, and there is room again once one is gone.
	if added, err := b.Tag("full", "TAG 3", false, b.now); added || err != nil {
		t.Errorf("TAG-R1 one that a full message has already: %v, %v", added, err)
	}
	b.untags("full", "tag 3")
	b.tags("full", forLead)
	b.want("TAG-AC5 its run", b.ran("full"), "email waits 0")
}

func TestTagsGoWithTheirMessage(t *testing.T) { // TAG-R1, design §2
	t.Parallel()
	b := inMemoryBox(t)
	b.must(b.CreateForm(Form{ID: "f3", Name: "Goes"}))
	for id, form := range map[string]string{"m1": "f1", "m2": "f1", "g1": "f3"} {
		b.must(second(b.TakeSubmission(b.typed(id, form), b.limits(9, 9))))
		b.tags(id, forLead, "big order")
	}
	b.must(b.DeleteSubmission("m1"))
	b.must(b.DeleteForm("f3"))
	b.want("TAG-R1 tags of messages that are gone", value(t, b.Store, "SELECT COUNT(*) FROM tags WHERE submission_id IN ('m1', 'g1')"), 0)
	b.want("TAG-R1 those of the one that stays", b.tagRows("m2"), 2)
}

// TestAStepForATagFailsAndIsTriedAgainAsAnyOther.
func TestAStepForATagFailsAndIsTriedAgainAsAnyOther(t *testing.T) { // TAG-R3, E1
	t.Parallel()
	b := inMemoryBox(t)
	ids := b.hasFor(forLead, "f1", "twenty")
	b.comes("m1", 9)
	b.tags("m1", forLead)
	run := b.claims("m1", StepTwenty)
	b.must(b.RunFailed(run.ID, WhyRefused, "It is gone", b.now, time.Time{}))
	stands := func(when string, want StepNow) {
		t.Helper()
		all, err := b.RunsOf("m1")
		b.must(err)
		if len(all) != 1 || all[0].Step != want {
			t.Errorf("TAG-R3 %s the message says of its step %+v, want %q", when, all, want)
		}
	}
	stands("while it is on", StepIsOn)
	b.want("TAG-R3 the list says that it fails", must2(b.Failing("f1")), map[string]int{ids[0]: 1})
	b.want("TAG-R3 missed by Twenty", must2(b.Missed(StepTwenty)), 1)
	b.must(b.SwitchOffStep(ids[0]))
	stands("switched off", StepIsOff)
	b.want("TAG-R3 tried again while it is off", must2(b.AgainRun(run.ID, b.now)), false)
	b.want("TAG-R3 missed while it is off", must2(b.Missed(StepTwenty)), 0)
	b.must(b.SwitchOnStep(ids[0]))
	b.want("TAG-R3 tried again", must2(b.AgainRun(run.ID, b.now)), true)
	b.want("TAG-R3 to be done", b.due(), "m1 twenty")
	b.must(b.RunDone(b.claims("m1", StepTwenty).ID, "Saved", b.now))
}

// TestATagTypedWithItsMarksApartIsTheSame: no message has it twice, and it is taken off and looked
// for however it is typed.
func TestATagTypedWithItsMarksApartIsTheSame(t *testing.T) { // TAG-AC5, E2, I4
	t.Parallel()
	b := inMemoryBox(t)
	b.hasFor("mu\u0308s\u0327teri", "f1", mailTo)
	b.comes("m1", 9)
	b.tags("m1", "Mu\u0308s\u0327teri")
	b.want("TAG-AC5 its runs", b.ran("m1"), "email waits 0")
	b.want("TAG-AC5 as it is shown", b.tagged("m1"), "Müşteri")
	if added, err := b.Tag("m1", "müşteri", false, b.later()); added || err != nil {
		t.Errorf("TAG-AC5 typed the other way: %v, %v; want nothing new", added, err)
	}
	b.untags("m1", "MU\u0308S\u0327TERI")
	b.want("TAG-AC5 taken off", b.tagged("m1")+", "+b.ran("m1"), ", email left_out untagged 0")
}

// TestAPauseOutlastsItsTag: the other program asked to be left alone until a time, and whoever takes
// a tag off and puts it back has said nothing of that. A row of pauses ends as it would have.
func TestAPauseOutlastsItsTag(t *testing.T) { // TAG-AC5, E3, I3
	t.Parallel()
	pauses := func(b *box, id string) error { return b.RunFailed(id, WhyPutOff, "", b.now, b.now.Add(time.Hour)) }
	for name, ends := range map[string]func(b *box, run string) (first, until time.Time){
		"it waits for the end": func(b *box, run string) (first, until time.Time) {
			b.must(pauses(b, run))
			b.untags("m1", forLead)
			return b.now.Add(-time.Minute), b.now.Add(59 * time.Minute)
		},
		"it is paused for the second time": func(b *box, run string) (first, until time.Time) {
			first = b.now
			b.must(pauses(b, run))
			b.now = b.now.Add(time.Hour)
			b.must(pauses(b, b.claims("m1", StepEmail).ID))
			b.untags("m1", forLead)
			return first, b.now.Add(59 * time.Minute)
		},
		"it is asked for while the tag is gone": func(b *box, run string) (first, until time.Time) {
			b.untags("m1", forLead)
			b.must(pauses(b, run))
			return b.now, b.now.Add(time.Hour)
		},
		"for the second time while it is gone": func(b *box, run string) (first, until time.Time) {
			first = b.now
			b.must(pauses(b, run))
			b.now = b.now.Add(time.Hour)
			run = b.claims("m1", StepEmail).ID
			b.untags("m1", forLead)
			b.must(pauses(b, run))
			return first, b.now.Add(time.Hour)
		},
		"its claim is given back while it is gone": func(b *box, run string) (first, until time.Time) {
			first = b.now
			b.must(pauses(b, run))
			b.now = b.now.Add(time.Hour)
			until, run = b.now, b.claims("m1", StepEmail).ID
			b.untags("m1", forLead)
			b.must(b.RunPutBack(run, time.Time{}))
			return first, until
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.hasFor(forLead, "f1", mailTo)
			b.comes("m1", 9)
			b.tags("m1", forLead)
			first, until := ends(b, b.claims("m1", StepEmail).ID)
			for range 2 {
				b.want("TAG-AC5 without the tag", b.ran("m1"), "email left_out untagged 0")
				b.tags("m1", forLead)
				b.want("TAG-AC5 with it again", b.ran("m1"), "email waits put_off 0")
				if run := b.runOf("m1", StepEmail); !run.NotBefore.Equal(until) || !run.PutOff.Equal(first) {
					t.Errorf("TAG-AC5 it waits until %v, put off since %v; want %v, since %v", run.NotBefore, run.PutOff, until, first)
				}
				b.untags("m1", forLead)
			}
			b.tags("m1", forLead)
			if b.now.Before(until) {
				b.want("TAG-AC5 to be done before the end", b.due(), "")
				b.now = until
			}
			b.want("TAG-AC5 to be done at the end", b.due(), "m1 email")
		})
	}
	t.Run("a try that failed", func(t *testing.T) {
		t.Parallel()
		b := inMemoryBox(t)
		b.hasFor(forLead, "f1", mailTo)
		b.comes("m1", 9)
		b.tags("m1", forLead)
		again := b.now.Add(time.Hour)
		b.must(b.RunFailed(b.claims("m1", StepEmail).ID, "", "It did not answer", b.now, again))
		b.untags("m1", forLead)
		b.tags("m1", forLead)
		if run := b.runOf("m1", StepEmail); !run.NotBefore.Equal(again) || !run.PutOff.IsZero() || run.Tries != 1 {
			t.Errorf("TAG-AC5 the run is %+v, want its second try at %v", run, again)
		}
		b.want("TAG-AC5 to be done before", b.due(), "")
	})
}

// TestTheLastTryIsTheLastWithoutItsTagToo: nobody lived to say what came of it, so it may have
// arrived, and a tag that goes and comes must not send it once more.
func TestTheLastTryIsTheLastWithoutItsTagToo(t *testing.T) { // TAG-AC5, E3, I3
	t.Parallel()
	failed := fmt.Sprintf("email failed tries %d", RunTries)
	for name, tc := range map[string]struct {
		untagged bool // while the last try is under way, and not after it
		ends     func(b *box, run string) error
	}{
		"the tag is taken off after it": {false, func(*box, string) error { return nil }},
		"the tag is taken off during it": {true, func(b *box, run string) error {
			_, _, mine, err := b.ClaimRun(run, b.now)
			if mine {
				return errors.New("a worker has it once more")
			}
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.hasFor(forLead, "f1", mailTo)
			b.comes("m1", 9)
			b.tags("m1", forLead)
			var run Run
			for n := range RunTries {
				run = b.claims("m1", StepEmail)
				if n < RunTries-1 {
					b.must(b.RunFailed(run.ID, "", "It did not answer", b.now, b.now))
				}
			}
			if tc.untagged {
				b.untags("m1", forLead)
			}
			b.now = b.now.Add(ClaimedFor + time.Minute)
			if !tc.untagged {
				b.untags("m1", forLead)
			}
			b.must(tc.ends(b, run.ID))
			b.want("TAG-AC5 without the tag", b.ran("m1"), failed)
			b.want("TAG-AC5 it says", b.runOf("m1", StepEmail).Said, CutOff)
			b.tags("m1", forLead)
			b.want("TAG-AC5 with it again", b.ran("m1"), failed)
			b.now = b.now.Add(24 * time.Hour)
			b.want("TAG-AC5 to be done a day later", b.due(), "")
		})
	}
	t.Run("one before the last is not", func(t *testing.T) {
		t.Parallel()
		b := inMemoryBox(t)
		b.hasFor(forLead, "f1", mailTo)
		b.comes("m1", 9)
		b.tags("m1", forLead)
		b.claims("m1", StepEmail)
		b.now = b.now.Add(ClaimedFor + time.Minute)
		b.untags("m1", forLead)
		b.want("TAG-AC5 without the tag", b.ran("m1"), "email left_out untagged 1")
		b.tags("m1", forLead)
		b.want("TAG-AC5 with it again", b.ran("m1"), "email waits 1")
	})
}

// TestAStepSwitchedOffIsNotTakenUpByItsTag: to switch it off is for good for what it was at,
// whatever becomes of the tag and of the step until that ends.
func TestAStepSwitchedOffIsNotTakenUpByItsTag(t *testing.T) { // TAG-AC5, E3
	t.Parallel()
	b := inMemoryBox(t)
	b.now = time.Now().UTC().Truncate(time.Second) // by which a step is switched off
	ids := b.hasFor(forLead, "f1", mailTo)
	b.comes("m1", 9)
	b.tags("m1", forLead)
	run := b.claims("m1", StepEmail)
	b.must(b.SwitchOffStep(ids[0]))
	b.want("TAG-AC5 its run is still under way", b.ran("m1"), "email waits off 1")
	b.untags("m1", forLead)
	b.tags("m1", forLead)
	b.must(b.SwitchOnStep(ids[0]))
	b.must(b.RunFailed(run.ID, "", "It did not answer", b.now, b.now))
	b.want("TAG-AC5 its run", b.ran("m1"), "email left_out off 1")
	b.want("TAG-AC5 to be done", b.due(), "")
}

// TestNotSpamDoesNotTakeUpAClaimThatWasGivenBack, by a program that ends, once the tag is gone.
func TestNotSpamDoesNotTakeUpAClaimThatWasGivenBack(t *testing.T) { // TAG-AC5, E3, E5
	t.Parallel()
	b := inMemoryBox(t)
	b.hasFor(forLead, "f1", mailTo)
	b.comes("m1", 9)
	b.tags("m1", forLead)
	run := b.claims("m1", StepEmail)
	b.untags("m1", forLead)
	b.marked("m1")
	b.must(b.RunPutBack(run.ID, time.Time{}))
	b.want("TAG-AC5 its run", b.ran("m1"), "email left_out untagged 0")
	b.release(99, "m1")
	b.want("TAG-AC5 given back it is", b.ran("m1"), "email left_out untagged 0")
	b.want("TAG-AC5 to be done", b.due(), "")
}

// TestNotSpamTakesUpNothingWhoseTagIsGoneAndStepWasOff: both can happen to a run while somebody is
// at it, in either order, and to say of one must not hide the other.
func TestNotSpamTakesUpNothingWhoseTagIsGoneAndStepWasOff(t *testing.T) { // TAG-AC5, E3, E5
	t.Parallel()
	untag := func(b *box, _ string) { b.untags("m1", forLead) }
	off := func(b *box, step string) { b.must(b.SwitchOffStep(step)) }
	for name, both := range map[string][2]func(b *box, step string){"off first": {off, untag}, "the tag first": {untag, off}} {
		for what, ends := range map[string]func(b *box, run string) error{
			"failed":     func(b *box, run string) error { return b.RunFailed(run, "", "It did not answer", b.now, b.now) },
			"put off":    func(b *box, run string) error { return b.RunFailed(run, WhyPutOff, "", b.now, b.now) },
			"given back": func(b *box, run string) error { return b.RunPutBack(run, time.Time{}) },
		} {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				b := inMemoryBox(t)
				b.now = time.Now().UTC().Truncate(time.Second) // by which a step is switched off
				step := b.hasFor(forLead, "f1", mailTo)[0]
				b.comes("m1", 9)
				b.tags("m1", forLead)
				run := b.claims("m1", StepEmail).ID
				both[0](b, step)
				both[1](b, step)
				b.must(b.SwitchOnStep(step))
				b.marked("m1")
				b.must(ends(b, run))
				b.release(99, "m1")
				if _, _, mine, err := b.ClaimRun(run, b.later()); mine || err != nil {
					t.Errorf("TAG-AC5 its step runs without the tag: %v, %v", mine, err)
				}
				b.want("TAG-AC5 to be done", b.due(), "")
			})
		}
	}
}
