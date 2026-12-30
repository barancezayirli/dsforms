// Package steps does what happens after a submit: the runs that the store has written down.
package steps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/textproto"
	"slices"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Is is how a try ended.
type Is int

const (
	Failed  Is = iota // it is tried again, up to five times
	Done              // it worked, or it may have, which nobody can find out
	Refused           // no try will change the answer
	LeftOut           // it is not done here, now or later
	NotYet            // nothing was tried: not again before NotBefore, or before the next look
)

// Outcome is what came of one try.
type Outcome struct {
	Is        Is
	Why       store.Why // of one that was left out, or of Refused where it is not the other program that did
	Said      string    // one short sentence
	NotBefore time.Time // of Failed and NotYet, where the other side named a time

	Untried bool // of Refused: nobody was asked, so it used up no try
	Unsure  bool // of Done: it may have arrived, which nobody can find out
	// PutOff, of NotYet, says that the other program asked for a pause. That goes on for
	// longestPutOff at most, from the first time: Said is why the run has failed then.
	PutOff bool
	// Nothing is of Done: the step did its work and sent no email or notice.
	Nothing bool
	Err     error // why it did not work, for the log alone: it has no secret
	// To is the address that the email of this step went to, where that isn't the run's target.
	To    string
	After func() // called once what came of it is written down
}

// The sentences that a try is noted with and that Reason says in other words, or not at all.
const (
	saidNotTaken    = "It was not taken"
	SaidSent        = "Sent"
	SaidSentOn      = "Sent. The address passed it on, so it may not have been taken"
	SaidMailRefused = "The mail server refused it"
	// SaidLoginRefused is of a mail server that would not have our login.
	SaidLoginRefused = "The mail server refused the login"
)

// Result is what came of something that was handed over, by what the send said: nil is that it
// was taken, an error with Unconfirmed that it may have been, and a mail server's answer from
// 500 on that no try will change it. A send that says BeforeTheAddress failed before the server
// knew whom it was for: whatever it answered is about us, and is tried again.
func Result(err error) Outcome {
	var unsure interface{ Unconfirmed() string }
	var answer *textproto.Error
	var ours interface{ BeforeTheAddress() string }
	switch {
	case err == nil:
		return Outcome{Is: Done, Said: SaidSent}
	case errors.As(err, &unsure):
		return Outcome{Is: Done, Said: "Handed over, but not confirmed", Unsure: true, Err: err}
	case errors.As(err, &ours):
		return Outcome{Is: Failed, Said: cmp.Or(ours.BeforeTheAddress(), saidNotTaken), Err: err}
	case errors.As(err, &answer) && answer.Code >= 500:
		return Outcome{Is: Refused, Said: SaidMailRefused, Err: err}
	}
	return Outcome{Is: Failed, Said: saidNotTaken, Err: err}
}

// Message is what a step is done with.
type Message struct {
	Form store.Form
	store.Submission
}

// Doer does the steps of one kind. ctx ends when its own time is up, and at a stop.
type Doer interface {
	Do(ctx context.Context, run store.Run, m Message) Outcome
}

// TimeUp is what came of a try that had ctx: one whose own time was up is one that failed,
// however its send says that it ended, and not one that a stop cut off. What may have arrived is
// given back as it is, so that it is not sent again.
func TimeUp(ctx context.Context, err error) error {
	var unsure interface{ Unconfirmed() string }
	if !errors.As(err, &unsure) && errors.Is(ctx.Err(), context.DeadlineExceeded) && errors.Is(err, context.Canceled) {
		return fmt.Errorf("its time was up: %v", err)
	}
	return err
}

// Data is what a Runner needs of the data.
type Data interface {
	GetForm(id string) (store.Form, error)
	AddressRules(forms []string) (map[string]fields.Rules, error)
	Runs(submissionID string) ([]store.Run, error)
	DueRuns(now time.Time, after int) ([]store.Run, int, error)
	ClaimRun(id string, now time.Time) (store.Run, store.Submission, bool, error)
	RunDone(id, said string, now time.Time) error
	RunFailed(id string, why store.Why, said string, now, again time.Time) error
	RunLeftOut(id string, why store.Why, said string, now time.Time) error
	RunPutBack(id string, notBefore time.Time) error
}

