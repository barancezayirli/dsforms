package store

import "testing"

// TestARunThatWaitedGoesOutAfterNotSpam, also where its step got a tag meanwhile: the run was
// owed before the change.
func TestARunThatWaitedGoesOutAfterNotSpam(t *testing.T) { // TAG-R3, E4
	t.Parallel()
	b := inMemoryBox(t)
	b.aWhileAgo()
	id := b.hasFor("", "f1", mailTo)[0]
	b.comes("old", 9)
	b.must(second(b.HoldByHand("old", "ada", b.limits(9, 9))))
	one := b.changeOf(id)
	one.OnlyTag = forLead
	b.must(b.ChangeStep(one))
	b.release(9, "old")
	b.want("TAG-R3 what waited", b.due(), "old email")
}
