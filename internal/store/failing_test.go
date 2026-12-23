package store

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/screen"
)

// T15-AC2: what the data can't give is an error, never an empty list or a zero, and a
// write that fails is not there at all. That is asked of every method of the store, a new
// one too, without knowing which queries it makes.

// world is a store with something in every table, and what is needed to ask for it.
type world struct {
	*Store
	rule                    string
	delivery, failed, begun string // one waits, one was given up, one is under way
	mark                    HeldMark
}

func aWorld(t *testing.T) *world {
	t.Helper()
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	w := &world{Store: s}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(s.CreateForm(Form{ID: "f1", Name: "Contact"}))
	must(s.CreateForm(Form{ID: "f2", Name: "Orders"}))
	seen := time.Now().Add(-3 * time.Hour)
	for i := range 3 {
		must(s.CreateSubmission(Submission{ID: fmt.Sprint("s", i), FormID: "f1", RawData: `{"message":"a price list"}`, CreatedAt: seen.Add(time.Duration(i) * time.Minute)}))
	}
	must(s.MarkRead("s0"))
	signals := []SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 9}}
	for i := range 3 {
		must(s.CreateHeldSubmission(Submission{ID: fmt.Sprint("h", i), FormID: "f1", RawData: `{"message":"buy"}`, CreatedAt: seen.Add(time.Duration(i) * time.Minute)}, 9, 6, signals))
	}
	w.mark, err = s.NewestHeld()
	must(err)
	rule, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", "")
	must(err)
	w.rule = rule.ID

	must(s.CreateWaitlist(Waitlist{ID: "w1", Name: "Launch"}))
	for _, name := range []string{"amir", "bea", "chen"} {
		_, _, err := s.CreateEntry(WaitlistEntry{ID: name, WaitlistID: "w1", Email: name + "@example.com", RawData: `{"name":"` + name + `"}`})
		must(err)
	}
	_, err = s.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News", Body: "Soon."}, nil)
	must(err)
	waiting, err := s.NextPendingDeliveries(9)
	must(err)
	w.delivery, w.failed, w.begun = waiting[0].ID, waiting[1].ID, waiting[2].ID
	must(s.MarkDeliveryFailed(w.failed, "550 no such mailbox", 1))
	_, err = s.StartDelivery(w.begun)
	must(err)
	return w
}

func second[T any](_ T, err error) error        { return err }
func third[T, U any](_ T, _ U, err error) error { return err }

