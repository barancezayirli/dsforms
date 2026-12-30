package store

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

func TestNavCounts(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	now := time.Now().UTC()
	if _, err := s.TakeSubmission(Submission{
		ID: "unread", FormID: "f1", Data: map[string]string{"a": "b"},
		RawData: `{"a":"b"}`, CreatedAt: now,
	}, NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if _, err := s.TakeHeldSubmission(heldFixture("held", "f1", 8, now), 8, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}
	if err := s.CreateWaitlist(Waitlist{ID: "w1", Name: "Launch"}); err != nil {
		t.Fatalf("CreateWaitlist: %v", err)
	}
	if _, err := s.TakeEntry(WaitlistEntry{ID: "e1", WaitlistID: "w1", Email: "a@example.com", CreatedAt: now}, NoLimit()); err != nil {
		t.Fatalf("TakeEntry: %v", err)
	}

	nav, err := s.NavCounts(access.AllForms())
	if err != nil {
		t.Fatalf("NavCounts: %v", err)
	}
	if nav.Unread != 1 {
		t.Errorf("Unread = %d, want 1 (held rows must not count as unread)", nav.Unread)
	}
	if nav.Held != 1 {
		t.Errorf("Held = %d, want 1", nav.Held)
	}
	if nav.Waitlist != 1 {
		t.Errorf("Waitlist = %d, want 1", nav.Waitlist)
	}
}

func TestNeighbours(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	base := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	// Newest first once ordered, so c, b, a.
	for i, id := range []string{"a", "b", "c"} {
		if _, err := s.TakeSubmission(Submission{
			ID: id, FormID: "f1", Data: map[string]string{"n": id},
			RawData: `{"n":"` + id + `"}`, CreatedAt: base.Add(time.Duration(i) * time.Hour),
		}, NoLimit()); err != nil {
			t.Fatalf("TakeSubmission(%s): %v", id, err)
		}
	}
	// A held submission must not appear in the sequence the drawer walks.
	if _, err := s.TakeHeldSubmission(heldFixture("held", "f1", 8, base.Add(90*time.Minute)), 8, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	tests := []struct {
		id                   string
		wantNewer, wantOlder string
		wantPos              int
	}{
		{id: "c", wantNewer: "", wantOlder: "b", wantPos: 1},
		{id: "b", wantNewer: "c", wantOlder: "a", wantPos: 2},
		{id: "a", wantNewer: "b", wantOlder: "", wantPos: 3},
	}
	for _, tt := range tests {
		newer, older, pos, total, err := s.Neighbours("f1", tt.id, TagFilter{})
		if err != nil {
			t.Fatalf("Neighbours(%s): %v", tt.id, err)
		}
		if newer != tt.wantNewer || older != tt.wantOlder {
			t.Errorf("Neighbours(%s) = newer %q older %q, want %q / %q", tt.id, newer, older, tt.wantNewer, tt.wantOlder)
		}
		if pos != tt.wantPos {
			t.Errorf("Neighbours(%s) position = %d, want %d", tt.id, pos, tt.wantPos)
		}
		if total != 3 {
			t.Errorf("Neighbours(%s) total = %d, want 3 (held rows excluded)", tt.id, total)
		}
	}
}

// TestPaginationIsStableWithTiedTimestamps guards against a subtle data-loss
// bug rather than a crash. Submissions arriving in the same second have equal
// created_at values, and SQLite may order tied rows differently between
// queries — so with LIMIT/OFFSET and no tiebreaker, a row can appear on two
// pages or on none. The drawer's Neighbours query already tie-breaks by id, so
// an untied list query would also make the up/down arrows walk a different
// sequence from the table behind them.
func TestPaginationIsStableWithTiedTimestamps(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	// Every row at the identical instant — the worst case, and a realistic one
	// for an import or a burst.
	same := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("s%02d", i)
		if _, err := s.TakeSubmission(Submission{
			ID: id, FormID: "f1", Data: map[string]string{"n": id},
			RawData: `{"n":"` + id + `"}`, CreatedAt: same,
		}, NoLimit()); err != nil {
			t.Fatalf("TakeSubmission: %v", err)
		}
	}

	collect := func() []string {
		var ids []string
		for offset := 0; offset < 30; offset += 10 {
			page, err := s.ListSubmissionsPaged("f1", 10, offset)
			if err != nil {
				t.Fatalf("ListSubmissionsPaged(offset %d): %v", offset, err)
			}
			for _, sub := range page {
				ids = append(ids, sub.ID)
			}
		}
		return ids
	}

	first := collect()
	if len(first) != 30 {
		t.Fatalf("paging returned %d rows, want 30", len(first))
	}
	seen := map[string]bool{}
	for _, id := range first {
		if seen[id] {
			t.Fatalf("submission %s appeared on more than one page: %v", id, first)
		}
		seen[id] = true
	}

	// And the order must be repeatable, or a reload reshuffles the list under
	// whoever is reading it.
	for i := 0; i < 5; i++ {
		if again := collect(); !reflect.DeepEqual(first, again) {
			t.Fatalf("page order is not stable across queries:\n  %v\n  %v", first, again)
		}
	}

	// The drawer must walk the same sequence the table shows.
	for i, id := range first {
		newer, older, pos, _, err := s.Neighbours("f1", id, TagFilter{})
		if err != nil {
			t.Fatalf("Neighbours(%s): %v", id, err)
		}
		if pos != i+1 {
			t.Errorf("%s is row %d in the list but Neighbours reports position %d", id, i+1, pos)
		}
		if i > 0 && newer != first[i-1] {
			t.Errorf("%s: newer = %q, want %q (the row above it in the list)", id, newer, first[i-1])
		}
		if i < len(first)-1 && older != first[i+1] {
			t.Errorf("%s: older = %q, want %q (the row below it in the list)", id, older, first[i+1])
		}
	}
}

// TestGetSubmissionPopulatesQuarantineFields is a regression test for a bug the
// type design invited: GetSubmission selected only the pre-quarantine columns,
// so SpamScore came back 0 on every read. The submission reader renders that
// number beside the stored signal breakdown, so a restored submission displayed
// "score 0" above weights summing to 11 — the one place spam.Detail's
// weights-sum-to-score invariant is shown to a human was the place it broke.
func TestGetSubmissionPopulatesQuarantineFields(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedForm(t, s, "f1")

	signals := []SpamSignal{
		{Check: "markup", Field: "message", Match: "[url=", Weight: 6},
		{Check: "keyword", Field: "message", Match: "backlinks", Weight: 5},
	}
	if _, err := s.TakeHeldSubmission(heldFixture("s1", "f1", 11, time.Now().UTC()), 11, 6, signals, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	// While held.
	sub, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	if sub.SpamScore != 11 {
		t.Errorf("SpamScore = %d, want 11 — the reader renders this beside the breakdown", sub.SpamScore)
	}
	if !sub.IsHeld {
		t.Error("IsHeld = false on a held submission; a handler guard written against it would be a silent no-op")
	}
	if sub.HeldThreshold != 6 {
		t.Errorf("HeldThreshold = %d, want 6", sub.HeldThreshold)
	}

	// And after restore, which is when the reader actually shows it.
	if _, err := s.ReleaseHeld([]string{"s1"}, NoLimit()); err != nil {
		t.Fatalf("ReleaseHeld: %v", err)
	}
	sub, err = s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("GetSubmission after restore: %v", err)
	}
	if sub.IsHeld {
		t.Error("IsHeld = true after restore")
	}

	stored, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	sum := 0
	for _, sig := range stored {
		sum += sig.Weight
	}
	if sum != sub.SpamScore {
		t.Errorf("the reader would show score %d beside a breakdown summing to %d", sub.SpamScore, sum)
	}
}

// TestAcceptedReadsCarryEveryColumn pins the invariant chosen over splitting
// Submission into held and accepted types: every read path populates every
// column, so a Submission means the same thing regardless of which function
// returned it.
//
// Four read paths hand-wrote a subset of the columns, which had two
// consequences. The
// schema defaults notified to 1, so an accepted row came back claiming it had
// never been notified — and a guard written as `if !sub.Notified { send it }`
// would have fired on every listed submission. And a *restored* submission
// keeps its spam_score on purpose (it is the evidence of a false positive), so
// those paths reported score 0 for a row the database says scored 11.
//
// Nothing rendered these fields from a partial path yet, which is exactly why
// this is worth pinning: the same class of bug already shipped once, as a
// quarantine panel reading "score 0" above a breakdown summing to 11.
func TestAcceptedReadsCarryEveryColumn(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	// Hold it, then restore it: that is the state where the quarantine columns
	// on an accepted row are non-zero and therefore observable.
	now := time.Now().UTC()
	if _, err := s.TakeHeldSubmission(heldFixture("r1", "f1", 11, now), 11, 6,
		[]SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 11}}, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}
	if _, err := s.ReleaseHeld([]string{"r1"}, NoLimit()); err != nil {
		t.Fatalf("ReleaseHeld: %v", err)
	}
	if _, err := s.DB().Exec("UPDATE submissions SET notified = 1 WHERE id = 'r1'"); err != nil {
		t.Fatal(err)
	}

	find := func(subs []Submission) (Submission, bool) {
		for _, sub := range subs {
			if sub.ID == "r1" {
				return sub, true
			}
		}
		return Submission{}, false
	}

	check := func(t *testing.T, path string, sub Submission) {
		t.Helper()
		if sub.SpamScore != 11 {
			t.Errorf("%s: SpamScore = %d, want 11 (a restored row keeps its score)", path, sub.SpamScore)
		}
		if sub.HeldThreshold != 6 {
			t.Errorf("%s: HeldThreshold = %d, want 6", path, sub.HeldThreshold)
		}
		if !sub.Notified {
			t.Errorf("%s: Notified = false, want true", path)
		}
		if sub.IsHeld {
			t.Errorf("%s: IsHeld = true for a restored submission", path)
		}
	}

	t.Run("ListSubmissions", func(t *testing.T) {
		subs, err := s.ListSubmissions("f1")
		if err != nil {
			t.Fatalf("ListSubmissions: %v", err)
		}
		sub, ok := find(subs)
		if !ok {
			t.Fatal("restored submission missing from ListSubmissions")
		}
		check(t, "ListSubmissions", sub)
	})

	t.Run("ListSubmissionsPaged", func(t *testing.T) {
		subs, err := s.ListSubmissionsPaged("f1", 25, 0)
		if err != nil {
			t.Fatalf("ListSubmissionsPaged: %v", err)
		}
		sub, ok := find(subs)
		if !ok {
			t.Fatal("restored submission missing from ListSubmissionsPaged")
		}
		check(t, "ListSubmissionsPaged", sub)
	})

	t.Run("RecentSubmissions", func(t *testing.T) {
		recent, err := s.RecentSubmissions(10)
		if err != nil {
			t.Fatalf("RecentSubmissions: %v", err)
		}
		for _, rec := range recent {
			if rec.ID == "r1" {
				check(t, "RecentSubmissions", rec.Submission)
				if rec.FormName != "Contact" {
					t.Errorf("RecentSubmissions: FormName = %q, want Contact", rec.FormName)
				}
				return
			}
		}
		t.Fatal("restored submission missing from RecentSubmissions")
	})

	t.Run("SearchSubmissions", func(t *testing.T) {
		hits, err := s.SearchSubmissions("Bot", access.AllForms(), 25)
		if err != nil {
			t.Fatalf("SearchSubmissions: %v", err)
		}
		for _, hit := range hits {
			if hit.ID == "r1" {
				check(t, "SearchSubmissions", hit.Submission)
				if hit.FormName != "Contact" {
					t.Errorf("SearchSubmissions: FormName = %q, want Contact", hit.FormName)
				}
				return
			}
		}
		t.Fatal("restored submission missing from SearchSubmissions")
	})
}

