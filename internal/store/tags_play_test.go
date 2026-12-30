package store

import (
	"cmp"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// played is what a play knows of one step of one message, by what it did itself.
type played struct {
	sent, tries int
	most        int       // tries that it may have
	begun       bool      // a worker has it now
	owed        bool      // it is to be sent in the end
	had         bool      // it was owed at some time
	unsure      bool      // it was switched off while it waited: it may end without
	cut         bool      // its last try was cut off, and nobody has noted that yet
	failed      bool      // it failed for good
	until       time.Time // the other program asked for a pause until then
	old         bool      // its message is from before what the step is for now
	moved       bool      // its step got another tag while somebody was at it
	asked       bool      // somebody asked for it again, though it is old
	free        bool      // it was owed when its step ran for every message: it goes out whatever tags come and go since
	vague       bool      // it had failed by a tag when its step became one for every message: whether it may be tried again after that is not said
	lost        bool      // its message had lost the tag while somebody was at it, and the step is for every one since
}

// ofTags are the steps of a play, by the tag they have at first: "" is for every message, and that
// for "w" waits for a person. Each can get another tag, and keeps its name.
var ofTags = []string{"", "a", "b", "w"}

// TestWhateverHappensAStepForATagRunsOnce, in 800 steps of every kind, by chance, with programs
// that end in between: no step is done twice for a message, or for one that has not its tag, is
// spam, came while the step waited or had another tag, or was never tagged while it was on; none comes in a pause or
// after its last try. At the end each that was owed was done, also where its step was one for every message and got a
// tag since, or the other way round. What came before that, also as spam, is not sent by "Not spam".
func TestWhateverHappensAStepForATagRunsOnce(t *testing.T) { // TAG-R3, TAG-AC5, E1 to E5, E9
	t.Parallel()
	var sum sync.Map
	t.Run("plays", func(t *testing.T) {
		for seed := range uint64(16) {
			t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
				t.Parallel()
				p := newPlay(t, seed)
				for n := range 800 {
					p.b.now = p.b.now.Add(time.Second) // less than a claim lasts, over all of them
					p.log = append(p.log, p.does(n))
					p.holds()
				}
				p.ends()
				sum.Store(seed, p.saw)
			})
		}
	})
	saw := map[string]int{}
	sum.Range(func(_, one any) bool {
		for what, n := range one.(map[string]int) {
			saw[what] += n
		}
		return true
	})
	t.Log(saw)
	for _, what := range []string{"sent because of a tag", "tried again", "not tried again", "paused", "in a pause without its tag", "failed for good", "cut off at the last try", "tagged since it was turned on",
		"under way as its step got another tag", "spam as its step got another tag",
		"owed as its step got its first tag", "owed as its step lost its tag", "sent after its step got a tag",
		"owed as its step got one more tag", "owed as its message lost the tag", "tried again without the tag",
		"not spam, and from before its step was for every message", "not spam, and owed as it came as spam"} {
		if saw[what] < 3 && !t.Failed() {
			t.Errorf("%s: %d times over all plays, so this tests little", what, saw[what])
		}
	}
}

type play struct {
	t      *testing.T
	b      *box
	path   string
	chance *rand.Rand
	log    []string
	on     map[string]bool     // the steps, by their name
	tag    map[string]string   // what each is for now
	waits  bool                // nobody has turned on the one for "w"
	step   map[string]string   // their ids
	ids    []string            // the messages
	held   map[string]bool     // those that are spam now
	never  map[string]bool     // those of them that came as spam, and were never in the inbox
	tags   map[string][]string // of each message, in their order
	of     map[string]map[string]*played
	sent   int            // because of a tag
	saw    map[string]int // how often what is rare has happened
}

func newPlay(t *testing.T, seed uint64) *play {
	path := filepath.Join(t.TempDir(), "work.db")
	p := &play{t: t, b: newBox(t, path), path: path, chance: rand.New(rand.NewPCG(seed, 47)), waits: true, tag: map[string]string{"": "", "a": "a", "b": "b", "w": "w"},
		on: map[string]bool{"": true, "a": true, "b": true}, step: map[string]string{}, held: map[string]bool{}, never: map[string]bool{},
		tags: map[string][]string{}, of: map[string]map[string]*played{}, saw: map[string]int{}}
	// Some writes go by the clock of the computer, and a claim that is a year off holds for none.
	p.b.now = time.Now().UTC().Truncate(time.Second)
	p.step[""] = p.b.hasFor("", "f1", hookTo)[0]
	p.step["a"] = p.b.hasFor("a", "f1", mailTo)[0]
	p.step["b"] = p.b.hasFor("b", "f1", chatTo)[0]
	p.step["w"] = p.b.waitsFor("w", "f1", "discord https://discord.example/w")[0]
	return p
}

