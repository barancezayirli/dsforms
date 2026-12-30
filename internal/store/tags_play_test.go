package store

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// played is what a play knows of one step of one message, by what it did itself.
type played struct {
	claimed, sent int
	begun         bool // a worker has it now
	owed          bool // it is to be sent in the end
	had           bool // it was owed at some time
	unsure        bool // it was switched off, or cut off, while it waited: it may end without
}

// TestWhateverHappensAStepForATagRunsOnce, in 400 steps of every kind, by chance, with programs
// that end in between: no step is done twice for a message, or for one that has not its tag, is
// spam or was never tagged while it was on. At the end each that was owed was done.
func TestWhateverHappensAStepForATagRunsOnce(t *testing.T) { // TAG-R3, TAG-AC5, E1 to E5
	t.Parallel()
	for seed := range uint64(6) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			p := newPlay(t, seed)
			for n := range 400 {
				p.b.now = p.b.now.Add(time.Second) // less than a claim lasts, over all of them
				p.log = append(p.log, p.does(n))
				p.holds()
			}
			p.ends()
		})
	}
}

type play struct {
	t      *testing.T
	b      *box
	path   string
	chance *rand.Rand
	log    []string
	on     map[string]bool     // the steps, by their tag; "" is for every message
	step   map[string]string   // their ids
	ids    []string            // the messages
	held   map[string]bool     // those that are spam now
	tags   map[string][]string // of each message, in their order
	of     map[string]map[string]*played
	sent   int // because of a tag
}

func newPlay(t *testing.T, seed uint64) *play {
	path := filepath.Join(t.TempDir(), "work.db")
	p := &play{t: t, b: newBox(t, path), path: path, chance: rand.New(rand.NewPCG(seed, 47)),
		on: map[string]bool{"": true, "a": true, "b": true}, step: map[string]string{}, held: map[string]bool{},
		tags: map[string][]string{}, of: map[string]map[string]*played{}}
	p.step[""] = p.b.hasFor("", "f1", hookTo)[0]
	p.step["a"] = p.b.hasFor("a", "f1", mailTo)[0]
	p.step["b"] = p.b.hasFor("b", "f1", chatTo)[0]
	return p
}

func (p *play) fails(format string, args ...any) {
	p.t.Helper()
	p.t.Fatalf("TAG-AC5 "+format+". The last steps:\n%s", append(args, strings.Join(p.log[max(0, len(p.log)-25):], "\n"))...)
}

func (p *play) does(n int) string {
	p.t.Helper()
	b, pick := p.b, p.chance.IntN(20)
	if pick == 0 || len(p.ids) == 0 {
		id := fmt.Sprint("m", n)
		p.b.must(second(b.TakeSubmission(b.typed(id, "f1"), NoLimit())))
		p.ids = append(p.ids, id)
		p.of[id] = map[string]*played{"": {owed: true}, "a": {}, "b": {}}
		return "comes " + id
	}
	// The newest few, so that much happens to one.
	id := p.ids[max(0, len(p.ids)-1-p.chance.IntN(4))]
	tag := []string{"a", "b"}[p.chance.IntN(2)]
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
			if one := p.of[id][tag]; p.on[tag] && one.sent == 0 {
				one.owed, one.had = true, true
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
		p.of[id][tag].owed = false
		return fmt.Sprint("untag ", tag, " of ", id, ", gone: ", gone)
	case pick < 12:
		if p.held[id] {
			b.release(999, id)
			p.held[id] = false
			return "not spam " + id
		}
		b.must(second(b.HoldByHand(id, "ada", b.limits(999, 999))))
		p.held[id] = true
		return "spam " + id
	case pick == 12:
		if !p.on[tag] {
			b.must(b.SwitchOnStep(p.step[tag]))
			p.on[tag] = true
			return "on " + tag
		}
		if p.chance.IntN(3) > 0 {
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
	case pick == 13:
		b.must(b.Close())
		p.b = &box{Store: openWork(p.t, p.path), t: p.t, now: b.now}
		for _, of := range p.of {
			for _, one := range of {
				if one.begun {
					one.begun, one.unsure = false, one.unsure || one.claimed >= RunTries
				}
			}
		}
		p.b.now = p.b.now.Add(ClaimedFor + time.Minute) // the claims of the one that ended are over
		return "the program ends, and starts"
	default:
		return p.works(pick < 16)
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
			if p.chance.IntN(3) == 0 && one.claimed < RunTries-1 {
				b.must(b.RunFailed(p.run(id, tag).ID, "", "It did not answer", b.now, b.now.Add(time.Second)))
				did = fmt.Sprintf("failed %q of %s", tag, id)
				return true
			}
			p.isDone(id, tag, one)
			did = fmt.Sprintf("done %q of %s", tag, id)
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
		for _, tag := range []string{"", "a", "b"} {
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
	if tag != "" {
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
		if one.owed && !one.unsure && !p.held[id] {
			p.fails("%q of %s is owed, due, and not to be had", tag, id)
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
	case tag != "" && !slices.Contains(p.tags[id], tag):
		p.fails("%q of %s is sent, which has the tags %q", tag, id, p.tags[id])
	}
	one.begun, one.claimed = true, one.claimed+1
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
			b.release(999, id)
			p.held[id] = false
		}
	}
	p.each(func(id, tag string, one *played) bool {
		if one.begun {
			one.begun = false
			b.must(b.RunPutBack(p.run(id, tag).ID, time.Time{}))
		}
		return false
	})
	b.now = b.now.Add(time.Hour)
	for range len(p.ids)*3 + 1 {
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
	if inbox != len(p.ids) || p.sent < 5 {
		p.t.Errorf("%d are in the inbox of %d, and %d were sent because of a tag, so this tests little", inbox, len(p.ids), p.sent)
	}
}
