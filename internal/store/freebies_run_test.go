package store

import (
	"testing"
)

// TestTheEmailOfAFreebieIsARunOfNoStep: it is taken up like any other, is not "removed from the
// form", and what becomes of it is not taken for what a chat was told.
func TestTheEmailOfAFreebieIsARunOfNoStep(t *testing.T) { // ACT-R16, design §2
	t.Parallel()
	b := inMemoryBox(t)
	b.gives("f1", "list.pdf", []byte("a list"))
	b.comes("m1", 9)
	of, err := b.RunsOf("m1")
	b.must(err)
	if len(of) != 1 || of[0].Kind != StepFreebie || of[0].Step != StepIsOn {
		t.Fatalf("ACT-R16 the runs of the message are %+v, want one of the freebie, whose step is nothing to speak of", of)
	}
	run, _, mine, err := b.ClaimRun(of[0].ID, b.now)
	b.must(err)
	if !mine || run.Kind != StepFreebie || run.Tries != 1 {
		t.Fatalf("ACT-R16 the email of a freebie can't be taken up: %v, %+v; it is %+v", mine, run, b.runOf("m1", StepFreebie))
	}
	b.must(b.RunLeftOut(run.ID, WhyNobodyDoes, "", b.now))
	if n := b.oneNumber("SELECT chat_notice FROM submissions WHERE id = 'm1'"); n != 0 {
		t.Errorf("ACT-R16 the email of a freebie is over, and a chat is said to have been told: %d", n)
	}
}
