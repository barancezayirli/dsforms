package store

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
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
	ada, omar               access.User
	session, token, tokenID string
	rule                    string
	delivery, failed, begun string // one waits, one was given up, one is under way
	client, grant           string
	code, spent             string // a code to exchange, and one that was exchanged
	refresh, rotated        string // of that grant, a refresh token to use and one that was used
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
	must(s.CreateUser("ada", "a long password"))
	must(s.CreateUser("omar", "a long password"))
	w.ada, err = s.GetUserByUsername("ada")
	must(err)
	w.omar, err = s.GetUserByUsername("omar")
	must(err)
	w.session, err = s.CreateSession(w.ada, time.Hour)
	must(err)
	_, err = s.CreateSession(w.omar, -time.Hour)
	must(err)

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

	w.token, _, err = s.CreateAPIToken(w.ada.ID, "Laptop", []string{"read"}, []string{"f1"}, 0)
	must(err)
	token, err := s.GetAPIToken(w.token)
	must(err)
	w.tokenID = token.ID
	client, err := s.CreateOAuthClient("Assistant", []string{"https://app.example/back"}, []string{"authorization_code"})
	must(err)
	w.client = client.ID
	_, err = s.CreateOAuthClient("Never used", []string{"https://other.example/back"}, []string{"authorization_code"})
	must(err)
	consent := access.AuthCode{ClientID: client.ID, UserID: w.ada.ID, RedirectURI: "https://app.example/back", CodeChallenge: "c", Resource: "r", Scopes: []string{"read"}, FormIDs: []string{"f1"}}
	w.spent, err = s.CreateAuthCode(consent)
	must(err)
	pair, err := s.ExchangeAuthCode(w.spent, func(access.AuthCode) bool { return true })
	must(err)
	w.grant, w.rotated = pair.GrantID, pair.Refresh
	pair, err = s.RefreshGrant(w.rotated, client.ID)
	must(err)
	w.refresh = pair.Refresh
	w.code, err = s.CreateAuthCode(consent)
	must(err)
	// One of everything that a sweep takes.
	for _, old := range []string{
		"INSERT INTO oauth_auth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, resource, scopes, form_ids, expires_at) SELECT 'old', client_id, user_id, redirect_uri, code_challenge, resource, scopes, form_ids, '2020-01-01 00:00:00' FROM oauth_auth_codes LIMIT 1",
		"INSERT INTO oauth_refresh_tokens (token_hash, grant_id, expires_at) VALUES ('old', '" + w.grant + "', '2020-01-01 00:00:00')",
	} {
		_, err := s.DB().Exec(old)
		must(err)
	}
	return w
}

// method is one way to ask a method for something. Its name begins with the method's.
type method struct {
	ask    func(w *world) error
	writes bool
	says   error // what it answers when all is well, nil for no error
}

// inParts sweeps four tables, each by itself: one that can't be swept doesn't keep the
// others from it.
const inParts = "CleanExpiredOAuth"

func second[T any](_ T, err error) error        { return err }
func third[T, U any](_ T, _ U, err error) error { return err }

