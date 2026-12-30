package hosted_test

import (
	"context"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
)

// TestATagIsNotedWheneverTheProgramIsKilled, at each step of putting it there and of its step. The
// tag and what waits for it are both kept or neither, and after the start the organization is opened
// by the note alone, as in TestWhatWaitsIsNotedWheneverTheProgramIsKilled. Whoever puts a tag there
// does it as here: the note, the tag, and then the runner is told (T47). The pages and the tools
// that do so each have a row in waysIn.
func TestATagIsNotedWheneverTheProgramIsKilled(t *testing.T) { // TAG-R3, TAG-AC5, E1
	t.Parallel()
	tagsAndIsKilled(t, func(r *running) {
		err := r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error {
			limits := r.Limits(o)
			runner := handler.NewRunner(r.Mail(o.ID, emails{r.outside}), chats{r.outside}, o.Store, limits, o.Work, true)
			defer limits.Coming(limits.Now().Add(time.Minute))()
			if _, err := o.Store.Tag("m1", "Sales lead", false, limits.Now()); err != nil {
				return err
			}
			runner.Message("m1")
			return nil
		})
		if err != nil {
			r.t.Errorf("TAG-R3 the tag is not kept: %v", err)
		}
	})
}

// TestATagFromThePageIsNotedWheneverTheProgramIsKilled is the same for "Add" on an open message.
func TestATagFromThePageIsNotedWheneverTheProgramIsKilled(t *testing.T) { // TAG-R1, TAG-R3, TAG-AC5, E1
	t.Parallel()
	tagsAndIsKilled(t, func(r *running) {
		r.meetsWith(0, "/admin/submissions/m1/tag", url.Values{"add": {"Sales lead"}}, r.asServed)
	})
}

// tagsAndIsKilled has tag put "Sales lead" on m1 of organization 0, whose one step is for it, by a
// program that is killed at each of its steps.
func tagsAndIsKilled(t *testing.T, tag func(r *running)) {
	t.Helper()
	f := newFolder(t, 1)
	f.allows(0, 9)
	f.sql(0, "DELETE FROM steps")
	f.fills(0, func(s *store.Store) error {
		_, err := s.AddStep(store.Step{FormID: "f0", Kind: store.StepEmail, On: true, Target: "0@people.example", OnlyTag: "sales lead", AddedAt: night.Add(-2 * day)})
		return err
	})
	f.comes(0, 9, night.Add(-day), "m1")
	var neither, notBegun atomic.Int64
	t.Cleanup(func() {
		if !t.Failed() && (neither.Load() == 0 || notBegun.Load() == 0) {
			t.Errorf("it was killed %d times before the tag was kept, and %d times before its step was begun, so this tests little", neither.Load(), notBegun.Load())
		}
	})
	killedAtEach(t, f, func(r *running) {
		tag(r)
		r.settled()
	}, func(t *testing.T, f *left) {
		tags, runs := f.list(0, "SELECT count(*) FROM tags"), f.list(0, "SELECT count(*) FROM runs")
		if tags != runs {
			t.Errorf("TAG-R3 there are %s tags and %s runs, want both or neither", tags, runs)
		}
		if f.list(0, "SELECT count(*) FROM runs WHERE state = 'waits'") == "1" {
			if f.notes() != "1" {
				t.Error("TAG-R3 its step waits, and nobody is noted to have one")
			}
			if f.list(0, "SELECT count(*) FROM runs WHERE tries = 0") == "1" {
				notBegun.Add(1)
			}
		}
		f.later(night.Add(store.ClaimedFor + time.Minute))
		r := f.starts(setup{})
		r.SendMail(context.Background())
		r.settled()
		if tags == "0" {
			neither.Add(1)
			f.onceEach()
		} else {
			f.onceEach(byEmail(0, "m1")...)
			f.is("TAG-R3 its step 11 minutes later", f.list(0, "SELECT state FROM runs"), "done")
		}
		f.is("ORG-AC30 notes once all is done", f.notes(), "0")
	})
}