func methods() map[string]dbfail.Method[*world] {
	all := access.AllForms()
	reads := map[string]func(w *world) error{
		"SubmissionsPerDay":        func(w *world) error { return second(w.SubmissionsPerDay(7, all)) },
		"SubmissionsPerFormPerDay": func(w *world) error { return second(w.SubmissionsPerFormPerDay(7)) },
		"PerFormStats":             func(w *world) error { return second(w.PerFormStats(all)) },
		"RecentSubmissions":        func(w *world) error { return second(w.RecentSubmissions(5)) },
		"TopSpamSignals":           func(w *world) error { return second(w.TopSpamSignals(7, all)) },
		"HeldSince":                func(w *world) error { return third(w.HeldSince(7, all)) },
		"GetBroadcast":             func(w *world) error { return second(w.GetBroadcast("b1")) },
		"GetBroadcastSummary":      func(w *world) error { return second(w.GetBroadcastSummary("b1")) },
		"ListBroadcasts":           func(w *world) error { return second(w.ListBroadcasts("w1")) },
		"FailedTries":              func(w *world) error { return second(w.FailedTries("b1")) },
		"ListFailedDeliveries":     func(w *world) error { return second(w.ListFailedDeliveries("b1", 9)) },
		"NextPendingDeliveries":    func(w *world) error { return second(w.NextPendingDeliveries(9)) },
		"DeliveryRecipient":        func(w *world) error { return second(w.DeliveryRecipient(w.delivery)) },
		"HasPendingDeliveries":     func(w *world) error { return second(w.HasPendingDeliveries("b1")) },
		"ListSendingBroadcasts":    func(w *world) error { return second(w.ListSendingBroadcasts()) },
		"Contents":                 func(w *world) error { return second(w.Contents()) },
		"ListFilterRules":          func(w *world) error { return second(w.ListFilterRules()) },
		"GetForm":                  func(w *world) error { return second(w.GetForm("f1")) },
		"ListForms":                func(w *world) error { return second(w.ListForms(all)) },
		"Forms":                    func(w *world) error { return second(w.Forms(all)) },
		"NewestHeld":               func(w *world) error { return second(w.NewestHeld()) },
		"HeldSubmissions":          func(w *world) error { return second(w.HeldSubmissions(all, 9, 0)) },
		"HeldSubmissionsWhere":     func(w *world) error { return second(w.HeldSubmissionsWhere(HeldFilter{Forms: all}, 9, 0)) },
		"CountHeld":                func(w *world) error { return second(w.CountHeld(HeldFilter{Forms: all})) },
		"GetHeldSubmission":        func(w *world) error { return second(w.GetHeldSubmission("h1")) },
		"HeldCount":                func(w *world) error { return second(w.HeldCount()) },
		"SubmissionSignals":        func(w *world) error { return second(w.SubmissionSignals("h1")) },
		"NavCounts":                func(w *world) error { return second(w.NavCounts(all)) },
		"HeldCountForForm":         func(w *world) error { return second(w.HeldCountForForm("f1")) },
		"Neighbours":               func(w *world) error { _, _, _, _, err := w.Neighbours("f1", "s1"); return err },
		"SearchSubmissions":        func(w *world) error { return second(w.SearchSubmissions("price", all, 9)) },
		"ListSubmissions":          func(w *world) error { return second(w.ListSubmissions("f1")) },
		"ListSubmissionsFiltered":  func(w *world) error { return second(w.ListSubmissionsFiltered("f1", ReadAny, all, 9, 0)) },
		"CountAllSubmissions":      func(w *world) error { return second(w.CountAllSubmissions(all)) },
		"GetSubmission":            func(w *world) error { return second(w.GetSubmission("s1")) },
		"ListSubmissionsPaged":     func(w *world) error { return second(w.ListSubmissionsPaged("f1", 9, 0)) },
		"CountSubmissions":         func(w *world) error { return second(w.CountSubmissions("f1")) },
		"UnreadCount":              func(w *world) error { return second(w.UnreadCount("f1")) },
		"GetWaitlist":              func(w *world) error { return second(w.GetWaitlist("w1")) },
		"ListWaitlists":            func(w *world) error { return second(w.ListWaitlists()) },
		"CountEntries":             func(w *world) error { return second(w.CountEntries("w1")) },
		"ListEntriesPaged":         func(w *world) error { return second(w.ListEntriesPaged("w1", 9, 0)) },
		"ListEntries":              func(w *world) error { return second(w.ListEntries("w1")) },
	}
	writes := map[string]func(w *world) error{
		"BroadcastToWaitlist": func(w *world) error {
			return second(w.BroadcastToWaitlist(Broadcast{ID: "b2", WaitlistID: "w1", Subject: "More"}, nil))
		},
		"StartDelivery":      func(w *world) error { return second(w.StartDelivery(w.delivery)) },
		"ReturnDelivery":     func(w *world) error { return w.ReturnDelivery(w.begun) },
		"SettleDeliveries":   func(w *world) error { return w.SettleDeliveries() },
		"MarkDeliverySent":   func(w *world) error { return w.MarkDeliverySent(w.delivery) },
		"MarkDeliveryFailed": func(w *world) error { return w.MarkDeliveryFailed(w.delivery, "550 no", 3) },
		"MarkBroadcastDone":  func(w *world) error { return w.MarkBroadcastDone("b1") },
		"AddFilterRule": func(w *world) error {
			return second(w.AddFilterRule(screen.KindAllow, screen.TypeEmail, "b@example.com", ""))
		},
		"DeleteFilterRule": func(w *world) error { return second(w.DeleteFilterRule(w.rule)) },
		"CreateForm":       func(w *world) error { return w.CreateForm(Form{ID: "f3", Name: "New"}) },
		"UpdateForm":       func(w *world) error { return w.UpdateForm(Form{ID: "f1", Name: "Renamed"}) },
		"DeleteForm":       func(w *world) error { return w.DeleteForm("f1") },
		"ClearShownHeld":   func(w *world) error { return third(w.ClearShownHeld(w.mark)) },
		"ClearHeld":        func(w *world) error { return second(w.ClearHeld(HeldFilter{Forms: all}, 3)) },
		"CreateHeldSubmission": func(w *world) error {
			return w.CreateHeldSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}", RuleID: w.rule}, 9, 6,
				[]SpamSignal{{Check: "markup", Field: "a", Match: "x", Weight: 4}, {Check: "repeat", Field: "b", Match: "y", Weight: 5}})
		},
		"RestoreSubmission":  func(w *world) error { return second(w.RestoreSubmission("h1")) },
		"MarkSpam":           func(w *world) error { return second(w.MarkSpam("s1", "ada")) },
		"MarkNotified":       func(w *world) error { return w.MarkNotified("h1") },
		"DeleteHeld":         func(w *world) error { return second(w.DeleteHeld([]string{"h0", "h1"}, all)) },
		"PurgeHeldOlderThan": func(w *world) error { return second(w.PurgeHeldOlderThan(time.Now())) },
		"CreateSubmission": func(w *world) error {
			return w.CreateSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}", RuleID: w.rule})
		},
		"MarkRead":          func(w *world) error { return w.MarkRead("s1") },
		"MarkUnread":        func(w *world) error { return w.MarkUnread("s0") },
		"MarkAllRead":       func(w *world) error { return w.MarkAllRead("f1") },
		"DeleteSubmission":  func(w *world) error { return w.DeleteSubmission("s1") },
		"DeleteSubmissions": func(w *world) error { return second(w.DeleteSubmissions("f1", []string{"s0", "s1"})) },
		"CreateWaitlist":    func(w *world) error { return w.CreateWaitlist(Waitlist{ID: "w2", Name: "New"}) },
		"UpdateWaitlist":    func(w *world) error { return w.UpdateWaitlist(Waitlist{ID: "w1", Name: "Renamed"}) },
		"DeleteWaitlist":    func(w *world) error { return w.DeleteWaitlist("w1") },
		"CreateEntry": func(w *world) error {
			return third(w.CreateEntry(WaitlistEntry{ID: "new", WaitlistID: "w1", Email: "new@example.com"}))
		},
		"DeleteEntry": func(w *world) error { return w.DeleteEntry("w1", "chen") },
	}
	out := map[string]dbfail.Method[*world]{
		// Asked again: there is nothing to do, or something was seen before.
		"RestoreSubmission, of one that is not held": {Ask: func(w *world) error { return second(w.RestoreSubmission("s1")) }, Writes: true, Says: ErrNotFound},
		"RestoreSubmission, of one that is gone":     {Ask: func(w *world) error { return second(w.RestoreSubmission("gone")) }, Writes: true, Says: ErrSubmissionGone},
		"MarkSpam, of one that is held":              {Ask: func(w *world) error { return second(w.MarkSpam("h1", "ada")) }, Writes: true, Says: ErrNotFound},
	}
	for name, ask := range reads {
		out[name] = dbfail.Method[*world]{Ask: ask}
	}
	for name, ask := range writes {
		out[name] = dbfail.Method[*world]{Ask: ask, Writes: true}
	}
	return out
}