// How a Runner goes about it (design/phase-4-after-a-submit.md E3 to E5).
const (
	// Beside is how long the next step of a message waits for the one before.
	Beside = 10 * time.Second
	// ownTime is how long one try has, and EmailTime that of an email, whose server may take
	// its time for each step of the talk. Both are less than the claim on it.
	ownTime   = time.Minute
	EmailTime = 8 * time.Minute
	// longestPutOff is how long the other program may put a run off (design E17).
	longestPutOff = 24 * time.Hour
	// longestWait is between two tries to write what came of a run.
	longestWait = 30 * time.Second
	// aTurn is longer than a write takes to fail that did not wait for its turn.
	aTurn = time.Second
	// atOnce is how many tries of one step are under way, so that the many of one form take
	// no more than that of whoever answers them.
	atOnce = 8
)

// after is how long after a failed try the next one is, by the number that failed. With
// store.RunTries there is none.
var after = [store.RunTries - 1]time.Duration{time.Minute, 10 * time.Minute, time.Hour, 6 * time.Hour}

// After is how long after a failed try the next one is, by the number that failed, which is
// one at least and fewer than store.RunTries.
func After(failed int) time.Duration { return after[failed-1] }

// LastAfter is how long after the first try of a step the last one is.
func LastAfter() (sum time.Duration) {
	for _, one := range after {
		sum += one
	}
	return sum
}

// lastDue is when the last try of a claimed run is due by its schedule, where the run waited for a time: ok is
// false for one that was never put off to one, as one that a person has tried again.
func lastDue(run store.Run) (last time.Time, ok bool) {
	if run.NotBefore.IsZero() {
		return last, false
	}
	last = run.NotBefore
	// The claim has counted the try that is at hand.
	for _, one := range after[min(max(run.Tries-1, 0), len(after)):] {
		last = last.Add(one)
	}
	return last, true
}

// Slow says whether a step of a kind asks another program over many calls, which can take
// long. On the service such runs have places of their own, so that no email and no notice waits
// for one.
func Slow(k store.StepKind) bool { return k == store.StepTwenty }

// Waiter is a Doer whose runs can wait for a turn of its own. Hurried is it as one that waits
// for none, and has the run put back.
type Waiter interface{ Hurried() Doer }

// Runner does the runs of one data file.
type Runner struct {
	Do   map[string]Doer // by store.StepKind
	Data Data
	Work *underway.Work
	Now  func() time.Time // nil is time.Now
	// Stale says of a run that waits, whose own last try was due then, that it is not done any more: that
	// time fell into one in which none was begun. never says that it was not tried and goes to a visitor,
	// who is not written to so long after. nil says it of none.
	Stale func(lastDue time.Time, never bool) bool
	// Until ends every try that is under way, and none begins after: the program has to end.
	// What it cut off was no try. nil ends none.
	Until context.Context

	// Hosted: of what broke the log has no words of a stranger.
	Hosted bool
	// Halted says that no further step is to be begun, while what is under way goes on. nil is
	// never.
	Halted func() bool
	// OneByOne has each step begin only when the one before has ended, however long that takes:
	// for a round, which has one notice under way in its turn.
	OneByOne bool
	// Quiet has no line written about a try that failed: the run says it.
	Quiet bool

	// Later is told when a run is to be tried again. nil is nobody.
	Later func(at time.Time)
	// Ran is told after each try, while that still counts as under way. A stop that ends the
	// steps tells nobody. nil is nobody.
	Ran func()
	// Takes says which kinds are done here, the rest left to others. nil is every kind.
	Takes func(store.StepKind) bool
	// Trouble is told what fails in the data, and nil has the log say it.
	Trouble func(err error)
	// Failed is told of a step that is given up: refused is the address that a mail server would not take
	// the email for, "" where it is none of that. nil is nobody.
	Failed func(refused string)

	mu       sync.Mutex
	busy     map[string]bool // by message: true is that it was asked for again
	arriving map[string]bool // by message: it is being let in (Arriving)
	running  map[string]chan struct{}
	looks    map[string]func() // by message: the look to come is counted, and this says it ended
}