func (p *play) fails(format string, args ...any) {
	p.t.Helper()
	p.t.Fatalf("TAG-AC5 "+format+". The last steps:\n%s", append(args, strings.Join(p.log[max(0, len(p.log)-25):], "\n"))...)
}

func (p *play) does(n int) string {
	p.t.Helper()
	b, pick := p.b, p.chance.IntN(24)
	if pick == 0 || len(p.ids) == 0 {
		id, spam := fmt.Sprint("m", n), p.chance.IntN(3) == 0
		if spam {
			p.b.must(second(b.TakeHeldSubmission(b.typed(id, "f1"), 9, 6, reasons, b.limits(999, 999))))
		} else {
			p.b.must(second(b.TakeSubmission(b.typed(id, "f1"), NoLimit())))
		}
		p.held[id], p.never[id] = spam, spam
		p.ids, p.of[id] = append(p.ids, id), map[string]*played{}
		for _, tag := range ofTags {
			every := !spam && p.on[tag] && p.tag[tag] == ""
			p.of[id][tag] = &played{owed: every, had: every, most: RunTries}
		}
		return fmt.Sprint("comes ", id, ", spam: ", spam)
	}
	// The newest few, so that much happens to one.
	id := p.ids[max(0, len(p.ids)-1-p.chance.IntN(4))]
	tag := ofTags[1+p.chance.IntN(3)]
	if pick < 10 && p.chance.IntN(2) == 0 { // rather one in a pause
		var step string
		id, step = p.rather(id, tag, func(step string, one *played) bool { return p.tag[step] != "" && one.until.After(b.now) })
		tag = cmp.Or(p.tag[step], tag) // one for every message has none
	}
	has := slices.Contains(p.tags[id], tag)
	switch {
	case pick < 7:
		added, err := b.Tag(id, []string{tag, strings.ToUpper(tag), " " + tag}[p.chance.IntN(3)], p.chance.IntN(2) == 0, b.now)
		if p.held[id] {
			if added || !errors.Is(err, ErrTagHeld) {
				p.fails("%s is spam and gets the tag %s: %v, %v", id, tag, added, err)
			}
			return "no tag on spam " + id
		}
		if err != nil || added == has {
			p.fails("the tag %s on %s, which has it: %v; new: %v, %v", tag, id, has, added, err)
		}
		if added {
			p.tags[id] = append(p.tags[id], tag)
			for step, one := range p.of[id] {
				if p.tag[step] != tag {
					continue
				}
				if step == "w" && one.old {
					p.saw["tagged since it was turned on"]++
				}
				if p.on[step] && !one.old && one.sent == 0 && !one.failed && !one.cut {
					one.owed, one.had = true, true
				}
			}
		}
		return fmt.Sprint("tag ", tag, " on ", id, ", new: ", added)
	case pick < 10:
		gone, err := b.Untag(id, tag, b.now)
		if p.held[id] {
			if gone || has && !errors.Is(err, ErrTagHeld) {
				p.fails("%s is spam and loses the tag %s: %v, %v", id, tag, gone, err)
			}
			return "no untag of spam " + id
		}
		if err != nil || gone != has {
			p.fails("the tag %s off %s, which has it: %v; gone: %v, %v", tag, id, has, gone, err)
		}
		p.tags[id] = slices.DeleteFunc(p.tags[id], func(one string) bool { return one == tag })
		for step, one := range p.of[id] {
			if p.tag[step] != tag {
				continue
			}
			if one.free { // it is not owed because of the tag
				if gone && one.owed {
					p.saw["owed as its message lost the tag"]++
				}
				continue
			}
			one.owed = false
			if gone && one.cut {
				p.isOver(id, step, one)
			}
			if gone && one.until.After(b.now) {
				p.saw["in a pause without its tag"]++
			}
		}
		return fmt.Sprint("untag ", tag, " of ", id, ", gone: ", gone)
	case pick < 12:
		if p.held[id] {
			p.letsIn(id)
			return "not spam " + id
		}
		b.must(second(b.HoldByHand(id, "ada", b.limits(999, 999))))
		p.held[id] = true
		for _, one := range p.of[id] {
			// Whoever says "Not spam" has it sent at once, a last try that was cut off as well.
			one.until = time.Time{}
			// One that is old goes by "Try again" alone, and not by that.
			one.unsure = one.unsure || one.old && !one.free
			if one.cut {
				one.cut, one.unsure, one.most = false, true, one.tries+1
			}
		}
		return "spam " + id
	case pick == 12:
		return p.presses(tag)
	case pick == 13 && p.chance.IntN(2) == 0: // not so often that its clock is hours ahead
		b.must(b.Close())
		p.b = &box{Store: openWork(p.t, p.path), t: p.t, now: b.now}
		p.each(func(id, tag string, one *played) bool {
			if one.begun {
				one.begun, one.lost, one.cut = false, false, one.tries >= RunTries && !one.moved
				one.owed = one.owed && !one.cut
				if one.cut {
					p.saw["cut off at the last try"]++
				}
			}
			return false
		})
		p.b.now = p.b.now.Add(ClaimedFor + time.Minute) // the claims of the one that ended are over
		return "the program ends, and starts"
	case pick == 14 && p.chance.IntN(5) == 0:
		return p.changes(ofTags[p.chance.IntN(len(ofTags))], ofTags[p.chance.IntN(len(ofTags))])
	case pick < 16:
		return p.again(p.rather(id, ofTags[p.chance.IntN(len(ofTags))], func(_ string, one *played) bool { return one.failed }))
	default:
		return p.works(pick < 20)
	}
}

