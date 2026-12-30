package store

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

func TestCreateSubmissionListSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	sub := Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice","email":"a@b.com"}`, IP: "1.2.3.4"}
	if _, err := s.TakeSubmission(sub, NoLimit()); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(subs) != 1 {
		t.Fatalf("len = %d, want 1", len(subs))
	}
	if subs[0].Data["name"] != "Alice" {
		t.Errorf("Data[name] = %q, want %q", subs[0].Data["name"], "Alice")
	}
	if subs[0].IP != "1.2.3.4" {
		t.Errorf("IP = %q, want %q", subs[0].IP, "1.2.3.4")
	}
	if subs[0].Read {
		t.Error("Read = true, want false for new submission")
	}
}

// TestCreateSubmissionPersistsCreatedAt pins that a caller-supplied CreatedAt is
// the value written to the row, so the timestamp the notification email reports
// is the same one the admin UI shows.
func TestCreateSubmissionPersistsCreatedAt(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	want := time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC)
	if _, err := s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`, CreatedAt: want}, NoLimit()); err != nil {
		t.Fatalf("error = %v", err)
	}
	sub, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if !sub.CreatedAt.Equal(want) {
		t.Errorf("CreatedAt = %v, want %v", sub.CreatedAt, want)
	}
}

// TestCreateSubmissionZeroCreatedAtDefaultsToNow keeps callers that leave
// CreatedAt unset (tests, future call sites) from writing year 0001 rows.
func TestCreateSubmissionZeroCreatedAtDefaultsToNow(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	before := time.Now().UTC().Add(-2 * time.Second)
	if _, err := s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit()); err != nil {
		t.Fatalf("error = %v", err)
	}
	sub, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if sub.CreatedAt.Before(before) {
		t.Errorf("CreatedAt = %v, want a time at or after %v", sub.CreatedAt, before)
	}
}

func TestMarkRead(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	if err := s.MarkRead("s1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if !subs[0].Read {
		t.Error("Read = false, want true after MarkRead")
	}
}

func TestMarkAllRead(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`}, NoLimit())
	if err := s.MarkAllRead("f1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	for _, sub := range subs {
		if !sub.Read {
			t.Errorf("submission %s Read = false, want true", sub.ID)
		}
	}
}

func TestDeleteSubmission(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	if err := s.DeleteSubmission("s1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 0 {
		t.Errorf("len = %d, want 0", len(subs))
	}
}

func TestDeleteSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s3", FormID: "f1", RawData: `{}`}, NoLimit())
	if _, err := s.DeleteSubmissions("f1", []string{"s1", "s3"}); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 1 || subs[0].ID != "s2" {
		t.Errorf("subs = %+v, want only s2 remaining", subs)
	}
}

func TestDeleteSubmissionsScopedToForm(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_ = s.CreateForm(Form{ID: "f2", Name: "D", EmailTo: "m@e.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s2", FormID: "f2", RawData: `{}`}, NoLimit())
	// Requesting s2's ID under f1's scope must not delete it.
	if _, err := s.DeleteSubmissions("f1", []string{"s1", "s2"}); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f2")
	if len(subs) != 1 {
		t.Errorf("f2 subs = %d, want 1 (cross-form delete must not happen)", len(subs))
	}
}

func TestDeleteSubmissionsEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	if _, err := s.DeleteSubmissions("f1", nil); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 1 {
		t.Errorf("subs = %d, want 1 (empty ids must delete nothing)", len(subs))
	}
}

func TestUnreadCount(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s3", FormID: "f1", RawData: `{}`}, NoLimit())

	count, err := s.UnreadCount("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 3 {
		t.Errorf("UnreadCount = %d, want 3", count)
	}

	_ = s.MarkRead("s1")
	count, _ = s.UnreadCount("f1")
	if count != 2 {
		t.Errorf("UnreadCount after read = %d, want 2", count)
	}

	_ = s.DeleteSubmission("s2")
	count, _ = s.UnreadCount("f1")
	if count != 1 {
		t.Errorf("UnreadCount after delete = %d, want 1", count)
	}
}

func TestListSubmissionsEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	subs, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(subs) != 0 {
		t.Errorf("len = %d, want 0", len(subs))
	}
}

func TestCreateSubmissionInvalidFormID(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.TakeSubmission(Submission{ID: "s1", FormID: "nonexistent", RawData: `{}`}, NoLimit())
	if err == nil {
		t.Fatal("expected foreign key error for nonexistent form_id, got nil")
	}
}

func TestCountAllSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`}, NoLimit())
	count, err := s.CountAllSubmissions(access.AllForms())
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
}

func TestGetSubmission(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice"}`, IP: "1.2.3.4"}, NoLimit())
	sub, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if sub.Data["name"] != "Alice" {
		t.Errorf("Data[name] = %q, want Alice", sub.Data["name"])
	}
	if sub.IP != "1.2.3.4" {
		t.Errorf("IP = %q, want 1.2.3.4", sub.IP)
	}
}

func TestGetSubmissionNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.GetSubmission("nonexistent")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestListSubmissionsPaged(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	for i := 1; i <= 5; i++ {
		_, _ = s.TakeSubmission(Submission{
			ID:      fmt.Sprintf("s%d", i),
			FormID:  "f1",
			RawData: fmt.Sprintf(`{"n":"%d"}`, i),
		}, NoLimit())
	}

	tests := []struct {
		name   string
		limit  int
		offset int
		want   int
	}{
		{"first page of 3", 3, 0, 3},
		{"second page of 3", 3, 3, 2},
		{"page beyond end", 3, 10, 0},
		{"full page", 5, 0, 5},
		{"limit 1", 1, 0, 1},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			subs, err := s.ListSubmissionsPaged("f1", tt.limit, tt.offset)
			if err != nil {
				t.Fatalf("error = %v", err)
			}
			if len(subs) != tt.want {
				t.Errorf("len = %d, want %d", len(subs), tt.want)
			}
		})
	}
}

func TestListSubmissionsPagedEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})
	subs, err := s.ListSubmissionsPaged("f1", 20, 0)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(subs) != 0 {
		t.Errorf("len = %d, want 0", len(subs))
	}
}