// Hurry has no run of r wait for a turn of its own, for whoever holds what others wait for. It
// is called before the first run.
func (r *Runner) Hurry() {
	for kind, does := range r.Do {
		if one, can := does.(Waiter); can {
			r.Do[kind] = one.Hurried()
		}
	}
}

// Noted is told what came of one run, and whether it is given up with that.
type Noted func(out Outcome, gaveUp bool)

// Arriving keeps these messages, which are about to be let in, for Message and Messages: no
// look for what is due takes one first, so that each is done in the order, and is called in the
// log, as whoever let it in does. over gives up those that will not be asked for: all but the
// ones it is given, which stay kept.
func (r *Runner) Arriving(ids ...string) (over func(but ...string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.arriving == nil {
		r.arriving = map[string]bool{}
	}
	for _, id := range ids {
		r.arriving[id] = true
	}
	return func(but ...string) {
		r.arrived(slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(but, id) })...)
	}
}

func (r *Runner) arrived(ids ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.arriving, id)
	}
}

// from is what had a message done, which is what the log calls it by.
type from int

const (
	fromLook    from = iota // a look for what is due
	fromSubmit              // it has just come in
	fromRestore             // somebody gave it back
	fromTag                 // it got a tag
)

// Run does what a message waits for, itself, and returns when that has ended: the caller
// counts it as under way, and no more than each of its steps is counted besides.
func (r *Runner) Run(id string, noted Noted) {
	if r.ended() {
		return
	}
	runs, err := r.waiting(id)
	if err != nil {
		r.trouble(fmt.Errorf("steps of submission %s: %w", id, err))
		return
	}
	if !r.mine(id, fromLook) {
		return
	}
	r.follow(id, r.counted(runs), noted)
}

// Message begins what a message that was just let in still waits for, and returns at once.
// Where the program has to end, nothing is begun, and what waits is counted as given up.
func (r *Runner) Message(id string) {
	runs, err := r.waiting(id)
	if err != nil {
		r.arrived(id) // the next look does it
		log.Printf("steps of submission %s: %v", id, err)
		return
	}
	r.begin(id, runs, fromSubmit, nil, nil, nil)
}

// Due begins every run that is to be done at a moment, and returns at once. The error is of
// the data.
func (r *Runner) Due(now time.Time) error {
	_, err := r.DueNoted(now, nil)
	return err
}

// DueNoted is Due that tells noted what came of each run, and gives a wait for all it began.
func (r *Runner) DueNoted(now time.Time, noted Noted) (wait func(), err error) {
	var all sync.WaitGroup
	if r.ended() {
		return all.Wait, nil
	}
	var order []string
	messages := map[string][]store.Run{}
	for from := 0; ; {
		runs, last, err := r.Data.DueRuns(now, from)
		if err != nil {
			return all.Wait, err
		}
		if len(runs) == 0 {
			break
		}
		for _, one := range runs {
			if len(messages[one.SubmissionID]) == 0 {
				order = append(order, one.SubmissionID)
			}
			messages[one.SubmissionID] = append(messages[one.SubmissionID], one)
		}
		from = last
	}
	// Those that put somebody on a waitlist go in the order in which they came. Every other step
	// stands in no line, so that a mail server that hangs at one holds up no other message.
	inOrder := &line{stands: inOrderOfArrival}
	for _, id := range order {
		runs := messages[id]
		slices.SortStableFunc(runs, func(a, b store.Run) int { return cmp.Compare(a.Place, b.Place) })
		r.begin(id, runs, fromLook, noted, &all, inOrder)
	}
	return all.Wait, nil
}

func (r *Runner) waiting(id string) ([]store.Run, error) {
	runs, err := r.Data.Runs(id)
	now := r.now()
	return slices.DeleteFunc(runs, func(one store.Run) bool { return one.State != store.RunWaits || !one.Due(now) }), err
}

func (r *Runner) until() context.Context {
	if r.Until == nil {
		return context.Background()
	}
	return r.Until
}

func (r *Runner) ended() bool { return r.until().Err() != nil }

func (r *Runner) now() time.Time {
	if r.Now == nil {
		return time.Now()
	}
	return r.Now()
}

// needsMailServer says that a step of a kind is not done at all where there is no mail server.
// A waitlist step still puts the person on the list there.
func needsMailServer(k store.StepKind) bool { return k == store.StepEmail || k == store.StepFreebie }