// letsIn has somebody say "Not spam". One that comes to the inbox for the first time gets the steps for
// every message that are on, but for one that was made so after it came. So may one that has no run yet, as
// each of them was off when it came (phase 4).
func (p *play) letsIn(id string) {
	p.t.Helper()
	before, err := p.b.Runs(id)
	p.b.must(err)
	p.b.release(999, id)
	for step, one := range p.of[id] {
		if p.tag[step] != "" || !p.on[step] {
			continue
		}
		switch {
		case one.old && !one.had && !one.free && !one.unsure:
			p.saw["not spam, and from before its step was for every message"]++
		case p.never[id] && !one.old:
			one.owed, one.had = true, true
			p.saw["not spam, and owed as it came as spam"]++
		case len(before) == 0 && !one.old:
			one.had, one.unsure = true, true
		}
	}
	p.held[id], p.never[id] = false, false
}

// rather is one step of a message of which is so, by chance, or else the one that was picked.
func (p *play) rather(id, tag string, is func(tag string, one *played) bool) (string, string) {
	p.each(func(of, by string, one *played) bool {
		if is(by, one) && p.chance.IntN(3) == 0 {
			id, tag = of, by
			return true
		}
		return false
	})
	return id, tag
}

// presses has somebody switch a step on or off, or turn on the one that waits.
func (p *play) presses(tag string) string {
	p.t.Helper()
	b := p.b
	switch {
	case tag == "w" && p.waits:
		if err := b.SwitchOnStep(p.step[tag]); !errors.Is(err, ErrStepWaits) {
			p.fails("the step that waits is switched on: %v", err)
		}
		if p.chance.IntN(2) > 0 {
			return "nobody turns it on"
		}
		p.anew("w", func(shown Step) error {
			turned, err := b.TurnOn(shown)
			if !turned {
				p.fails("w is not turned on: %v", err)
			}
			return err
		})
		p.on["w"], p.waits = true, false
		return "turned on w"
	case !p.on[tag]:
		b.must(b.SwitchOnStep(p.step[tag]))
		p.on[tag] = true
		return "on " + tag
	case p.chance.IntN(3) > 0:
		return "nobody presses"
	}
	b.must(b.SwitchOffStep(p.step[tag]))
	p.on[tag] = false
	for _, of := range p.of {
		if one := of[tag]; one.had {
			one.owed, one.unsure = false, true
		}
	}
	return "off " + tag
}