func TestCountSubmissions(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_ = s.CreateForm(Form{ID: "f1", Name: "C", EmailTo: "m@e.com"})

	count, err := s.CountSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 0 {
		t.Errorf("count = %d, want 0", count)
	}

	_, _ = s.TakeSubmission(Submission{ID: "s1", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s2", FormID: "f1", RawData: `{}`}, NoLimit())
	_, _ = s.TakeSubmission(Submission{ID: "s3", FormID: "f1", RawData: `{}`}, NoLimit())

	count, err = s.CountSubmissions("f1")
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if count != 3 {
		t.Errorf("count = %d, want 3", count)
	}
}

// TestCreateSubmissionStoresTheScoreOnEveryReadPath covers the two columns
// TakeSubmission started writing, beside the code that writes them.
//
// Until this branch, spam_score and held_threshold were written only by
// TakeHeldSubmission, and every read-path test builds its row with
// TakeHeldSubmission + ReleaseHeld. So the accepted-path write was
// guarded only from internal/handler, two layers up — a refactor there would
// have taken the guard with it.
//
// Each read is checked because they share heldColumns by invariant
// (TestEverySubmissionReadUsesTheSharedColumnList) rather than by construction,
// and the drawer that reported this bug uses GetSubmission while the list page
// uses ListSubmissionsPaged.
func TestCreateSubmissionStoresTheScoreOnEveryReadPath(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	const (
		wantScore     = 3
		wantThreshold = 6
	)
	if _, err := s.TakeSubmission(Submission{
		ID: "s1", FormID: "f1", RawData: `{"name":"Ana"}`,
		SpamScore: wantScore, HeldThreshold: wantThreshold,
	}, NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}

	check := func(t *testing.T, where string, got Submission) {
		t.Helper()
		if got.SpamScore != wantScore {
			t.Errorf("%s: SpamScore = %d, want %d", where, got.SpamScore, wantScore)
		}
		if got.HeldThreshold != wantThreshold {
			t.Errorf("%s: HeldThreshold = %d, want %d", where, got.HeldThreshold, wantThreshold)
		}
		if got.IsHeld {
			t.Errorf("%s: IsHeld = true; a scored submission is not a held one, and "+
				"the reader uses this to decide which screen it belongs on", where)
		}
	}

	one, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	check(t, "GetSubmission", one)

	list, err := s.ListSubmissions("f1")
	if err != nil {
		t.Fatalf("ListSubmissions: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("ListSubmissions returned %d rows, want 1", len(list))
	}
	check(t, "ListSubmissions", list[0])

	paged, err := s.ListSubmissionsPaged("f1", 10, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsPaged: %v", err)
	}
	if len(paged) != 1 {
		t.Fatalf("ListSubmissionsPaged returned %d rows, want 1", len(paged))
	}
	check(t, "ListSubmissionsPaged", paged[0])

	// A scored submission that was never held still has no breakdown. The
	// reader branches on that to tell "passed" from "was held, then restored".
	signals, err := s.SubmissionSignals("s1")
	if err != nil {
		t.Fatalf("SubmissionSignals: %v", err)
	}
	if len(signals) != 0 {
		t.Errorf("SubmissionSignals returned %d rows for an accepted submission, want 0", len(signals))
	}
}

// subFixture is an accepted submission for the listing tests below.
func subFixture(id, formID string, at time.Time) Submission {
	return Submission{
		ID:        id,
		FormID:    formID,
		Data:      map[string]string{"message": id},
		RawData:   `{"message":"` + id + `"}`,
		CreatedAt: at,
	}
}

// TestMarkUnreadIsTheInverseOfMarkRead. Without it the MCP surface can only ever
// move a message one way, and "mark it back, I hadn't dealt with it" is the
// obvious next request.
func TestMarkUnreadIsTheInverseOfMarkRead(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	if _, err := s.TakeSubmission(subFixture("s1", "f1", time.Now()), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if err := s.MarkRead("s1"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}

	if err := s.MarkUnread("s1"); err != nil {
		t.Fatalf("MarkUnread: %v", err)
	}
	got, err := s.GetSubmission("s1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	if got.Read {
		t.Error("Read = true after MarkUnread")
	}

	n, err := s.UnreadCount("f1")
	if err != nil {
		t.Fatalf("UnreadCount: %v", err)
	}
	if n != 1 {
		t.Errorf("UnreadCount = %d, want 1 — the badge must agree with the row", n)
	}
}

// TestListSubmissionsFiltered covers the cross-form unread listing the MCP
// client asks for, which no existing method provides: ListSubmissionsPaged is
// scoped to one form and does not filter on read.
func TestListSubmissionsFiltered(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	for _, id := range []string{"f1", "f2"} {
		if err := s.CreateForm(Form{ID: id, Name: id}); err != nil {
			t.Fatalf("CreateForm(%s): %v", id, err)
		}
	}
	base := time.Now().UTC().Truncate(time.Second)
	// Deliberately out of insertion order, so an ORDER BY that does nothing
	// would be visible.
	for i, sub := range []Submission{
		subFixture("a", "f1", base.Add(-3*time.Hour)),
		subFixture("b", "f1", base.Add(-1*time.Hour)),
		subFixture("c", "f2", base.Add(-2*time.Hour)),
	} {
		if _, err := s.TakeSubmission(sub, NoLimit()); err != nil {
			t.Fatalf("TakeSubmission #%d: %v", i, err)
		}
	}
	if err := s.MarkRead("b"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	// A held submission must never appear: quarantine is not the inbox.
	if _, err := s.TakeHeldSubmission(
		Submission{ID: "held", FormID: "f1", RawData: `{}`, CreatedAt: base}, 9, 6, nil, NoLimit(),
	); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}

	tests := []struct {
		name          string
		formID        string
		read          ReadFilter
		limit, offset int
		want          []string
	}{
		{"every form, newest first", "", ReadAny, 10, 0, []string{"b", "c", "a"}},
		{"unread across every form", "", ReadUnread, 10, 0, []string{"c", "a"}},
		{"read across every form", "", ReadRead, 10, 0, []string{"b"}},
		{"one form", "f1", ReadAny, 10, 0, []string{"b", "a"}},
		{"one form, unread only", "f1", ReadUnread, 10, 0, []string{"a"}},
		{"one form, read only", "f1", ReadRead, 10, 0, []string{"b"}},
		{"paged", "", ReadAny, 2, 0, []string{"b", "c"}},
		{"paged, second page", "", ReadAny, 2, 2, []string{"a"}},
		{"past the end", "", ReadAny, 10, 99, nil},
		{"unknown form", "nope", ReadAny, 10, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := s.ListSubmissionsFiltered(tt.formID, tt.read, TagFilter{}, access.AllForms(), tt.limit, tt.offset)
			if err != nil {
				t.Fatalf("ListSubmissionsFiltered: %v", err)
			}
			if !slices.Equal(subIDs(got), tt.want) {
				t.Errorf("ids = %v, want %v", subIDs(got), tt.want)
			}
			for _, sub := range got {
				if sub.IsHeld {
					t.Errorf("submission %s is held; quarantine must not leak into the inbox listing", sub.ID)
				}
			}
		})
	}
}

// TestListSubmissionsFilteredPopulatesTheWholeStruct. AGENTS.md §5: a query
// selecting a subset of the columns returns a value whose other fields are
// silently zero, which shipped a screen reading score 0 beside a breakdown
// summing to 11.
func TestListSubmissionsFilteredPopulatesTheWholeStruct(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	sub := subFixture("s1", "f1", time.Now())
	sub.IP = "203.0.113.9"
	sub.SpamScore = 4
	sub.HeldThreshold = 6
	if _, err := s.TakeSubmission(sub, NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}

	got, err := s.ListSubmissionsFiltered("f1", ReadAny, TagFilter{}, access.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsFiltered: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d submissions, want 1", len(got))
	}
	switch {
	case got[0].IP != "203.0.113.9":
		t.Errorf("IP = %q, want the stored value", got[0].IP)
	case got[0].SpamScore != 4:
		t.Errorf("SpamScore = %d, want 4", got[0].SpamScore)
	case got[0].HeldThreshold != 6:
		t.Errorf("HeldThreshold = %d, want 6", got[0].HeldThreshold)
	case !got[0].Notified:
		t.Error("Notified = false; an accepted submission defaults to notified")
	case got[0].Data["message"] != "s1":
		t.Errorf("Data = %v, want the decoded JSON", got[0].Data)
	case got[0].CreatedAt.IsZero():
		t.Error("CreatedAt is zero")
	}
}

// TestListSubmissionsFilteredAppliesReadInSQL is the regression test for a bug
// the review found: the read filter used to be applied by the caller, to the
// page LIMIT and OFFSET had already chosen.
//
// The shape that breaks is an inbox where every read submission sorts behind a
// full page of unread ones. Filtering afterwards then thins that page to
// nothing and reports "you have no read messages" — while a later offset
// returns them. Only pushing the filter into the query gets this right, and a
// single-page fixture would pass either way.
func TestListSubmissionsFilteredAppliesReadInSQL(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	base := time.Now().UTC().Truncate(time.Second)
	// One old read submission, then thirty newer unread ones on top of it.
	if _, err := s.TakeSubmission(subFixture("old-read", "f1", base.Add(-100*time.Hour)), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}
	if err := s.MarkRead("old-read"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	for i := range 30 {
		id := fmt.Sprintf("unread-%02d", i)
		if _, err := s.TakeSubmission(subFixture(id, "f1", base.Add(-time.Duration(i)*time.Minute)), NoLimit()); err != nil {
			t.Fatalf("TakeSubmission(%s): %v", id, err)
		}
	}

	// The default page size, which is what a client actually asks for.
	got, err := s.ListSubmissionsFiltered("f1", ReadRead, TagFilter{}, access.AllForms(), 25, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsFiltered: %v", err)
	}
	if len(got) != 1 || got[0].ID != "old-read" {
		t.Fatalf("read listing returned %d rows %v, want exactly old-read.\n"+
			"The read filter is being applied to a page that LIMIT already chose, "+
			"so a read submission behind a screenful of unread ones is invisible.",
			len(got), subIDs(got))
	}

	// And the complement still holds: the unread listing is unaffected by it.
	unread, err := s.ListSubmissionsFiltered("f1", ReadUnread, TagFilter{}, access.AllForms(), 25, 0)
	if err != nil {
		t.Fatalf("ListSubmissionsFiltered: %v", err)
	}
	if len(unread) != 25 {
		t.Errorf("unread listing returned %d rows, want a full page of 25", len(unread))
	}
	for _, sub := range unread {
		if sub.Read {
			t.Errorf("submission %s is read but appeared in the unread listing", sub.ID)
		}
	}
}

// TestListSubmissionsFilteredRefusesAnUnknownFilter. The default branch must
// deny rather than widen: silently returning the whole inbox to a caller that
// asked for a subset is the failure this type exists to prevent.
func TestListSubmissionsFilteredRefusesAnUnknownFilter(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	if _, err := s.TakeSubmission(subFixture("s1", "f1", time.Now()), NoLimit()); err != nil {
		t.Fatalf("TakeSubmission: %v", err)
	}

	for _, bad := range []ReadFilter{"", "READ", "unread ", "anything"} {
		got, err := s.ListSubmissionsFiltered("f1", bad, TagFilter{}, access.AllForms(), 10, 0)
		if err == nil {
			t.Errorf("ReadFilter(%q) was accepted and returned %d rows", bad, len(got))
		}
		if got != nil {
			t.Errorf("ReadFilter(%q) returned rows alongside an error", bad)
		}
	}
}

// subIDs is a helper shared by the listing tests. Named apart from search_test's
// ids, which does the same job for SearchResult.
func subIDs(subs []Submission) []string {
	out := make([]string, 0, len(subs))
	for _, s := range subs {
		out = append(out, s.ID)
	}
	return out
}