// kindOf is what the log of a stop calls a step.
func kindOf(k store.StepKind) string {
	if sendsEmail(k) {
		return "email"
	}
	if k == store.StepTwenty {
		return "twenty"
	}
	return "webhook"
}

// sendsEmail says whether a step of a kind hands an email to the mail server, which may take
// its time.
func sendsEmail(k store.StepKind) bool {
	return k == store.StepEmail || k == store.StepWaitlist || k == store.StepFreebie
}

// inOrderOfArrival says whether a step of a kind has to be done in its turn by a look: a
// waitlist gives its numbers in the order in which people come.
func inOrderOfArrival(k store.StepKind) bool { return k == store.StepWaitlist }

// line has the runs of one kind of several messages go after each other, in the order in which
// the messages join it. A kind has a line of its own, so that nothing waits for what another
// kind of an earlier message waits for.
type line struct {
	stands func(store.StepKind) bool          // which kinds stand in a line
	last   map[store.StepKind]<-chan struct{} // by kind: closed once all before have ended
}

// place is where the runs of one kind of a message stand in their line.
type place struct {
	after <-chan struct{} // closed once those before have ended, nil where none are
	ended chan struct{}   // is closed once these have, and those before them
	runs  sync.WaitGroup  // those that have not ended
}

// job is the runs of one message that are about to be done, each counted as under way.
type job struct {
	runs []store.Run
	done []func()
	by   from
	// places are where its runs stand in a line, by kind. A kind without one waits for nothing.
	places map[store.StepKind]*place
}

func (r *Runner) counted(runs []store.Run) job {
	if r.Takes != nil {
		runs = slices.DeleteFunc(runs, func(one store.Run) bool { return !r.Takes(one.Kind) })
	}
	j := job{runs: runs}
	for _, one := range runs {
		j.done = append(j.done, r.Work.Begin(kindOf(one.Kind)))
	}
	return j
}

// Messages is Message for several that were let in together: the emails of each kind that sends
// one go out one after another, in the order of ids, and nothing else waits for that. It returns
// at once.
func (r *Runner) Messages(ids []string) { r.together(ids, fromRestore) }

// Tagged is Messages for several that got a tag together.
func (r *Runner) Tagged(ids []string) { r.together(ids, fromTag) }

func (r *Runner) together(ids []string, by from) {
	// Counted before this returns, so that no stop misses them.
	r.Work.Go("", func() {
		defer r.arrived(ids...)
		inOrder := &line{stands: sendsEmail}
		for _, id := range ids {
			runs, err := r.waiting(id)
			if err != nil {
				r.trouble(fmt.Errorf("steps of submission %s: %w", id, err))
				continue
			}
			if !r.mine(id, by) {
				continue
			}
			j := r.counted(runs)
			j.by = by
			inOrder.join(&j)
			r.Work.Carry(func() { r.follow(id, j, nil) })
		}
	})
}

// join gives the runs of a job their places, behind those that joined before. A message without
// a run of a kind leaves that kind's line as it is.
func (q *line) join(j *job) {
	for _, run := range j.runs {
		if !q.stands(run.Kind) {
			continue
		}
		at := j.places[run.Kind]
		if at == nil {
			at = &place{after: q.last[run.Kind], ended: make(chan struct{})}
			if q.last == nil {
				q.last = map[store.StepKind]<-chan struct{}{}
			}
			if j.places == nil {
				j.places = map[store.StepKind]*place{}
			}
			q.last[run.Kind], j.places[run.Kind] = at.ended, at
		}
		at.runs.Add(1)
	}
}

// mine says whether the caller is to do a message. One that is kept for whoever lets it in
// is left to them. Where it is being done already it is looked at again afterwards.
func (r *Runner) mine(id string, by from) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if by == fromLook && r.arriving[id] {
		return false
	}
	// In the same breath, so that no look comes between.
	delete(r.arriving, id)
	if _, busy := r.busy[id]; busy {
		r.busy[id] = true
		r.hold(id) // at once: whoever does it may have no step left that counts
		return false
	}
	if r.busy == nil {
		r.busy = map[string]bool{}
	}
	r.busy[id] = false
	return true
}

