package store

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestWaitlistCRUD(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	wl := Waitlist{
		ID:             "wl-1",
		Name:           "Launch List",
		Redirect:       "https://site.com/joined",
		ConfirmSubject: "You're in!",
		ConfirmBody:    "Hi {{email}}, you are #{{position}}.",
	}
	if err := s.CreateWaitlist(wl); err != nil {
		t.Fatalf("CreateWaitlist error = %v", err)
	}

	got, err := s.GetWaitlist("wl-1")
	if err != nil {
		t.Fatalf("GetWaitlist error = %v", err)
	}
	if got.Name != "Launch List" || got.Redirect != "https://site.com/joined" ||
		got.ConfirmSubject != "You're in!" || got.ConfirmBody != "Hi {{email}}, you are #{{position}}." {
		t.Errorf("GetWaitlist = %+v, want all fields round-tripped", got)
	}

	wl.Name = "Renamed"
	if err := s.UpdateWaitlist(wl); err != nil {
		t.Fatalf("UpdateWaitlist error = %v", err)
	}
	got, _ = s.GetWaitlist("wl-1")
	if got.Name != "Renamed" {
		t.Errorf("after update Name = %q, want Renamed", got.Name)
	}

	list, err := s.ListWaitlists()
	if err != nil {
		t.Fatalf("ListWaitlists error = %v", err)
	}
	if len(list) != 1 || list[0].EntryCount != 0 {
		t.Errorf("ListWaitlists = %+v, want 1 item with EntryCount 0", list)
	}

	if err := s.DeleteWaitlist("wl-1"); err != nil {
		t.Fatalf("DeleteWaitlist error = %v", err)
	}
	if _, err := s.GetWaitlist("wl-1"); err == nil {
		t.Error("GetWaitlist after delete: want error, got nil")
	}
}

func TestDeleteWaitlistNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	err := s.DeleteWaitlist("missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteWaitlist(missing) error = %v, want ErrNotFound", err)
	}
}

func TestUpdateWaitlistNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	err := s.UpdateWaitlist(Waitlist{ID: "missing", Name: "X"})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateWaitlist(missing) error = %v, want ErrNotFound", err)
	}
}

func seedWaitlist(t *testing.T, s *Store, people ...string) {
	t.Helper()
	if err := s.CreateWaitlist(Waitlist{ID: "wl", Name: "WL"}); err != nil {
		t.Fatalf("seed waitlist: %v", err)
	}
	for _, email := range people {
		if _, err := s.TakeEntry(WaitlistEntry{ID: "of-" + email, WaitlistID: "wl", Email: email, RawData: `{}`}, NoLimit()); err != nil {
			t.Fatalf("seed %s: %v", email, err)
		}
	}
}