// GetHeldSubmission had no direct test, and its ErrNoRows path is what the
// restore handler now uses to tell "already restored" from a real fault.
func TestGetHeldSubmission(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	now := time.Now().UTC()
	if _, err := s.TakeHeldSubmission(heldFixture("h1", "f1", 9, now), 9, 6, nil, NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	got, err := s.GetHeldSubmission("h1")
	if err != nil {
		t.Fatalf("GetHeldSubmission: %v", err)
	}
	if got.SpamScore != 9 || !got.IsHeld {
		t.Errorf("got score %d held %v, want 9 / true", got.SpamScore, got.IsHeld)
	}

	// The two reasons a held row can be missing must be distinguishable, because
	// the restore handler owes opposite messages for them: "already restored —
	// it is in the inbox" versus "it no longer exists". Reporting the first for
	// the second sends an operator looking for a permanently deleted submission.
	t.Run("an id that never existed is ErrSubmissionGone", func(t *testing.T) {
		_, err := s.GetHeldSubmission("nope")
		if !errors.Is(err, ErrSubmissionGone) {
			t.Errorf("err = %v, want ErrSubmissionGone", err)
		}
		if errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v must not also read as 'not held' — the two mean opposite things to the operator", err)
		}
	})

	t.Run("a deleted submission is ErrSubmissionGone", func(t *testing.T) {
		if _, err := s.TakeHeldSubmission(heldFixture("purged", "f1", 9, now), 9, 6, nil, NoLimit()); err != nil {
			t.Fatalf("TakeHeldSubmission: %v", err)
		}
		// Scoped to this subtest's own row. Clearing the quarantine would take h1 with it
		// and break the sibling below — these subtests share one store, so a
		// global mutation here is a landmine for whoever adds the next one.
		if _, err := s.DeleteHeld([]string{"purged"}, access.AllForms()); err != nil {
			t.Fatalf("DeleteHeld: %v", err)
		}
		if _, err := s.GetHeldSubmission("purged"); !errors.Is(err, ErrSubmissionGone) {
			t.Errorf("err = %v, want ErrSubmissionGone for a purged submission", err)
		}
	})

	t.Run("an accepted submission is not held, but still exists", func(t *testing.T) {
		if _, err := s.ReleaseHeld([]string{"h1"}, NoLimit()); err != nil {
			t.Fatalf("ReleaseHeld: %v", err)
		}
		_, err := s.GetHeldSubmission("h1")
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNoRows for a restored submission", err)
		}
		if errors.Is(err, ErrSubmissionGone) {
			t.Errorf("err = %v must not read as gone — the submission is in the inbox", err)
		}
	})
}