// begin does the runs of one message one after another, beside whoever asks. inOrder is the
// line it joins, nil for none; a message that somebody else does joins none.
func (r *Runner) begin(id string, runs []store.Run, by from, noted Noted, wait *sync.WaitGroup, inOrder *line) {
	if !r.mine(id, by) {
		return
	}
	// Counted before this returns, so that no stop misses one.
	j := r.counted(runs)
	j.by = by
	if inOrder != nil {
		inOrder.join(&j)
	}
	if wait != nil {
		wait.Add(1)
	}
	// Its runs are counted (counted), and by their kinds alone.
	r.Work.Carry(func() {
		if wait != nil {
			defer wait.Done()
		}
		r.follow(id, j, noted)
	})
}

// hold counts the look to come at a message that was asked for again, so that a stop waits for
// it. Once a stop has begun there is none. r.mu is held.
func (r *Runner) hold(id string) {
	if !r.busy[id] || r.looks[id] != nil {
		return
	}
	done, ok := r.Work.Round("")
	if !ok {
		return
	}
	if r.looks == nil {
		r.looks = map[string]func(){}
	}
	r.looks[id] = done
}

// follow does a message until nobody asked for it again.
func (r *Runner) follow(id string, j job, noted Noted) {
	for {
		r.chain(j, noted)
		r.mu.Lock()
		r.hold(id)
		looked := r.looks[id]
		delete(r.looks, id)
		again := looked != nil && !r.ended()
		if again {
			r.busy[id] = false
		} else {
			delete(r.busy, id)
		}
		r.mu.Unlock()
		if !again {
			if looked != nil {
				looked()
			}
			return
		}
		runs, err := r.waiting(id)
		if err != nil {
			log.Printf("steps of submission %s: %v", id, err)
		}
		// Nothing new starts once a stop has begun: the next start does what waits.
		if r.Work.Stopped() {
			r.mu.Lock()
			delete(r.busy, id)
			r.mu.Unlock()
			looked()
			return
		}
		j = r.counted(runs)
		looked() // after the steps are counted, so that there is no moment without either
	}
}

// chain begins each step when the one before has ended, or has had Beside, and returns when
// all have ended.
func (r *Runner) chain(j job, noted Noted) {
	var all sync.WaitGroup
	// Each line is told as soon as the runs of its kind have ended, whatever else of the message
	// still goes on, and not before those ahead of them have.
	for _, at := range j.places {
		all.Go(func() {
			at.runs.Wait()
			r.inTurn(at.after)
			close(at.ended)
		})
	}
	for i, run := range j.runs {
		at := j.places[run.Kind]
		left := func() {
			if at != nil {
				at.runs.Done()
			}
		}
		if r.Halted != nil && r.Halted() {
			j.done[i]()
			left()
			continue
		}
		if r.ended() {
			r.Work.GiveUp(kindOf(run.Kind))
			j.done[i]()
			left()
			continue
		}
		over := make(chan struct{})
		all.Go(func() {
			defer close(over)
			defer j.done[i]()
			// Before the step counts no more, so that a stop finds the one or the other.
			defer func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				r.hold(run.SubmissionID)
			}()
			defer left()
			if at != nil {
				r.inTurn(at.after)
			}
			r.try(run, j.by, noted)
			// While the step still counts as under way, so what Ran reads is still open.
			if r.Ran != nil && !r.ended() {
				r.Ran()
			}
		})
		var beside <-chan time.Time
		if !r.OneByOne {
			beside = time.After(Beside)
		}
		select {
		case <-over:
		case <-beside:
		case <-r.until().Done():
		}
	}
	all.Wait()
}

// inTurn waits for what goes before. The end of a stop's time ends the wait.
func (r *Runner) inTurn(after <-chan struct{}) {
	if after == nil {
		return
	}
	select {
	case <-after:
	case <-r.until().Done():
	}
}