func TestCreateEntryDedupAndPosition(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)

	first, err := s.TakeEntry(WaitlistEntry{
		ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{"name":"Al"}`, IP: "1.1.1.1",
	}, NoLimit())
	if err != nil {
		t.Fatalf("TakeEntry e1 error = %v", err)
	}
	if first.Position != 1 || first.Already {
		t.Errorf("first entry: pos=%d already=%v, want 1/false", first.Position, first.Already)
	}

	second, err := s.TakeEntry(WaitlistEntry{
		ID: "e2", WaitlistID: "wl", Email: "b@x.com", RawData: `{}`,
	}, NoLimit())
	if err != nil {
		t.Fatalf("TakeEntry e2 error = %v", err)
	}
	if second.Position != 2 || second.Already {
		t.Errorf("second entry: pos=%d already=%v, want 2/false", second.Position, second.Already)
	}

	// Duplicate email → no new row, alreadyJoined true, original position returned.
	dup, err := s.TakeEntry(WaitlistEntry{
		ID: "e3", WaitlistID: "wl", Email: "a@x.com", RawData: `{"name":"changed"}`,
	}, NoLimit())
	if err != nil {
		t.Fatalf("TakeEntry dup error = %v", err)
	}
	if dup.Position != 1 || !dup.Already {
		t.Errorf("dup entry: pos=%d already=%v, want 1/true", dup.Position, dup.Already)
	}

	n, err := s.CountEntries("wl")
	if err != nil {
		t.Fatalf("CountEntries error = %v", err)
	}
	if n != 2 {
		t.Errorf("CountEntries = %d, want 2", n)
	}
}

func TestListEntriesPagedWithPosition(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	for i, email := range []string{"a@x.com", "b@x.com", "c@x.com"} {
		if _, err := s.TakeEntry(WaitlistEntry{
			ID: fmt.Sprintf("e%d", i), WaitlistID: "wl", Email: email, RawData: `{}`,
		}, NoLimit()); err != nil {
			t.Fatalf("seed entry %s: %v", email, err)
		}
	}

	entries, err := s.ListEntriesPaged("wl", 10, 0)
	if err != nil {
		t.Fatalf("ListEntriesPaged error = %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	// In the order of their position.
	if entries[0].Email != "a@x.com" || entries[0].Position != 1 {
		t.Errorf("entries[0] = %s pos %d, want a@x.com pos 1", entries[0].Email, entries[0].Position)
	}
	if entries[0].Data == nil {
		t.Error("Data should be a non-nil map")
	}
}

func TestDeleteEntry(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	if _, err := s.TakeEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`}, NoLimit()); err != nil {
		t.Fatalf("seed entry: %v", err)
	}
	if err := s.DeleteEntry("wl", "e1"); err != nil {
		t.Fatalf("DeleteEntry error = %v", err)
	}
	n, _ := s.CountEntries("wl")
	if n != 0 {
		t.Errorf("CountEntries after delete = %d, want 0", n)
	}
}

