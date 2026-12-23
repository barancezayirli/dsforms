package store

import (
	"errors"
	"fmt"
	"testing"
)

// GRD-R21, GRD-AC47, GRD-D10: who a broadcast's delivery goes to.
func TestTheRecipientOfADelivery(t *testing.T) {
	t.Parallel()
	s, err := New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	// Ada is on two waitlists, under another name on each.
	for _, wl := range []struct{ id, name string }{{"a", "Workshop places"}, {"b", "Yılmaz & Söhne"}} {
		if err := s.CreateWaitlist(Waitlist{ID: wl.id, Name: wl.name}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []WaitlistEntry{
		{ID: "a1", WaitlistID: "a", Email: "first@example.com", RawData: `{"name":"First"}`},
		{ID: "b1", WaitlistID: "b", Email: "ada@example.com", RawData: `{"name":"A. Byron"}`},
		{ID: "a2", WaitlistID: "a", Email: "ada@example.com", RawData: `{"name":"Ada","city":"London"}`},
		{ID: "a3", WaitlistID: "a", Email: "none@example.com", RawData: `{"city":"Berlin"}`},
		{ID: "a4", WaitlistID: "a", Email: "broken@example.com", RawData: `not json`},
		{ID: "a5", WaitlistID: "a", Email: "gone@example.com", RawData: `{"name":"Gone"}`},
		{ID: "a6", WaitlistID: "a", Email: "last@example.com", RawData: `{"name":"Last"}`},
	} {
		if _, err := s.TakeEntry(e, NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"a", "b"} {
		if _, err := s.BroadcastToWaitlist(Broadcast{ID: "of-" + id, WaitlistID: id, Subject: "s", Body: "b"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteEntry("a", "a5"); err != nil {
		t.Fatal(err)
	}
	deliveries, err := s.NextPendingDeliveries(100)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Recipient{}
	for _, d := range deliveries {
		r, err := s.DeliveryRecipient(d.ID)
		if err != nil {
			t.Fatalf("%s: %v", d.Email, err)
		}
		got[d.BroadcastID+" "+d.Email] = r
	}
	if len(got) != 6 { // but the one who was removed: removed_person_test.go
		t.Errorf("GRD-AC47 emails wait for %v", got)
	}
	for of, want := range map[string]Recipient{
		"of-a first@example.com":  {"Workshop places", "First", 1},
		"of-a ada@example.com":    {"Workshop places", "Ada", 2},
		"of-b ada@example.com":    {"Yılmaz & Söhne", "A. Byron", 1},
		"of-a none@example.com":   {"Workshop places", "", 3},
		"of-a broken@example.com": {"Workshop places", "", 4},
		"of-a last@example.com":   {"Workshop places", "Last", 5},
	} {
		if got[of] != want {
			t.Errorf("GRD-AC47 %s is %+v, want %+v", of, got[of], want)
		}
	}
	if _, err := s.DeliveryRecipient("no such delivery"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown delivery gave %v, want ErrNotFound", err)
	}
}

// The emails to a waitlist name a person by the rule of the list (internal/sender).
func TestTheRecipientIsNamedAsTheListNamesThem(t *testing.T) { // M4, GRD-D23
	t.Parallel()
	s := mustNew(t)
	seedWaitlist(t, s)
	want := map[string]string{}
	for i, one := range []struct{ data, name string }{
		{`{"Name":"Hannah"}`, "Hannah"},
		{`{"NAME":"Hannah"}`, "Hannah"},
		{`{"full_name":"Hannah Meyer"}`, "Hannah Meyer"},
		{`{"Full Name":"Hannah Meyer"}`, "Hannah Meyer"},
		{`{"fullName":"Hannah Meyer","company":"Boxworks"}`, "Hannah Meyer"},
		{`{"name":"Hannah","full_name":"Hannah Meyer"}`, "Hannah"},
		{`{"name":" ","full_name":"Hannah Meyer"}`, "Hannah Meyer"},
		{`{"username":"hm","company name":"Boxworks","from":"Berlin","subject":"Places"}`, ""},
	} {
		email := fmt.Sprint("p", i, "@example.com")
		want[email] = one.name
		if _, err := s.TakeEntry(WaitlistEntry{ID: email, WaitlistID: "wl", Email: email, RawData: one.data}, NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.BroadcastToWaitlist(Broadcast{ID: "b", WaitlistID: "wl", Subject: "s", Body: "b"}, nil); err != nil {
		t.Fatal(err)
	}
	waiting, err := s.NextPendingDeliveries(100)
	if err != nil || len(waiting) != len(want) {
		t.Fatalf("%d emails wait, want %d (%v)", len(waiting), len(want), err)
	}
	for _, d := range waiting {
		if r, err := s.DeliveryRecipient(d.ID); err != nil || r.Name != want[d.Email] {
			t.Errorf("M4 %s is named %q (%v), want %q", d.Email, r.Name, err, want[d.Email])
		}
	}
}
