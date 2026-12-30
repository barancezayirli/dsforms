package store

import (
	"testing"
	"time"
)

// Where a tag that is gone meets what else has a run go on, and a freebie whose link only waits.

func TestAFailedStepIsNotTriedAgainWithoutItsTag(t *testing.T) { // TAG-AC5, E3
	t.Parallel()
	b := inMemoryBox(t)
	b.hasFor(forLead, "f1", mailTo)
	b.comes("m1", 9)
	b.tags("m1", forLead)
	run := b.claims("m1", StepEmail)
	b.must(b.RunFailed(run.ID, WhyRefused, "It is gone", b.now, time.Time{}))
	b.untags("m1", forLead)
	b.want("tried again without the tag", must2(b.AgainRun(run.ID, b.now)), false)
	b.tags("m1", forLead)
	b.want("tried again with it", must2(b.AgainRun(run.ID, b.now)), true)
}

func TestNotSpamDoesNotTakeUpWhatLostItsTag(t *testing.T) { // TAG-AC5, E3, E5
	t.Parallel()
	b := inMemoryBox(t)
	b.hasFor(forLead, "f1", mailTo)
	b.comes("m1", 9)
	b.tags("m1", forLead)
	b.claims("m1", StepEmail)
	b.untags("m1", forLead)
	b.now = b.now.Add(ClaimedFor + time.Minute) // whoever had it did not live
	b.marked("m1")
	b.want("marked", b.ran("m1"), "email left_out untagged 1")
	b.release(99, "m1")
	b.want("given back", b.due(), "")
}

func TestALinkThatOnlyWaitsGivesNothing(t *testing.T) { // TAG-R6, E12
	t.Parallel()
	b := inMemoryBox(t)
	b.must(b.SaveFreebie(Freebie{FormID: "f1", Link: "https://boxworks.example/guide", Name: "The guide", Since: b.now}, nil))
	b.must(second(b.DB().Exec("UPDATE freebies SET link = '', link_waits = 'https://boxworks.example/new'")))
	b.comes("m1", 9)
	b.want("its runs", b.ran("m1"), "")
	b.want("who got one", value(t, b.Store, "SELECT COUNT(*) FROM gifts"), 0)
}

// One that was too old to be sent at an update is taken up by "Not spam" too.
func TestNotSpamDoesNotSendWhatWasTooOldToAnotherTag(t *testing.T) { // TAG-R3, E9
	t.Parallel()
	b := inMemoryBox(t)
	id := b.hasFor("big order", "f1", mailTo)[0]
	b.comes("m1", 9)
	b.tags("m1", "big order")
	b.must(second(b.DB().Exec("UPDATE runs SET state = 'failed', why = ?", WhyOld)))
	b.must(b.SaveStep(Step{ID: id, Kind: StepEmail, On: true, Target: "new@example.com", OnlyTag: forLead}))
	b.tags("m1", forLead)
	b.marked("m1")
	b.release(99, "m1")
	b.want("given back", b.due(), "")
	b.want("its run", b.ran("m1"), "email failed other_tag 0")
}
