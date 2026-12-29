package steps_test

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// TestAnAddressWithoutEmailsLeftTodayIsSaidSo. Some addresses share one count, so it says what
// holds for each of them: that no more go there.
func TestAnAddressWithoutEmailsLeftTodayIsSaidSo(t *testing.T) { // ACT-R17, ACT-AC38
	t.Parallel()
	for _, hosted := range []bool{false, true} {
		run := store.Run{State: store.RunIsOut, Why: store.WhyDay}
		if got, want := steps.Reason(run, hosted), "No more emails to this address today"; got != want {
			t.Errorf("ACT-R17 hosted %v: it says %q, want %q", hosted, got, want)
		}
	}
}

// TestWhoCanBeSentItAgainIsNotSaidToHaveIt: the second email was left out since the first was to go, and the
// first message was deleted before that. The line has its button, and says that it was not sent and no more.
func TestWhoCanBeSentItAgainIsNotSaidToHaveIt(t *testing.T) { // ACT-AC36, ACT-AC38
	t.Parallel()
	atTheBench(t, func(t *testing.T, b *bench) {
		b.has("f1")
		b.must(b.SaveFreebie(store.Freebie{FormID: "f1", Name: "list.pdf", Subject: "Yours", Text: "Hello", Since: b.now()}, strings.NewReader("a list")))
		for _, id := range []string{"first", "second"} {
			_, err := b.TakeSubmission(store.Submission{ID: id, FormID: "f1", RawData: `{"email":"elif@example.com"}`, CreatedAt: b.now()}, store.NoLimit())
			b.must(err)
		}
		var run string
		b.must(b.DB().QueryRow("SELECT id FROM runs WHERE submission_id = 'second'").Scan(&run))
		if _, _, mine, err := b.Store.ClaimRun(run, b.now()); err != nil || mine {
			t.Fatalf("the second is claimed: %v, %v", mine, err)
		}
		if _, err := b.DB().Exec("DELETE FROM submissions WHERE id = 'first'"); err != nil {
			t.Fatal(err)
		}
		lines, _, err := b.GiftLines("f1", 0, 9, b.now().Add(time.Second))
		b.must(err)
		if len(lines) != 1 || lines[0].Again == "" {
			t.Fatalf("ACT-AC38 the lines are %+v, want one with its button", lines)
		}
		title := steps.Title(store.StepFreebie, steps.StandsOf(lines[0].Run, false))
		if why := steps.Reason(lines[0].Run, false); title != "Freebie not sent" || why != "" {
			t.Errorf("ACT-AC38 the line reads %q and %q, want \"Freebie not sent\" and no reason", title, why)
		}
	})
}
