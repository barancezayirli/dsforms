package store

import (
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// Time is injected rather than slept on (TDD rule 9).
func TestPurgeHeldOlderThan(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	old := now.Add(-31 * 24 * time.Hour)
	recent := now.Add(-29 * 24 * time.Hour)

	if _, err := s.TakeHeldSubmission(heldFixture("old", "f1", 8, old), 8, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission(old): %v", err)
	}
	if _, err := s.TakeHeldSubmission(heldFixture("recent", "f1", 8, recent), 8, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission(recent): %v", err)
	}

	n, err := s.PurgeHeldOlderThan(now.Add(-30 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("PurgeHeldOlderThan: %v", err)
	}
	if n != 1 {
		t.Errorf("purged %d, want 1", n)
	}

	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 || held[0].ID != "recent" {
		t.Errorf("got %v, want only the recent one to survive", held)
	}
}

// TestPurgeHeldOlderThanIgnoresAcceptedSubmissions is the guard test the
// equivalent DeleteHeld case already had and Purge did not.
//
// This sweep runs unattended at every startup and every 24 hours. Without the
// is_held = 1 guard it would delete every *accepted* submission older than the
// retention window — permanent data loss whose only trace is a log line reading
// "purged N submission(s)".
func TestPurgeHeldOlderThanIgnoresAcceptedSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -40)

	if _, err := s.TakeSubmission(Submission{
		ID: "old-accepted", FormID: "f1", Data: map[string]string{"n": "x"},
		RawData: `{"n":"x"}`, CreatedAt: old,
	}, NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if _, err := s.TakeHeldSubmission(heldFixture("old-held", "f1", 6, old), 6, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	n, err := s.PurgeHeldOlderThan(now.AddDate(0, 0, -30))
	if err != nil {
		t.Fatalf("PurgeHeldOlderThan: %v", err)
	}
	if n != 1 {
		t.Errorf("purged %d, want exactly the held one", n)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 1 || subs[0].ID != "old-accepted" {
		t.Fatalf("the sweep deleted an accepted submission: %v", subs)
	}
}

// A held message's age is counted from when it entered quarantine, not from
// when it was submitted — one definition, read by the retention sweep and by
// ClearHeld alike through HeldFilter.HeldBefore.
//
// If it were the submission date, the 30-day review promise would be false for
// exactly the messages a person had just looked at: an inbox message older than
// 30 days, marked as spam, would be deleted at the next sweep.
func TestHeldAgeIsCountedFromEnteringQuarantine(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	cutoff := now.Add(-30 * 24 * time.Hour)

	// seed builds one held message: submitted at `submitted`, and in
	// quarantine since `held` (zero means marked as spam just now).
	seed := func(t *testing.T, submitted, held time.Time) *Store {
		t.Helper()
		s := mustNew(t)
		seedForm(t, s, "f1")
		if _, err := s.TakeSubmission(Submission{ID: "m", FormID: "f1", RawData: `{"m":"hi"}`, CreatedAt: submitted}, NoLimit()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.HoldByHand("m", "admin", NoLimit()); err != nil {
			t.Fatal(err)
		}
		if !held.IsZero() {
			if _, err := s.conn().Exec("UPDATE submissions SET held_at = ? WHERE id = 'm'", dbconn.Timestamp(held)); err != nil {
				t.Fatal(err)
			}
		}
		return s
	}

	cases := []struct {
		name            string
		submitted, held time.Time
		swept           bool
	}{
		// The bug: 40 days old, but in quarantine for seconds.
		{"old message marked as spam today", now.Add(-40 * 24 * time.Hour), time.Time{}, false},
		{"marked as spam 29 days ago", now.Add(-50 * 24 * time.Hour), now.Add(-29 * 24 * time.Hour), false},
		{"marked as spam 31 days ago", now.Add(-50 * 24 * time.Hour), now.Add(-31 * 24 * time.Hour), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			want := 0
			if tc.swept {
				want = 1
			}

			sweep := seed(t, tc.submitted, tc.held)
			if n, err := sweep.PurgeHeldOlderThan(cutoff); err != nil || n != want {
				t.Errorf("the sweep deleted %d (%v), want %d", n, err, want)
			}
			clear := seed(t, tc.submitted, tc.held)
			if n, err := clear.ClearHeld(HeldFilter{Forms: access.AllForms(), HeldBefore: cutoff}, want); err != nil || n != want {
				t.Errorf("ClearHeld deleted %d (%v), want %d", n, err, want)
			}
		})
	}
}

// A held row with no held_at recorded falls back to its submission date. An
// empty held_at compares as earlier than every cutoff, so without the fallback
// such a row would be swept the moment the sweep ran, however new it was.
func TestHeldAgeFallsBackToSubmissionWhenHeldAtIsMissing(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	cutoff := now.Add(-30 * 24 * time.Hour)

	for _, tc := range []struct {
		name      string
		submitted time.Time
		swept     int
	}{
		{"recent", now.Add(-time.Hour), 0},
		{"old", now.Add(-40 * 24 * time.Hour), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := mustNew(t)
			seedForm(t, s, "f1")
			if _, err := s.TakeHeldSubmission(heldFixture("h", "f1", 8, tc.submitted), 8, 6, nil, NoLimit()); err != nil {
				t.Fatal(err)
			}
			if _, err := s.conn().Exec("UPDATE submissions SET held_at = '' WHERE id = 'h'"); err != nil {
				t.Fatal(err)
			}
			if n, err := s.CountHeld(HeldFilter{Forms: access.AllForms(), HeldBefore: cutoff}); err != nil || n != tc.swept {
				t.Errorf("the filter counts %d (%v), want %d", n, err, tc.swept)
			}
			if n, err := s.PurgeHeldOlderThan(cutoff); err != nil || n != tc.swept {
				t.Errorf("the sweep deleted %d (%v), want %d", n, err, tc.swept)
			}
		})
	}
}

// "Strictly before": a message held at exactly the cutoff is not yet past it.
func TestHeldBeforeIsStrict(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	cutoff := time.Now().UTC().Truncate(time.Second).Add(-30 * 24 * time.Hour)
	if _, err := s.TakeHeldSubmission(heldFixture("edge", "f1", 8, cutoff), 8, 6, nil, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeHeldSubmission(heldFixture("past", "f1", 8, cutoff.Add(-time.Second)), 8, 6, nil, NoLimit()); err != nil {
		t.Fatal(err)
	}
	n, err := s.PurgeHeldOlderThan(cutoff)
	if err != nil || n != 1 {
		t.Fatalf("swept %d (%v), want only the one past the cutoff", n, err)
	}
	if _, err := s.GetHeldSubmission("edge"); err != nil {
		t.Errorf("the message held exactly at the cutoff was swept: %v", err)
	}
}

// Every way the store puts a submission in quarantine records when. The
// created_at fallback in HeldFilter is for rows that predate held_at; a writer
// that forgot to set it would silently age its rows by their submission date.
func TestEveryHoldRecordsWhen(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	now := time.Now().UTC().Truncate(time.Second)

	if _, err := s.TakeHeldSubmission(heldFixture("arrived", "f1", 8, now.Add(-2*time.Hour)), 8, 6, nil, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeSubmission(Submission{ID: "marked", FormID: "f1", RawData: `{"m":"hi"}`, CreatedAt: now.Add(-48 * time.Hour)}, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HoldByHand("marked", "admin", NoLimit()); err != nil {
		t.Fatal(err)
	}

	arrived, err := s.GetHeldSubmission("arrived")
	if err != nil {
		t.Fatal(err)
	}
	// Held on arrival: in quarantine since it was submitted.
	if !arrived.HeldAt.Equal(now.Add(-2 * time.Hour)) {
		t.Errorf("arrived.HeldAt = %v, want its submission time", arrived.HeldAt)
	}
	marked, err := s.GetHeldSubmission("marked")
	if err != nil {
		t.Fatal(err)
	}
	if marked.HeldAt.IsZero() || marked.HeldAt.Before(now.Add(-time.Minute)) {
		t.Errorf("marked.HeldAt = %v, want about now", marked.HeldAt)
	}
	if !marked.QuarantinedSince().Equal(marked.HeldAt) {
		t.Errorf("QuarantinedSince = %v, want HeldAt", marked.QuarantinedSince())
	}

	// Restored: no longer held, and the time is cleared with it.
	back, err := s.ReleaseHeld([]string{"marked"}, NoLimit())
	if err != nil {
		t.Fatal(err)
	}
	if len(back.In) != 1 || !back.In[0].HeldAt.IsZero() {
		t.Errorf("given back is %+v, want one that is held since never", back)
	}
}

// QuarantinedSince is the Go side of the one definition: held_at, or the submission
// time when none was recorded. It must agree with the SQL in HeldFilter.
func TestQuarantinedSinceFallsBackToCreatedAt(t *testing.T) {
	t.Parallel()
	created := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	held := created.Add(72 * time.Hour)
	if got := (Submission{CreatedAt: created, HeldAt: held}).QuarantinedSince(); !got.Equal(held) {
		t.Errorf("QuarantinedSince = %v, want HeldAt", got)
	}
	if got := (Submission{CreatedAt: created}).QuarantinedSince(); !got.Equal(created) {
		t.Errorf("QuarantinedSince with no HeldAt = %v, want CreatedAt", got)
	}
}

// The list is ordered by time in quarantine, most recently held first, so the
// last row is the one closest to being swept.
func TestHeldSubmissionsAreOrderedByTimeInQuarantine(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")
	now := time.Now().UTC()
	// Submitted long ago, but marked as spam just now: newest in quarantine.
	if _, err := s.TakeSubmission(Submission{ID: "marked-now", FormID: "f1", RawData: `{"m":"hi"}`, CreatedAt: now.Add(-40 * 24 * time.Hour)}, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HoldByHand("marked-now", "admin", NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeHeldSubmission(heldFixture("held-10d", "f1", 8, now.Add(-10*24*time.Hour)), 8, 6, nil, NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeHeldSubmission(heldFixture("held-20d", "f1", 8, now.Add(-20*24*time.Hour)), 8, 6, nil, NoLimit()); err != nil {
		t.Fatal(err)
	}

	held, err := s.HeldSubmissions(access.AllForms(), 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, h := range held {
		ids = append(ids, h.ID)
	}
	want := []string{"marked-now", "held-10d", "held-20d"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("order = %v, want %v", ids, want)
	}
}