// turn waits until fewer than atOnce tries of a step are under way. A stop has those that
// wait go on for as long as it lasts, and ends the wait with its time (Until).
func (r *Runner) turn(step string) (done func(), ok bool) {
	r.mu.Lock()
	if r.running == nil {
		r.running = map[string]chan struct{}{}
	}
	places := r.running[step]
	if places == nil {
		places = make(chan struct{}, atOnce)
		r.running[step] = places
	}
	r.mu.Unlock()
	done = func() { <-places }
	select {
	case places <- struct{}{}:
		return done, true
	default:
	}
	select {
	case places <- struct{}{}:
		return done, true
	case <-r.until().Done():
	}
	return nil, false
}

func (r *Runner) try(waiting store.Run, by from, noted Noted) {
	kind := kindOf(waiting.Kind)
	done, ok := r.turn(waiting.StepID)
	if !ok || r.ended() {
		if ok {
			done()
		}
		r.Work.GiveUp(kind)
		return
	}
	defer done()
	// Asked again after the wait for a turn, which can have been long.
	if r.Halted != nil && r.Halted() {
		return
	}
	run, sub, mine, err := r.Data.ClaimRun(waiting.ID, r.now())
	if err != nil {
		r.trouble(fmt.Errorf("claim the %s of submission %s: %w", kind, waiting.SubmissionID, err))
	}
	if err != nil || !mine {
		return
	}
	out := r.do(run, sub, by)
	// One that a stop cut off was no try, also where it may have arrived: it is done again
	// after the start, and may then have gone out twice (design E5). One that is done, or that
	// no try will change, is written down all the same.
	canceled := errors.Is(out.Err, context.Canceled)
	undone := out.Is == Failed || out.Is == NotYet
	if undone && (canceled || r.ended()) || out.Unsure && canceled && r.ended() {
		defer r.Work.GiveUp(kind)
		r.note(run, r.Data.RunPutBack(run.ID, time.Time{}))
		return
	}
	r.write(run, sub.FormID, out, by, noted)
}

// do has the doer of a run do it.
func (r *Runner) do(run store.Run, sub store.Submission, by from) Outcome {
	// It has failed, as one whose tries are used up, so that a person can have it tried again.
	last, ok := lastDue(run)
	// One that goes to whoever sent the message, begun as it came and never tried, carries a time that a run
	// that waits has no other use for (store.TakeSubmission): its last try was due as long after the message.
	never := run.Tries <= 1 && run.NotBefore.IsZero() && !run.At.IsZero()
	if never {
		last, ok = sub.CreatedAt.Add(LastAfter()), true
	}
	if ok && r.Stale != nil && r.Stale(last, never) {
		return Outcome{Is: Refused, Why: store.WhyWaited, Untried: true, Said: "It waited too long to be done"}
	}
	doer := r.Do[string(run.Kind)]
	if doer == nil {
		if needsMailServer(run.Kind) {
			return Outcome{Is: LeftOut, Why: store.WhyNoServer, Said: "No mail server is set up"}
		}
		return Outcome{Is: LeftOut, Why: store.WhyNobodyDoes, Said: "Nothing here does this step"}
	}
	form, err := r.Data.GetForm(sub.FormID)
	if err != nil {
		return Outcome{Is: NotYet, Said: "The form could not be read", Err: err}
	}
	if hasAddressAsked(run.Kind) {
		rules, err := r.Data.AddressRules([]string{sub.FormID})
		if err != nil {
			return Outcome{Is: NotYet, Said: "The form could not be read", Err: err}
		}
		sub.AddressField, _ = rules[sub.FormID].Address(sub.Data)
	}
	var out Outcome
	// The context is made in here too: it asks Until, which is somebody else's code.
	err = safe.Error(func() error {
		has := ownTime
		if sendsEmail(run.Kind) {
			has = EmailTime
		}
		ctx, cancel := context.WithTimeout(r.until(), has)
		defer cancel()
		out = doer.Do(ctx, run, Message{Form: form, Submission: sub})
		out.Err = TimeUp(ctx, out.Err)
		return nil
	})
	var broke *safe.Panic
	if errors.As(err, &broke) {
		// An install says of a new message what it said before there were steps. Where the
		// log has none of the words, it has at least which message it was.
		what := kindOf(run.Kind)
		if by != fromSubmit || r.Hosted {
			what = "the " + what + " of submission " + sub.ID
		}
		log.Printf("panic in %s: %s\n%s", what, broke.Words(r.Hosted), broke.Stack)
		return Outcome{Is: Failed, Said: "It broke"}
	}
	return out
}