func TestDeleteEntryWrongWaitlist(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	if _, err := s.TakeEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`}, NoLimit()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// Deleting under the wrong waitlist must not delete and must report ErrNoRows.
	if err := s.DeleteEntry("other", "e1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteEntry wrong waitlist err = %v, want ErrNotFound", err)
	}
	if n, _ := s.CountEntries("wl"); n != 1 {
		t.Errorf("entry should remain; count = %d, want 1", n)
	}
}

func TestListEntriesAll(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	for i, email := range []string{"a@x.com", "b@x.com"} {
		if _, err := s.TakeEntry(WaitlistEntry{
			ID: fmt.Sprintf("le%d", i), WaitlistID: "wl", Email: email, RawData: `{}`,
		}, NoLimit()); err != nil {
			t.Fatalf("seed entry %s: %v", email, err)
		}
	}
	entries, err := s.ListEntries("wl")
	if err != nil {
		t.Fatalf("ListEntries error = %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("ListEntries returned %d, want 2", len(entries))
	}
	// Newest first, with positions.
	if entries[0].Email != "b@x.com" || entries[0].Position != 2 {
		t.Errorf("entries[0] = %s pos %d, want b@x.com pos 2", entries[0].Email, entries[0].Position)
	}
}

func TestBroadcastAndDeliveries(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s, "a@x.com", "b@x.com")

	b := Broadcast{ID: "b1", WaitlistID: "wl", Subject: "Launch", Body: "We are live"}
	if n, err := s.BroadcastToWaitlist(b, nil); err != nil || n != 2 {
		t.Fatalf("BroadcastToWaitlist = %d, %v, want 2 people", n, err)
	}

	got, err := s.GetBroadcast("b1")
	if err != nil {
		t.Fatalf("GetBroadcast error = %v", err)
	}
	if got.Status != "sending" || got.Subject != "Launch" {
		t.Errorf("GetBroadcast = %+v, want status sending subject Launch", got)
	}

	pending, err := s.NextPendingDeliveries(10)
	if err != nil {
		t.Fatalf("NextPendingDeliveries error = %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("pending = %d, want 2", len(pending))
	}

	if err := s.MarkDeliverySent(pending[0].ID); err != nil {
		t.Fatalf("MarkDeliverySent error = %v", err)
	}
	if err := s.MarkDeliveryFailed(pending[1].ID, "smtp 550", 3, time.Time{}); err != nil {
		t.Fatalf("MarkDeliveryFailed error = %v", err)
	}

	hasPending, _ := s.HasPendingDeliveries("b1")
	if !hasPending {
		t.Error("HasPendingDeliveries = false, want true (failed-but-under-cap stays pending)")
	}

	again, _ := s.NextPendingDeliveries(10)
	_ = s.MarkDeliveryFailed(again[0].ID, "smtp 550", 3, time.Time{}) // attempts 2
	last, _ := s.NextPendingDeliveries(10)
	_ = s.MarkDeliveryFailed(last[0].ID, "smtp 550", 3, time.Time{}) // attempts 3 → failed
	hasPending, _ = s.HasPendingDeliveries("b1")
	if hasPending {
		t.Error("HasPendingDeliveries = true, want false after reaching attempt cap")
	}

	sum, err := s.GetBroadcastSummary("b1")
	if err != nil {
		t.Fatalf("GetBroadcastSummary error = %v", err)
	}
	if sum.Total != 2 || sum.Sent != 1 || sum.Failed != 1 || sum.Pending != 0 {
		t.Errorf("summary = %+v, want total2 sent1 failed1 pending0", sum)
	}

	if err := s.MarkBroadcastDone("b1"); err != nil {
		t.Fatalf("MarkBroadcastDone error = %v", err)
	}
	sending, _ := s.ListSendingBroadcasts()
	if len(sending) != 0 {
		t.Errorf("ListSendingBroadcasts = %v, want empty", sending)
	}
}

func TestListBroadcasts(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s, "a@x.com")
	if _, err := s.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "wl", Subject: "S", Body: "B"}, nil); err != nil {
		t.Fatalf("BroadcastToWaitlist error = %v", err)
	}
	list, err := s.ListBroadcasts("wl")
	if err != nil {
		t.Fatalf("ListBroadcasts error = %v", err)
	}
	if len(list) != 1 || list[0].Subject != "S" || list[0].Total != 1 || list[0].Pending != 1 {
		t.Errorf("ListBroadcasts = %+v, want one summary total1 pending1", list)
	}
}

func TestCreateEntryRejectsEmptyEmail(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	_, err := s.TakeEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "", RawData: `{}`}, NoLimit())
	if err == nil {
		t.Error("TakeEntry with empty email: want error, got nil")
	}
}

func TestListWaitlistsCountsEntries(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	for i, e := range []string{"a@x.com", "b@x.com"} {
		if _, err := s.TakeEntry(WaitlistEntry{ID: fmt.Sprintf("e%d", i), WaitlistID: "wl", Email: e, RawData: `{}`}, NoLimit()); err != nil {
			t.Fatalf("seed %s: %v", e, err)
		}
	}
	list, err := s.ListWaitlists()
	if err != nil {
		t.Fatalf("ListWaitlists: %v", err)
	}
	if len(list) != 1 || list[0].EntryCount != 2 {
		t.Errorf("EntryCount = %+v, want 2", list)
	}
}

func TestDeleteWaitlistCascades(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	if _, err := s.TakeEntry(WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`}, NoLimit()); err != nil {
		t.Fatalf("seed entry: %v", err)
	}
	if _, err := s.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "wl", Subject: "S", Body: "B"}, nil); err != nil {
		t.Fatalf("seed broadcast: %v", err)
	}
	if err := s.DeleteWaitlist("wl"); err != nil {
		t.Fatalf("DeleteWaitlist: %v", err)
	}
	if n, _ := s.CountEntries("wl"); n != 0 {
		t.Errorf("entries after cascade = %d, want 0", n)
	}
	if list, _ := s.ListBroadcasts("wl"); len(list) != 0 {
		t.Errorf("broadcasts after cascade = %d, want 0", len(list))
	}
}

func TestBroadcastIsSending(t *testing.T) {
	t.Parallel()
	if !(Broadcast{Status: BroadcastStatusSending}).IsSending() {
		t.Error("IsSending should be true for sending status")
	}
	if (Broadcast{Status: BroadcastStatusDone}).IsSending() {
		t.Error("IsSending should be false for done status")
	}
}