// changes has somebody give a step another tag, its first one, or none any more, and with it another address.
func (p *play) changes(step, tag string) string {
	p.t.Helper()
	if step == "w" && p.waits || p.tag[step] == tag {
		return "no other tag for " + step
	}
	p.anew(step, func(shown Step) error {
		shown.OnlyTag, shown.Target = tag, shown.Target+"x"
		if tag != "" && p.chance.IntN(2) == 0 { // which keeps the tag where one says none
			return p.b.SaveStep(shown)
		}
		return p.b.ChangeStep(shown)
	})
	free := p.tag[step] == "" || tag == ""
	for id, of := range p.of {
		one := of[step]
		if p.never[id] { // nothing is owed yet, and it came before this
			continue
		}
		if free { // what is owed stays so
			// One of every message has its rule from the start, also where it failed.
			if one.free = one.free || one.owed || one.unsure || one.had && tag != ""; one.owed && !one.unsure && !p.held[id] {
				p.saw[map[bool]string{true: "owed as its step lost its tag", false: "owed as its step got its first tag"}[tag == ""]]++
			}
			one.vague = one.vague || one.failed && tag == ""
			one.lost = one.lost || one.begun && !one.owed && !one.moved
			continue
		}
		if one.free { // whichever tag the step has
			if one.owed {
				p.saw["owed as its step got one more tag"]++
			}
			continue
		}
		if one.had = false; one.begun {
			one.moved = true
			p.saw["under way as its step got another tag"]++
		} else if one.owed && p.held[id] {
			p.saw["spam as its step got another tag"]++
		}
		one.owed, one.cut, one.asked = false, false, false
	}
	p.tag[step] = tag
	said := fmt.Sprintf("%q is for %q now", step, tag)
	if tag == "" { // rather what is spam from before is let in right after
		for _, id := range slices.Backward(p.ids) {
			if p.held[id] && p.of[id][step].old && !p.of[id][step].had {
				p.letsIn(id)
				return said + ", and not spam " + id
			}
		}
	}
	return said
}

// anew has a person do what makes a step a new rule: every message there is came before it. That
// holds from the moment of the computer's clock, which is put to that of the play once it is seen,
// in whichever columns of the step it was written.
func (p *play) anew(step string, do func(shown Step) error) {
	p.t.Helper()
	b, from := p.b, time.Now().Truncate(time.Second)
	shown := func() Step {
		all, err := b.Steps("f1")
		b.must(err)
		return all[slices.IndexFunc(all, func(o Step) bool { return o.ID == p.step[step] })]
	}
	was := p.moments(step)
	b.must(do(shown()))
	if now := shown(); now.OnlyTag != "" && (now.AddedAt.Before(from) || now.AddedAt.After(time.Now())) {
		p.fails("%q was changed at %v, and is from %v", step, from, now.AddedAt)
	}
	for column, at := range p.moments(step) {
		if column == "added_at" || at != "" && at != was[column] {
			b.must(second(b.DB().Exec("UPDATE steps SET "+column+" = ? WHERE id = ?", stamp(b.now), p.step[step])))
		}
	}
	for _, of := range p.of {
		of[step].old = true
	}
}

// moments are the times that a step has, by their columns.
func (p *play) moments(step string) map[string]string {
	p.t.Helper()
	b, out := p.b, map[string]string{}
	columns, err := dbconn.All(b.DB(), func(row dbconn.RowScanner) (name string, err error) { return name, row.Scan(&name) },
		"SELECT name FROM pragma_table_info('steps') WHERE type = 'DATETIME'")
	b.must(err)
	for _, column := range columns {
		var at string
		b.must(b.DB().QueryRow("SELECT CAST("+column+" AS TEXT) FROM steps WHERE id = ?", p.step[step]).Scan(&at))
		out[column] = at
	}
	return out
}

// has says whether a step is for a message, by the tags that it has or by what it was for before.
func (p *play) has(id, step string) bool {
	return p.of[id][step].free || p.tag[step] == "" || slices.Contains(p.tags[id], p.tag[step])
}

// again has somebody press "Try again" on a step of a message, which is for one that failed, is on,
// and is of a message in the inbox that has its tag.
func (p *play) again(id, tag string) string {
	p.t.Helper()
	one := p.of[id][tag]
	all, err := p.b.Runs(id)
	p.b.must(err)
	at := slices.IndexFunc(all, func(r Run) bool { return r.StepID == p.step[tag] })
	if at < 0 {
		return "nothing to try again"
	}
	mine, err := p.b.AgainRun(all[at].ID, p.b.now)
	p.b.must(err)
	if want := one.failed && p.on[tag] && !p.held[id] && p.has(id, tag); mine != want && !one.vague {
		p.fails("%q of %s is tried again: %v, want %v; it was %+v", tag, id, mine, want, all[at])
	}
	if !mine {
		if one.failed {
			p.saw["not tried again"]++
		}
		return fmt.Sprintf("not tried again: %q of %s", tag, id)
	}
	p.saw["tried again"]++
	if p.tag[tag] != "" && !slices.Contains(p.tags[id], p.tag[tag]) {
		p.saw["tried again without the tag"]++
	}
	one.failed, one.cut, one.owed, one.had, one.unsure, one.until, one.most = false, false, true, true, one.vague, time.Time{}, max(one.tries, RunTries)+1
	one.tries, one.asked, one.moved = one.most-1, one.old, false
	return fmt.Sprintf("tried again: %q of %s", tag, id)
}