// write notes what came of a claimed run.
func (r *Runner) write(run store.Run, form string, out Outcome, by from, noted Noted) {
	now := r.now()
	// One that the other program has put off for a whole day has failed (design E17).
	if out.PutOff && !run.PutOff.IsZero() && now.Sub(run.PutOff) >= longestPutOff {
		out = Outcome{Is: Refused, Said: out.Said}
	}
	gaveUp := false
	var later time.Time
	var said func() error
	switch out.Is {
	case Done:
		said = func() error { return r.Data.RunDone(run.ID, out.Said, now) }
	case Refused:
		gaveUp = true
		why := cmp.Or(out.Why, store.WhyRefused)
		if out.Untried { // it gives back the try of its claim
			why = why.NotAsked()
		}
		said = func() error { return r.Data.RunFailed(run.ID, why, out.Said, now, time.Time{}) }
	case LeftOut:
		said = func() error { return r.Data.RunLeftOut(run.ID, out.Why, out.Said, now) }
	case NotYet:
		at := out.NotBefore
		if at.After(now.Add(store.FarAhead)) {
			at = now.Add(store.FarAhead)
		}
		said = func() error { return r.Data.RunPutBack(run.ID, at) }
		if out.PutOff {
			said = func() error { return r.Data.RunFailed(run.ID, store.WhyPutOff, "", now, cmp.Or(at, now)) }
		}
		later = cmp.Or(at, now)
	default:
		var again time.Time
		if run.Tries < store.RunTries {
			again = now.Add(after[max(run.Tries, 1)-1])
			if out.NotBefore.After(again) && !out.NotBefore.After(now.Add(store.FarAhead)) {
				again = out.NotBefore
			}
		} else {
			gaveUp = true
		}
		said = func() error { return r.Data.RunFailed(run.ID, "", out.Said, now, again) }
		later = again
	}
	r.keep(run, out.Is == Done, said)
	if gaveUp && r.Failed != nil {
		refused := ""
		if out.Said == SaidMailRefused {
			refused = cmp.Or(out.To, run.Target)
		}
		r.Failed(refused)
	}
	if (out.Is == Failed || out.Is == Refused || out.Unsure) && out.Err != nil && !r.Quiet {
		of := "steps"
		switch by {
		case fromSubmit:
			of = "submit: form " + form
		case fromRestore:
			of = "quarantine: restore"
		case fromTag:
			of = "tag"
		case fromLook:
		}
		log.Printf("%s: %s failed for submission %s: %s", of, kindOf(run.Kind), run.SubmissionID, r.Work.Cleaned(out.Err))
	}
	if out.After != nil {
		out.After()
	}
	// Last, as it can wait for another's write.
	if !later.IsZero() {
		r.later(later)
	}
	if noted != nil {
		noted(out, gaveUp)
	}
}

// keep writes down what came of a claimed run (Keep). It gives up at the end of a stop,
// which leaves the claim, and where no more is to be done of the data.
func (r *Runner) keep(run store.Run, done bool, write func() error) {
	c := Claim{Until: run.ClaimedUntil, Now: r.now, Halted: r.Halted, End: r.until().Done(),
		Failed: func(err error) { r.note(run, err) }}
	_ = c.Keep(done, write) // the first failure is noted, and the claim sees to the rest
}

func (r *Runner) later(at time.Time) {
	if r.Later != nil {
		r.Later(at)
	}
}

// note says that what was told could not be written down. With no error it says nothing.
func (r *Runner) note(run store.Run, err error) {
	if err == nil {
		return
	}
	r.trouble(fmt.Errorf("note what was told: the %s of submission %s: %w", kindOf(run.Kind), run.SubmissionID, err))
}

func (r *Runner) trouble(err error) {
	if r.Trouble != nil {
		r.Trouble(err)
		return
	}
	log.Print(err)
}

// hasAddressAsked says which steps go by the address of whoever wrote: an email names it
// after the sender, and a waitlist takes it. Twenty goes by the fields that its step names,
// and a freebie by what was written down when the message was let in.
func hasAddressAsked(kind store.StepKind) bool {
	return kind == store.StepEmail || kind == store.StepWaitlist
}