func methods() map[string]method {
	all := access.AllForms()
	yes := func(access.AuthCode) bool { return true }
	reads := map[string]func(w *world) error{
		"SubmissionsPerDay":        func(w *world) error { return second(w.SubmissionsPerDay(7, all)) },
		"SubmissionsPerFormPerDay": func(w *world) error { return second(w.SubmissionsPerFormPerDay(7)) },
		"PerFormStats":             func(w *world) error { return second(w.PerFormStats(all)) },
		"RecentSubmissions":        func(w *world) error { return second(w.RecentSubmissions(5)) },
		"TopSpamSignals":           func(w *world) error { return second(w.TopSpamSignals(7, all)) },
		"HeldSince":                func(w *world) error { return third(w.HeldSince(7, all)) },
		"GetAPIToken":              func(w *world) error { return second(w.GetAPIToken(w.token)) },
		"ListAPITokens":            func(w *world) error { return second(w.ListAPITokens(w.ada.ID)) },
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
		"GetOAuthClient":           func(w *world) error { return second(w.GetOAuthClient(w.client)) },
		"ListOAuthGrants":          func(w *world) error { return second(w.ListOAuthGrants(w.ada.ID)) },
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
		"GetSession":               func(w *world) error { return second(w.GetSession(w.session)) },
		"ListSubmissions":          func(w *world) error { return second(w.ListSubmissions("f1")) },
		"ListSubmissionsFiltered":  func(w *world) error { return second(w.ListSubmissionsFiltered("f1", ReadAny, all, 9, 0)) },
		"CountAllSubmissions":      func(w *world) error { return second(w.CountAllSubmissions(all)) },
		"GetSubmission":            func(w *world) error { return second(w.GetSubmission("s1")) },
		"ListSubmissionsPaged":     func(w *world) error { return second(w.ListSubmissionsPaged("f1", 9, 0)) },
		"CountSubmissions":         func(w *world) error { return second(w.CountSubmissions("f1")) },
		"UnreadCount":              func(w *world) error { return second(w.UnreadCount("f1")) },
		"GetUserByUsername":        func(w *world) error { return second(w.GetUserByUsername("ada")) },
		"GetUserByID":              func(w *world) error { return second(w.GetUserByID(w.ada.ID)) },
		"ListUsers":                func(w *world) error { return second(w.ListUsers()) },
		"HasDefaultPassword":       func(w *world) error { return second(w.HasDefaultPassword(w.ada.ID)) },
		"CheckPassword":            func(w *world) error { return second(w.CheckPassword("ada", "a long password")) },
		"GetWaitlist":              func(w *world) error { return second(w.GetWaitlist("w1")) },
		"ListWaitlists":            func(w *world) error { return second(w.ListWaitlists()) },
		"CountEntries":             func(w *world) error { return second(w.CountEntries("w1")) },
		"ListEntriesPaged":         func(w *world) error { return second(w.ListEntriesPaged("w1", 9, 0)) },
		"ListEntries":              func(w *world) error { return second(w.ListEntries("w1")) },
	}
	writes := map[string]func(w *world) error{
		"CreateAPIToken": func(w *world) error { return third(w.CreateAPIToken(w.ada.ID, "Phone", []string{"read"}, nil, 0)) },
		"DeleteAPIToken": func(w *world) error { return second(w.DeleteAPIToken(w.ada.ID, w.tokenID)) },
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
		"CreateOAuthClient": func(w *world) error {
			return second(w.CreateOAuthClient("New", []string{"https://new.example/"}, []string{"authorization_code"}))
		},
		"CreateAuthCode": func(w *world) error {
			return second(w.CreateAuthCode(access.AuthCode{ClientID: w.client, UserID: w.omar.ID}))
		},
		"ExchangeAuthCode":  func(w *world) error { return second(w.ExchangeAuthCode(w.code, yes)) },
		"RefreshGrant":      func(w *world) error { return second(w.RefreshGrant(w.refresh, w.client)) },
		"RevokeOAuthGrant":  func(w *world) error { return second(w.RevokeOAuthGrant(w.ada.ID, w.grant)) },
		"CleanExpiredOAuth": func(w *world) error { return w.CleanExpiredOAuth() },
		"ClearShownHeld":    func(w *world) error { return third(w.ClearShownHeld(w.mark)) },
		"ClearHeld":         func(w *world) error { return second(w.ClearHeld(HeldFilter{Forms: all}, 3)) },
		"CreateHeldSubmission": func(w *world) error {
			return w.CreateHeldSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}", RuleID: w.rule}, 9, 6,
				[]SpamSignal{{Check: "markup", Field: "a", Match: "x", Weight: 4}, {Check: "repeat", Field: "b", Match: "y", Weight: 5}})
		},
		"RestoreSubmission":    func(w *world) error { return second(w.RestoreSubmission("h1")) },
		"MarkSpam":             func(w *world) error { return second(w.MarkSpam("s1", "ada")) },
		"MarkNotified":         func(w *world) error { return w.MarkNotified("h1") },
		"DeleteHeld":           func(w *world) error { return second(w.DeleteHeld([]string{"h0", "h1"}, all)) },
		"PurgeHeldOlderThan":   func(w *world) error { return second(w.PurgeHeldOlderThan(time.Now())) },
		"CreateSession":        func(w *world) error { return second(w.CreateSession(w.ada, time.Hour)) },
		"DeleteSession":        func(w *world) error { return w.DeleteSession(w.session) },
		"CleanExpiredSessions": func(w *world) error { return w.CleanExpiredSessions() },
		"CreateSubmission": func(w *world) error {
			return w.CreateSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}", RuleID: w.rule})
		},
		"MarkRead":          func(w *world) error { return w.MarkRead("s1") },
		"MarkUnread":        func(w *world) error { return w.MarkUnread("s0") },
		"MarkAllRead":       func(w *world) error { return w.MarkAllRead("f1") },
		"DeleteSubmission":  func(w *world) error { return w.DeleteSubmission("s1") },
		"DeleteSubmissions": func(w *world) error { return second(w.DeleteSubmissions("f1", []string{"s0", "s1"})) },
		"CreateUser":        func(w *world) error { return w.CreateUser("eve", "a long password") },
		"UpdatePassword":    func(w *world) error { return w.UpdatePassword(w.ada.ID, "another password") },
		"ChangePassword":    func(w *world) error { return second(w.ChangePassword(w.ada, "another password")) },
		"DeleteUser":        func(w *world) error { return w.DeleteUser(w.ada.ID) },
		"CreateWaitlist":    func(w *world) error { return w.CreateWaitlist(Waitlist{ID: "w2", Name: "New"}) },
		"UpdateWaitlist":    func(w *world) error { return w.UpdateWaitlist(Waitlist{ID: "w1", Name: "Renamed"}) },
		"DeleteWaitlist":    func(w *world) error { return w.DeleteWaitlist("w1") },
		"CreateEntry": func(w *world) error {
			return third(w.CreateEntry(WaitlistEntry{ID: "new", WaitlistID: "w1", Email: "new@example.com"}))
		},
		"DeleteEntry": func(w *world) error { return w.DeleteEntry("w1", "chen") },
	}
	out := map[string]method{
		// Asked again: there is nothing to do, or something was seen before.
		"RestoreSubmission, of one that is not held": {func(w *world) error { return second(w.RestoreSubmission("s1")) }, true, ErrNotFound},
		"RestoreSubmission, of one that is gone":     {func(w *world) error { return second(w.RestoreSubmission("gone")) }, true, ErrSubmissionGone},
		"MarkSpam, of one that is held":              {func(w *world) error { return second(w.MarkSpam("h1", "ada")) }, true, ErrNotFound},
		"ExchangeAuthCode, seen before":              {func(w *world) error { return second(w.ExchangeAuthCode(w.spent, yes)) }, true, access.ErrCodeReused},
		"RefreshGrant, seen before":                  {func(w *world) error { return second(w.RefreshGrant(w.rotated, w.client)) }, true, access.ErrRefreshReused},
		"ExchangeAuthCode, not accepted": {func(w *world) error {
			return second(w.ExchangeAuthCode(w.code, func(access.AuthCode) bool { return false }))
		}, true, access.ErrCodeRejected},
		// Room for one, so that the client that was never used goes.
		"MakeRoomForOAuthClient": {func(w *world) error { return second(w.MakeRoomForOAuthClient(1)) }, true, nil},
	}
	for name, ask := range reads {
		out[name] = method{ask: ask}
	}
	for name, ask := range writes {
		out[name] = method{ask: ask, writes: true}
	}
	return out
}