// isOver fails unless a run whose last try was cut off is noted as failed, or left out where its
// step was switched off.
func (p *play) isOver(id, tag string, one *played) {
	p.t.Helper()
	run := p.run(id, tag)
	one.cut, one.failed = false, run.State == RunFails
	if !one.failed && !(one.unsure && run.State == RunIsOut && run.Why == WhyOff) || one.failed && run.Said != CutOff {
		p.fails("the last try of %q of %s was cut off, and it is %+v", tag, id, run)
	}
}

// works has a worker claim one that is due, and with ends has one that is under way end.
func (p *play) works(ends bool) string {
	p.t.Helper()
	b := p.b
	if ends {
		did := "nobody is at one"
		p.each(func(id, tag string, one *played) bool {
			if !one.begun {
				return false
			}
			one.begun = false
			run := p.run(id, tag).ID
			// Without its tag it is over, and with the mark of spam it waits for "Not spam".
			spam := p.held[id] && p.has(id, tag) && !one.lost
			one.lost = false
			if spam { // and is sent once more then, whatever its tries
				one.most = max(one.most, one.tries+1)
			}
			if one.moved { // it is noted by its old rule, and never goes again by itself
				defer func() {
					one.moved, one.owed, one.until = false, false, time.Time{}
					one.failed = p.run(id, tag).State == RunFails
				}()
			}
			switch {
			case p.chance.IntN(5) == 0:
				until := b.now.Add(time.Duration(1+p.chance.IntN(300)) * time.Second)
				b.must(b.RunFailed(run, WhyPutOff, "", b.now, until))
				if !spam { // of which nothing is noted
					one.tries, one.until = one.tries-1, until
				}
				p.saw["paused"]++
				did = fmt.Sprintf("paused %q of %s", tag, id)
			case p.chance.IntN(3) > 0 && one.tries < RunTries:
				b.must(b.RunFailed(run, "", "It did not answer", b.now, b.now.Add(time.Second)))
				did = fmt.Sprintf("failed %q of %s", tag, id)
			case p.chance.IntN(3) == 0:
				b.must(b.RunFailed(run, WhyRefused, "It is gone", b.now, time.Time{}))
				if !spam {
					one.failed, one.owed = true, false
					p.saw["failed for good"]++
				}
				if one.unsure && p.run(id, tag).State == RunIsOut { // its step was off, so the mark of spam counts
					one.failed, one.most = false, max(one.most, one.tries+1)
				}
				did = fmt.Sprintf("failed for good %q of %s", tag, id)
			default:
				p.isDone(id, tag, one)
				did = fmt.Sprintf("done %q of %s", tag, id)
			}
			return true
		})
		return did
	}
	due, _, err := b.DueRuns(b.now, 0)
	b.must(err)
	if len(due) == 0 {
		return "none is due"
	}
	return p.claims(due[p.chance.IntN(len(due))])
}

// each is what the play knows, always in one order, so that a seed is one play.
func (p *play) each(do func(id, tag string, one *played) (over bool)) {
	for _, id := range p.ids {
		for _, tag := range ofTags {
			if do(id, tag, p.of[id][tag]) {
				return
			}
		}
	}
}

// isDone has the worker of a run say that it was sent.
func (p *play) isDone(id, tag string, one *played) {
	p.t.Helper()
	p.b.must(p.b.RunDone(p.run(id, tag).ID, "Sent", p.b.now))
	one.begun, one.owed, one.sent = false, false, one.sent+1
	switch {
	case one.free && p.tag[tag] != "":
		p.saw["sent after its step got a tag"]++
	case p.tag[tag] != "":
		p.sent++
	}
}

