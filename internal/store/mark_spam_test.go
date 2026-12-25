package store

import (
	"errors"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// acceptedFixture is a submission that passed screening: notified, with a real
// sub-threshold score. That combination is what the HoldByHand tests below are
// about, so it is spelled out rather than defaulted.
func acceptedFixture(id, formID string, score, threshold int) Submission {
	return Submission{
		ID:            id,
		FormID:        formID,
		Data:          map[string]string{"name": "Real Person", "message": "hello"},
		RawData:       `{"name":"Real Person","message":"hello"}`,
		IP:            "198.51.100.4",
		CreatedAt:     time.Now().UTC().Truncate(time.Second),
		SpamScore:     score,
		HeldThreshold: threshold,
	}
}

// TestMarkSpamMovesAnAcceptedSubmissionIntoQuarantine is the basic shape: the
// row leaves the inbox and joins the review queue, rather than being destroyed.
func TestMarkSpamMovesAnAcceptedSubmissionIntoQuarantine(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	if _, err := s.TakeSubmission(acceptedFixture("s1", "f1", 3, 6), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}

	got, err := s.HoldByHand("s1", "admin", NoLimit())
	if err != nil {
		t.Fatalf("HoldByHand: %v", err)
	}
	if !got.IsHeld {
		t.Error("returned submission IsHeld = false, want true")
	}

	// Assert the behaviour, not its absence: gone from the inbox could equally
	// mean deleted, which is the opposite of what this is for.
	inbox, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(inbox) != 0 {
		t.Errorf("inbox still holds %d submissions, want 0", len(inbox))
	}
	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 || held[0].ID != "s1" {
		t.Fatalf("quarantine holds %+v, want exactly s1 — it was destroyed, not quarantined", held)
	}
}

// TestMarkSpamPreservesNotified is the one that matters most, and the one an
// "is it held?" assertion would sail straight past.
//
// An accepted submission has already had its email and webhook sent. The restore
// path re-sends whatever the hold withheld, gated on notified — so resetting
// that column here would make every restore deliver a second copy of a
// notification the recipient already has. Asserted on the column, because the
// only other way to see it is to drive the whole handler.
func TestMarkSpamPreservesNotified(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	if _, err := s.TakeSubmission(acceptedFixture("s1", "f1", 3, 6), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}

	got, err := s.HoldByHand("s1", "admin", NoLimit())
	if err != nil {
		t.Fatalf("HoldByHand: %v", err)
	}
	if !got.Notified {
		t.Error("returned Notified = false; restoring this would re-send a notification already delivered")
	}

	held, err := s.GetHeldSubmission("s1")
	if err != nil {
		t.Fatalf("GetHeldSubmission: %v", err)
	}
	if !held.Notified {
		t.Error("stored notified = 0; restoring this would re-send a notification already delivered")
	}
}

// TestMarkSpamPreservesTheOriginalScore. The score is the record of what the
// filter actually thought. Overwriting it with the threshold — or with zero —
// would make the quarantine meter state a number this submission never had, which
// is the same defect as the partial reads that shipped once already.
func TestMarkSpamPreservesTheOriginalScore(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	if _, err := s.TakeSubmission(acceptedFixture("s1", "f1", 3, 6), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}

	got, err := s.HoldByHand("s1", "admin", NoLimit())
	if err != nil {
		t.Fatalf("HoldByHand: %v", err)
	}
	if got.SpamScore != 3 {
		t.Errorf("SpamScore = %d, want 3 — the score the filter actually gave it", got.SpamScore)
	}
	if got.HeldThreshold != 6 {
		t.Errorf("HeldThreshold = %d, want 6 — the bar it was actually judged against", got.HeldThreshold)
	}
}

// TestMarkSpamRecordsWhoDidIt. A held submission with no signal rows reads as
// "held for no recorded reason" in the quarantine breakdown, and — worse — the
// reader uses the presence of signals to tell a held-then-restored submission
// from one that simply passed.
func TestMarkSpamRecordsWhoDidIt(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	if _, err := s.TakeSubmission(acceptedFixture("s1", "f1", 3, 6), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if _, err := s.HoldByHand("s1", "baran", NoLimit()); err != nil {
		t.Fatalf("HoldByHand: %v", err)
	}

	signals, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(signals) != 1 {
		t.Fatalf("got %d signals, want exactly 1", len(signals))
	}
	if signals[0].Check != "manual" {
		t.Errorf("Check = %q, want %q", signals[0].Check, "manual")
	}
	if signals[0].Match != "baran" {
		t.Errorf("Match = %q, want the actor %q", signals[0].Match, "baran")
	}
	// Weight zero, because no rule fired and the score is unchanged. A non-zero
	// weight here would make the breakdown sum to more than the stored score.
	if signals[0].Weight != 0 {
		t.Errorf("Weight = %d, want 0 — the score is unchanged, so the breakdown must still sum to it", signals[0].Weight)
	}
}

// TestMarkSpamIsIdempotent. A double-submitted POST or a retried tool call must
// not write a second signal row, and must be distinguishable from a submission
// that no longer exists at all.
func TestMarkSpamIsIdempotent(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	if _, err := s.TakeSubmission(acceptedFixture("s1", "f1", 3, 6), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if _, err := s.HoldByHand("s1", "admin", NoLimit()); err != nil {
		t.Fatalf("first HoldByHand: %v", err)
	}

	_, err := s.HoldByHand("s1", "admin", NoLimit())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("second HoldByHand error = %v, want ErrNotFound (already held)", err)
	}
	if errors.Is(err, ErrSubmissionGone) {
		t.Error("second HoldByHand reported the submission as gone; it is held, and the two need different messages")
	}

	signals, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(signals) != 1 {
		t.Errorf("got %d signals after two HoldByHand calls, want 1", len(signals))
	}
}

// TestMarkSpamOnAMissingSubmissionSaysGone — the other side of the same
// classification. Reporting "already held" for a row that was deleted sends an
// operator to search a queue it is not in.
func TestMarkSpamOnAMissingSubmissionSaysGone(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	_, err := s.HoldByHand("nope", "admin", NoLimit())
	if !errors.Is(err, ErrSubmissionGone) {
		t.Fatalf("HoldByHand on a missing submission error = %v, want ErrSubmissionGone", err)
	}
}

// TestMarkSpamIsRestorable closes the loop the MCP surface depends on: marking
// as spam is reversible, so a mistaken call is recoverable from the admin.
func TestMarkSpamIsRestorable(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	if _, err := s.TakeSubmission(acceptedFixture("s1", "f1", 3, 6), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if _, err := s.HoldByHand("s1", "admin", NoLimit()); err != nil {
		t.Fatalf("HoldByHand: %v", err)
	}

	back, err := s.ReleaseHeld([]string{"s1"}, NoLimit())
	if err != nil || len(back.In) != 1 {
		t.Fatalf("ReleaseHeld: %+v, %v", back, err)
	}
	restored := back.In[0]
	if restored.IsHeld {
		t.Error("IsHeld = true after restore")
	}
	if !restored.Notified {
		t.Error("Notified = false after restore; the handler would now send a duplicate notification")
	}
	inbox, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(inbox) != 1 {
		t.Errorf("inbox holds %d submissions after restore, want 1", len(inbox))
	}
}

// TestMarkSpamMarksUnread. A submission pulled out of the inbox for review
// should not come back silently read if it is restored.
func TestMarkSpamMarksUnread(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	if _, err := s.TakeSubmission(acceptedFixture("s1", "f1", 3, 6), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if err := s.MarkRead("s1"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	got, err := s.HoldByHand("s1", "admin", NoLimit())
	if err != nil {
		t.Fatalf("HoldByHand: %v", err)
	}
	if got.Read {
		t.Error("Read = true; a quarantined submission has not been read by anyone")
	}
}

// Restoring a message and marking it as spam again starts its time in
// quarantine over: HoldByHand overwrites held_at.
func TestReMarkingAsSpamRestartsTheClock(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	now := time.Now().UTC()
	if _, err := s.TakeHeldSubmission(heldFixture("m", "f1", 8, now.Add(-40*24*time.Hour)), 8, 6, nil, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReleaseHeld([]string{"m"}, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HoldByHand("m", "admin", NoLimit()); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PurgeHeldOlderThan(now.Add(-30 * 24 * time.Hour)); err != nil || n != 0 {
		t.Errorf("the sweep deleted %d (%v); a message held again today is not 30 days in quarantine", n, err)
	}
}