// TestEveryMethodOfTheStoreIsAskedWhatItSaysInTrouble holds the list above to be whole.
func TestEveryMethodOfTheStoreIsAskedWhatItSaysInTrouble(t *testing.T) { // T15-AC2
	t.Parallel()
	elsewhere := map[string]string{
		"Close": "ends it", "DB": "gives the handle",
		"BringUpToDate": "another file; internal/backup", "Usable": "another file; internal/backup", "CopyFrom": "another file; internal/backup",
	}
	people := reflect.TypeFor[*access.Accounts]()
	for i := range people.NumMethod() {
		elsewhere[people.Method(i).Name] = "about people; internal/access/failing_test.go"
	}
	for _, problem := range dbfail.Whole(reflect.TypeFor[*Store](), methods(), elsewhere) {
		t.Errorf("T15-AC2 %s", problem)
	}
}

// TestWhatTheDataCanNotGiveIsAnError: whichever query is refused, the method says so with
// the reason, and never that something isn't there. A write leaves everything as it was.
func TestWhatTheDataCanNotGiveIsAnError(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w := aWorld(t)
	dbfail.Refused(t, w.DB(), w, methods())
}

// TestAWriteThatFailsHalfWayKeepsNothing: SQLite refuses to change one of the tables that
// a method writes to, after the method has written to another. It is an error with the
// reason, and nothing of the write is there.
func TestAWriteThatFailsHalfWayKeepsNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w := aWorld(t)
	if half := dbfail.Half(t, w.DB(), w, methods()); half < 12 {
		t.Errorf("there are %d second tables, so this tests little of it", half)
	}
}