func (p *play) run(id, tag string) Run {
	p.t.Helper()
	all, err := p.b.Runs(id)
	p.b.must(err)
	at := slices.IndexFunc(all, func(r Run) bool { return r.StepID == p.step[tag] })
	if at < 0 {
		p.fails("%s has no run of %q", id, tag)
	}
	return all[at]
}

// claims has a worker take a run, which is what sends it.
func (p *play) claims(run Run) string {
	p.t.Helper()
	tag := ""
	for of, id := range p.step {
		if id == run.StepID {
			tag = of
		}
	}
	id, one := run.SubmissionID, p.of[run.SubmissionID][tag]
	_, _, mine, err := p.b.ClaimRun(run.ID, p.b.now)
	p.b.must(err)
	if !mine {
		if one.cut {
			p.isOver(id, tag, one)
			return fmt.Sprintf("over since its last try: %q of %s", tag, id)
		}
		if one.owed && !one.unsure && !p.held[id] {
			p.fails("%q of %s is owed, due, and not to be had: it was %+v, and is %+v", tag, id, run, p.run(id, tag))
		}
		return fmt.Sprintf("not to be had: %q of %s", tag, id)
	}
	switch {
	case one.sent > 0:
		p.fails("%q of %s is sent for a second time", tag, id)
	case one.begun:
		p.fails("%q of %s is sent by two at once", tag, id)
	case p.held[id]:
		p.fails("%q of %s is sent, which is spam", tag, id)
	case !p.on[tag]:
		p.fails("%q of %s is sent, and the step is off", tag, id)
	case !p.has(id, tag):
		p.fails("%q of %s is sent, which has the tags %q", tag, id, p.tags[id])
	case one.old && !one.asked && !one.free:
		p.fails("%q of %s is sent, which came before what the step is for now", tag, id)
	case one.failed || one.cut:
		p.fails("%q of %s is sent, and had failed for good", tag, id)
	case p.b.now.Before(one.until):
		p.fails("%q of %s is sent at %v, in a pause until %v", tag, id, p.b.now, one.until)
	case one.tries >= one.most:
		p.fails("%q of %s is tried for the %d. time, of %d", tag, id, one.tries+1, one.most)
	}
	one.begun, one.tries = true, one.tries+1
	return fmt.Sprintf("claimed %q of %s", tag, id)
}

// holds fails unless each message has its tags, and one run at most of each step.
func (p *play) holds() {
	p.t.Helper()
	all, err := p.b.TagsOf(p.ids)
	p.b.must(err)
	for _, id := range p.ids {
		var keys []string
		for _, one := range all[id] {
			keys = append(keys, one.Key)
		}
		if !slices.Equal(keys, p.tags[id]) {
			p.fails("%s has the tags %q, want %q", id, keys, p.tags[id])
		}
		runs, err := p.b.Runs(id)
		p.b.must(err)
		seen := map[string]bool{}
		for _, one := range runs {
			if seen[one.StepID] {
				p.fails("%s has two runs of one step", id)
			}
			seen[one.StepID] = true
		}
	}
}

// ends lets all in, gives back what is under way, and does what is due until none is.
func (p *play) ends() {
	p.t.Helper()
	b := p.b
	for _, id := range p.ids {
		if p.held[id] {
			p.letsIn(id)
		}
	}
	p.each(func(id, tag string, one *played) bool {
		if one.begun {
			one.begun, one.tries = false, one.tries-1
			b.must(b.RunPutBack(p.run(id, tag).ID, time.Time{}))
		}
		return false
	})
	b.now = b.now.Add(time.Hour)
	for range len(p.ids)*len(ofTags) + 1 {
		due, _, err := b.DueRuns(b.now, 0)
		b.must(err)
		if len(due) == 0 {
			break
		}
		p.log = append(p.log, "at the end "+p.claims(due[0]))
		p.each(func(id, tag string, one *played) bool {
			if one.begun {
				p.isDone(id, tag, one)
			}
			return false
		})
	}
	p.holds()
	p.each(func(id, tag string, one *played) bool {
		if one.owed && !one.unsure {
			p.fails("%q of %s was never sent: it is %+v", tag, id, p.run(id, tag))
		}
		return false
	})
	inbox, err := b.CountAllSubmissions(access.AllForms())
	b.must(err)
	p.t.Logf("%d messages, and %d were sent because of a tag", inbox, p.sent)
	p.saw["sent because of a tag"] = p.sent
	if inbox != len(p.ids) {
		p.t.Errorf("%d are in the inbox, want %d", inbox, len(p.ids))
	}
}