// TestEveryMethodOfTheStoreIsAskedWhatItSaysInTrouble holds the list above to be whole.
func TestEveryMethodOfTheStoreIsAskedWhatItSaysInTrouble(t *testing.T) { // T15-AC2
	t.Parallel()
	elsewhere := map[string]string{
		"Close": "ends it", "DB": "gives the handle", "TouchAPITokenLater": "says nothing; lastuse_test.go",
		"BringUpToDate": "another file; internal/backup", "Usable": "another file; internal/backup", "CopyFrom": "another file; internal/backup",
	}
	asked := map[string]bool{}
	for name := range methods() {
		name, _, _ = strings.Cut(name, ",")
		asked[name] = true
	}
	of := reflect.TypeFor[*Store]()
	for i := range of.NumMethod() {
		name := of.Method(i).Name
		if asked[name] == (elsewhere[name] != "") {
			t.Errorf("T15-AC2 %s is asked: %v, and elsewhere: %q; want one of the two", name, asked[name], elsewhere[name])
		}
		delete(asked, name)
	}
	if len(asked) > 0 {
		t.Errorf("the store has no %v", slices.Sorted(maps.Keys(asked)))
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
	kept := dbfail.Keep(t, w.DB())
	q := dbfail.Watch(t, w.DB())
	all := methods()
	for _, name := range slices.Sorted(maps.Keys(all)) {
		m := all[name]
		var err error
		q.Each(t, func() { err = m.ask(w) }, func(refused string) {
			q.Unwatched(func() {
				if err == nil || !strings.Contains(err.Error(), dbfail.Word) || errors.Is(err, ErrNotFound) {
					t.Errorf("T15-AC2 %s, %s, answers %v; want an error with the reason", name, refused, err)
				}
				changed := kept.Changed()
				if name != inParts && changed != "" {
					t.Errorf("T15-AC2 %s, %s, changes this:\n%s", name, refused, changed)
				}
				if name == inParts && changed == "" && !strings.Contains(refused, "all after") {
					t.Errorf("T15-AC2 %s, %s, does none of the rest", name, refused)
				}
				kept.Back()
			})
		})
		q.Unwatched(func() {
			changed := kept.Changed()
			if !errors.Is(err, m.says) || m.says == nil && err != nil {
				t.Errorf("%s answers %v when all is well, want %v: this tests something else", name, err, m.says)
			}
			if !m.writes && changed != "" || m.writes && m.says == nil && changed == "" {
				t.Errorf("%s changes this when all is well, so it is on the wrong list, or asked for nothing:\n%s", name, changed)
			}
			kept.Back()
		})
	}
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
	kept := dbfail.Keep(t, w.DB())
	do := func(query string) {
		t.Helper()
		if _, err := w.DB().Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	all, half := methods(), 0
	delete(all, inParts)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		m := all[name]
		if !m.writes {
			continue
		}
		_ = m.ask(w)
		whole := tablesOf(kept.Changed())
		kept.Back()
		half += max(0, len(whole)-1)
		for _, table := range whole {
			for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
				do("CREATE TRIGGER zz_" + op + " BEFORE " + op + " ON " + table + " BEGIN SELECT RAISE(ABORT, 'zz-half'); END")
			}
			err := m.ask(w)
			do("DROP TRIGGER zz_INSERT; DROP TRIGGER zz_UPDATE; DROP TRIGGER zz_DELETE")
			if err == nil || !strings.Contains(err.Error(), "zz-half") {
				t.Errorf("T15-AC2 %s, with no change of %s, answers %v; want an error with the reason", name, table, err)
			}
			if changed := kept.Changed(); changed != "" {
				t.Errorf("T15-AC2 %s, with no change of %s, answers %v and keeps this:\n%s", name, table, err, changed)
			}
			kept.Back()
		}
	}
	if half < 15 {
		t.Errorf("there are %d second tables, so this tests little of it", half)
	}
}

// tablesOf is where rows are new or gone.
func tablesOf(changed string) []string {
	in := map[string]bool{}
	for line := range strings.Lines(changed) {
		table, _, _ := strings.Cut(line[2:], " ")
		in[table] = true
	}
	return slices.Sorted(maps.Keys(in))
}
