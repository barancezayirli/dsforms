package handler

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// What an owner is told after an action in the quarantine is what became of the
// messages, also when somebody else was there first.
func TestTheQuarantineSaysWhatBecameOfEachMessage(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t) // h1, h2 and h3 are held in f2
	kept := dbfail.Keep(t, in.s.DB())
	mark, err := in.s.NewestHeld()
	if err != nil {
		t.Fatal(err)
	}
	shown := func(n int) url.Values {
		return url.Values{"shown": {itoa(n)}, "newest_since": {mark.Since}, "newest_id": {mark.ID}}
	}
	arrives := func(ids ...string) func() {
		return func() {
			for i, id := range ids {
				at := time.Now().UTC().Add(time.Duration(i+1) * time.Hour) // after all the others, for sure
				if _, err := in.s.TakeHeldSubmission(store.Submission{ID: id, FormID: "f2", RawData: `{}`, CreatedAt: at}, 9, 6, nil, store.NoLimit()); err != nil {
					t.Fatal(err)
				}
				if _, err := in.s.DB().Exec("UPDATE submissions SET held_at = ? WHERE id = ?", at.Format(time.DateTime), id); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	restored := func(ids ...string) func() {
		return func() {
			for _, id := range ids {
				if _, err := in.s.ReleaseHeld([]string{id}, store.NoLimit()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	picked := func(do string, ids ...string) url.Values { return url.Values{"do": {do}, "ids": ids} }
	for _, tt := range []struct {
		name   string
		first  func()
		path   string
		sent   url.Values
		kind   string
		told   []string // all of these words
		held   string   // what is held after it
		opened string   // the message that stays open, or ""
	}{
		{"one given back", nil, "h1/restore", nil, "success", []string{"Restored to Orders"}, "h2 h3", ""},
		{"one that somebody gave back", restored("h1"), "h1/restore", nil, "success", []string{"Already restored"}, "h2 h3", ""},
		{"one that is gone", nil, "never/restore", nil, "error", []string{"no longer exists"}, "h1 h2 h3", ""},
		{"none ticked", nil, "picked", picked("delete"), "error", nil, "h1 h2 h3", ""},
		{"no such action", nil, "picked", picked("sell", "h1"), "", nil, "h1 h2 h3", ""},
		{"one ticked, given back", nil, "picked", picked("restore", "h1"), "success", []string{"1 submission is back", "unread"}, "h2 h3", ""},
		{"two ticked, given back", nil, "picked", picked("restore", "h1", "h3"), "success", []string{"2 submissions are back", "unread"}, "h2", ""},
		{"two ticked, one of them was back", restored("h1"), "picked", picked("restore", "h1", "h3"), "success", []string{"1 submission is back"}, "h2", ""},
		{"one ticked that was back", restored("h1"), "picked", picked("restore", "h1"), "error", []string{"That submission is no longer held"}, "h2 h3", ""},
		{"two ticked that were back", restored("h1", "h2"), "picked", picked("restore", "h1", "h2"), "error", []string{"Those submissions are no longer held"}, "h3", ""},
		{"two ticked, deleted", nil, "picked", picked("delete", "h1", "h2"), "success", []string{"2 submissions deleted"}, "h3", ""},
		{"two ticked to delete, one was back", restored("h1"), "picked", picked("delete", "h1", "h2"), "success", []string{"1 submission deleted"}, "h3", ""},
		{"one deleted that was back", restored("h1"), "delete", url.Values{"ids": {"h1"}}, "error", []string{"no longer held"}, "h2 h3", ""},
		{"nothing to delete", nil, "delete", nil, "", nil, "h1 h2 h3", ""},
		{"emptied", nil, "empty", shown(3), "success", []string{"3 submissions deleted"}, "", ""},
		{"emptied while one arrived", arrives("n1"), "empty", shown(3), "success", []string{"3 submissions deleted", " 1 that arrived"}, "n1", ""},
		{"emptied while two arrived", arrives("n1", "n2"), "empty", shown(3), "success", []string{"3 submissions deleted", " 2 that arrived"}, "n1 n2", ""},
		{"emptied by a page that showed fewer", nil, "empty", shown(2), "error", []string{"3 submissions", "nothing was deleted"}, "h1 h2 h3", ""},
	} {
		kept.Back()
		if tt.first != nil {
			tt.first()
		}
		a := in.post("/admin/quarantine/"+tt.path, tt.sent)
		if a.code != 303 || !strings.HasPrefix(a.to, "/admin/quarantine") {
			t.Errorf("T15-AC2 %s: %d to %q, want the quarantine", tt.name, a.code, a.to)
		}
		if a.kind != tt.kind || (a.told == "") != (tt.kind == "") {
			t.Errorf("T15-AC2 %s: told %q %q, want a %q", tt.name, a.kind, a.told, tt.kind)
		}
		for _, words := range tt.told {
			if !strings.Contains(a.told, words) {
				t.Errorf("T15-AC2 %s: told %q, want %q in it", tt.name, a.told, words)
			}
		}
		if got := in.heldNow(); got != tt.held {
			t.Errorf("T15-AC2 %s: held are %q, want %q", tt.name, got, tt.held)
		}
	}
	// A form that does not say what its page showed empties nothing.
	kept.Back()
	for _, sent := range []url.Values{nil, {"shown": {"3"}}, {"shown": {"-1"}, "newest_since": {mark.Since}, "newest_id": {mark.ID}},
		{"shown": {"all"}, "newest_since": {mark.Since}, "newest_id": {mark.ID}}, {"shown": {"3"}, "newest_id": {mark.ID}}} {
		if a := in.post("/admin/quarantine/empty", sent); a.code != 400 || in.heldNow() != "h1 h2 h3" {
			t.Errorf("T15-AC2 emptied by %v: %d, and held are %q, want 400 and all of them", sent, a.code, in.heldNow())
		}
	}
}

// heldNow is what is held, by name.
func (in *inside) heldNow() string {
	in.t.Helper()
	subs, err := in.s.HeldSubmissions(access.AllForms(), 100, 0)
	if err != nil {
		in.t.Fatal(err)
	}
	var out []string
	for _, sub := range subs {
		out = append(out, sub.ID)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// A long list is deleted in pieces. When a later one fails, the first are gone,
// and saying that nothing was deleted would be false.
func TestADeletionThatStopsHalfwaySaysHowFarItCame(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	const all = 501
	if _, err := in.s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?)
		INSERT INTO submissions (id, form_id, data, ip, is_held, held_at) SELECT 'h' || n, 'f', '{}', '', 1, datetime('now') FROM i`, all); err != nil {
		t.Fatal(err)
	}
	sent := url.Values{"do": {"delete"}}
	for i := range all {
		sent.Add("ids", fmt.Sprint("h", i+1))
	}
	q := dbfail.Watch(t, in.s.DB())
	var a answered
	if n := q.During(func(n int) bool { return n == 2 }, func() { a = in.post("/admin/quarantine/picked", sent) }); n != 2 {
		t.Fatalf("%d queries, want one for each piece", n)
	}
	left, err := in.s.HeldCount()
	if err != nil {
		t.Fatal(err)
	}
	if left == 0 || left == all {
		t.Fatalf("%d of %d are left: it did not stop halfway", left, all)
	}
	if a.kind != "error" || !strings.Contains(a.told, fmt.Sprint(all-left, " submissions deleted")) || !strings.Contains(a.told, "still held") {
		t.Errorf("T15-AC2 told %q %q, want that %d are gone and the rest are held", a.kind, a.told, all-left)
	}
}

// What was held back with a message goes out when it is given back, once, and the
// owner is told that it is on its way.
func TestWhatWasHeldBackIsSentWhenAMessageIsGivenBack(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	chat := newMockWebhookSender()
	in.quarantine.Webhook = chat
	in.fill()
	for _, id := range []string{"c1", "c2", "c3"} { // for f1, which has a chat address
		if _, err := in.s.TakeHeldSubmission(store.Submission{ID: id, FormID: "f1", RawData: `{"message":"` + id + `"}`}, 9, 6, nil, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	// This one was in the inbox, and the chat had it, before an agent marked it.
	if _, err := in.s.TakeSubmission(store.Submission{ID: "told", FormID: "f1", RawData: `{"message":"hello"}`}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.DB().Exec("UPDATE runs SET state = 'done' WHERE submission_id = 'told'"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.s.HoldByHand("told", "an agent", store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		path string
		sent url.Values
		told string
		ids  []string
	}{
		{"/admin/quarantine/c1/restore", nil, "on its way", []string{"c1"}},
		{"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"c2", "h1"}}, "on their way", []string{"c2"}},
		{"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"c3"}}, "on its way", []string{"c3"}},
		{"/admin/quarantine/c1/restore", nil, "Already restored", nil},
		{"/admin/quarantine/told/restore", nil, "Restored to Contact as unread.", nil},
		{"/admin/quarantine/h2/restore", nil, "Restored to Orders as unread.", nil}, // f2 has no chat address
	} {
		had := chat.callCount()
		a := in.post(tt.path, tt.sent)
		if a.kind != "success" || !strings.Contains(a.told, tt.told) || tt.ids == nil && strings.Contains(a.told, "way") {
			t.Errorf("T15-AC2 %s %v: told %q %q, want %q", tt.path, tt.sent["ids"], a.kind, a.told, tt.told)
		}
		for range tt.ids {
			select {
			case <-chat.ch:
			case <-time.After(20 * time.Second):
				t.Fatalf("T15-AC2 %s: %d messages were sent to the chat, waited for %v", tt.path, chat.callCount()-had, tt.ids)
			}
		}
		chat.mu.Lock()
		var got []string
		for _, c := range chat.calls[had:] {
			got = append(got, c.Sub.ID)
		}
		chat.mu.Unlock()
		if !slices.Equal(got, tt.ids) {
			t.Errorf("T15-AC2 %s: sent to the chat are %q, want %q", tt.path, got, tt.ids)
		}
	}
}

// The page opens the message its address names, on whatever page of the list it is,
// and says when it is no longer held. It never opens another in its place.
func TestTheQuarantineOpensTheMessageThatIsAskedFor(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	const all = 26 // one more than a page
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	for i := range all {
		id := fmt.Sprintf("m%02d", i+1) // the newest is m01
		when := at.Add(-time.Duration(i) * time.Hour)
		if _, err := in.s.TakeHeldSubmission(store.Submission{ID: id, FormID: "f", RawData: `{"message":"text of ` + id + `"}`, CreatedAt: when}, 9, 6,
			[]store.SpamSignal{{Check: "markup", Field: "message", Match: "x", Weight: 5}, {Check: "markup", Field: "name", Match: "y", Weight: 4}}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		if _, err := in.s.DB().Exec("UPDATE submissions SET held_at = ? WHERE id = ?", when.Format(time.DateTime), id); err != nil {
			t.Fatal(err)
		}
	}
	// The list has each message's text once, and the open one has it once more.
	open := func(a answered) (out []string) {
		for i := range all {
			if id := fmt.Sprintf("m%02d", i+1); strings.Contains(a.body, "/admin/quarantine/"+id+"/restore") {
				out = append(out, id)
			}
		}
		return out
	}
	for _, tt := range []struct {
		address string
		open    string
		gone    bool
		next    string // the message that takes the focus when the open one leaves
	}{
		{"", "m01", false, "m02"},
		{"?sel=m03", "m03", false, "m04"},
		{"?sel=m25", "m25", false, "m24"},
		{"?sel=m26", "m26", false, ""}, // it is on the other page
		{"?page=2", "m26", false, "m25"},
		{"?page=2&sel=m26", "m26", false, "m25"},
		{"?from=2&sel=m26", "m26", false, "m25"},
		{"?focus=m05", "m05", false, "m06"},
		{"?focus=never", "m01", false, "m02"},
		{"?sel=never", "", true, ""},
	} {
		a := in.get("/admin/quarantine" + tt.address)
		if got := strings.Join(open(a), " "); a.code != 200 || got != tt.open {
			t.Errorf("T15-AC2 %q: %d, open is %q, want %q", tt.address, a.code, got, tt.open)
		}
		if gone := strings.Contains(a.words, "no longer held") || strings.Contains(a.words, "no longer in quarantine"); gone != tt.gone {
			t.Errorf("T15-AC2 %q: it says that the message is gone: %v, want %v", tt.address, gone, tt.gone)
		}
		if tt.next != "" && !strings.Contains(a.body, `name="focus" value="`+tt.next+`"`) {
			t.Errorf("T15-AC2 %q: when the message leaves, the focus does not go to %s", tt.address, tt.next)
		}
	}
	// With nothing held any more, the last one is said to be gone too.
	exec(t, in.s, "DELETE FROM submissions")
	if a := in.get("/admin/quarantine?sel=m01"); a.code != 200 || !strings.Contains(a.words, "no longer held") {
		t.Errorf("T15-AC2 a message that is gone, with nothing held: %d %s", a.code, a.words)
	}
	// One check that fired twice is one reason.
	if row := (heldRow{Signals: []store.SpamSignal{{Check: screen.Check("markup")}, {Check: screen.Check("markup")}}}); len(row.Rules()) != 1 {
		t.Errorf("T15-AC2 a reason stands %d times in the list, want once: %q", len(row.Rules()), row.Rules())
	}
	// The question before all are deleted has the right number.
	for n, want := range map[int]string{1: "Delete 1 held submission?", 2: "Delete all 2 held submissions?"} {
		if got := (quarantineData{HeldTotal: n}).EmptyQuestion(); !strings.HasPrefix(got, want) {
			t.Errorf("T15-AC2 with %d held it asks %q, want %q", n, got, want)
		}
	}
}

// Reporting a mistake of the filter leaves a line in the log that helps to tune it,
// without anything a visitor typed.
func TestAReportedMistakeIsLoggedWithoutWhatWasTyped(t *testing.T) { // T15-AC2
	in, _ := newFilled(t) // the log is the whole program's: not in parallel
	log := ownprocess.LogOf(t)
	a := in.post("/admin/quarantine/h1/report", nil)
	logged := log.String()
	for _, want := range []string{"FALSE POSITIVE", "h1", "f2", "score 9", "threshold 6", "[markup]"} {
		if !strings.Contains(logged, want) {
			t.Errorf("T15-AC2 the log has no %q: %s", want, logged)
		}
	}
	if strings.Contains(logged, "Held h1") || strings.Contains(logged, "buy") {
		t.Errorf("T15-AC2 the log has what was typed: %s", logged)
	}
	if a.kind != "success" || in.heldNow() != "h1 h2 h3" {
		t.Errorf("T15-AC2 told %q %q, and held are %q, want a success and all of them", a.kind, a.told, in.heldNow())
	}
	for _, id := range []string{"s1", "never"} { // in the inbox, and nowhere
		if a := in.do(httptest.NewRequest("POST", "/admin/quarantine/"+id+"/report", nil)); a.code != 404 {
			t.Errorf("T15-AC2 %s, which is not held, is reported: %d, want 404", id, a.code)
		}
	}
}
