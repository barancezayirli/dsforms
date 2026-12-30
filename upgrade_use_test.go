package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestVisitorsAreAnsweredAsBefore sends to the old addresses what visitors sent to
// 1.3.0 on the same data: each gets the answer it got then, and leaves the same in
// the same form or waitlist, held for the same reasons. Only what a browser shows of
// a refusal is another: a page.
func TestVisitorsAreAnsweredAsBefore(t *testing.T) { // GRD-AC4, GRD-R4, GRD-AC3
	t.Parallel()
	blocked := map[string]string{last: "rude.person@example.com", image: "blocked@example.com"}
	posts := map[string]int{last: 31, image: 13}
	eachOld(t, func(t *testing.T, version string, old *oldInstall, _, after string) {
		r, _ := serve(t, after)
		visitor, db := newVisitor(t, r), openRead(t, after)
		stored := func() map[string]support.Stored {
			t.Helper()
			all, err := support.Everything(db)
			if err != nil {
				t.Fatal(err)
			}
			return all
		}
		if len(old.Posts) != posts[version] {
			t.Fatalf("%d posts to compare, want %d", len(old.Posts), posts[version])
		}
		before := stored()
		for _, was := range old.Posts {
			req, err := was.Request(oldAddress)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := through(visitor.r)(req)
			if err != nil {
				t.Fatal(err)
			}
			now := was
			now.Status, now.Location, now.Type, now.Answer = resp.StatusCode, resp.Header.Get("Location"), resp.Header.Get("Content-Type"), bodyOf(t, resp)
			after := stored()
			now.Stored = []support.Stored{}
			for _, id := range slices.Sorted(maps.Keys(after)) {
				if _, known := before[id]; !known {
					now.Stored = append(now.Stored, after[id])
				}
			}
			before = after
			if was.What == "a form that sends files" {
				// The old version read nothing of it (GRD-D25).
				was.Status, was.Location, was.Type, was.Answer = http.StatusFound, "/success", "", ""
				was.Stored = []support.Stored{{In: strings.TrimPrefix(was.To, "/f/"), IP: was.IP, Threshold: 7,
					Fields: map[string]string{"message": "with a file", "cv": "cv.pdf (file not kept)"}}}
			}
			if was.Location == "/success" && strings.HasPrefix(was.To, "/f/") {
				// Each form has a page of thanks of its own now (ACT-AC41).
				was.Location = was.To + "/thanks"
			}
			if len(was.Stored) == 1 && was.Stored[0].Fields["message"] == "from a script" {
				// "script" gave 3 points as random letters then, and is a word now (GRD-D29).
				was.Stored = slices.Clone(was.Stored)
				was.Stored[0].Score -= 3
			}
			if was.What == "more than one value for a field" {
				// The first alone was kept then, and all are now (TAG-R14).
				was.Stored = slices.Clone(was.Stored)
				was.Stored[0].Fields = map[string]string{"message": "first, second"}
			}
			if was.Status >= 400 && was.Accept != "application/json" {
				// A few bare words then, a page that a browser can show now (T14-4). What each
				// says is in visitor_pages_test.go.
				if now.Type != "text/html; charset=utf-8" || !strings.Contains(now.Answer, "not sent") {
					t.Errorf("GRD-AC4 %s: refused with %q %.200q, want the page that says so", was.What, now.Type, now.Answer)
				}
				now.Type, now.Answer = was.Type, was.Answer
			}
			if !reflect.DeepEqual(now, was) {
				t.Errorf("GRD-AC4 %s:\n got %+v\nwant %+v", was.What, now, was)
			}
		}

		// Once in the old version, once here.
		if got := value(t, openRead(t, after), "SELECT hits FROM filter_rules WHERE value = ?", blocked[version]); got != "2" {
			t.Errorf("GRD-AC3 the rule that blocks a sender counts %s messages, want 2", got)
		}
	})
}

// TestNoOldMessageIsToldAnew: an old version kept of a message whether its email went, and
// nothing of the chat. Whoever marks one as spam and gives it back sends nothing about one
// that was told of, and tells once, each way, of one that was not, however often that is done.
func TestNoOldMessageIsToldAnew(t *testing.T) { // GRD-R3, GRD-AC23, ORG-AC20, TAG-AC18, TAG-R13
	t.Parallel()
	eachOld(t, func(t *testing.T, _ string, _ *oldInstall, before, after string) {
		mails, chats, work := make(mailbox, 500), make(mailbox, 500), new(underway.Work)
		r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: after, BaseURL: oldAddress}, mailer: mails, webhook: chats, work: work})
		// By now every form tells both ways, so that none is quiet for want of an address.
		if _, err := s.DB().Exec(support.EmailTo("", "owner@example.com") + "; " + support.ChatTo("", "slack", "https://hooks.example.com/x")); err != nil {
			t.Fatal(err)
		}
		var ids, untold []string
		states := map[string]int{}
		if err := support.Each(s.DB(), "SELECT id, is_held, notified FROM submissions", func(row []string) error {
			ids = append(ids, row[0])
			if row[2] == "0" {
				untold = append(untold, row[0])
			}
			states["held "+row[1]+", told "+row[2]]++
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if states["held 0, told 1"] == 0 || states["held 1, told 0"] == 0 {
			t.Fatalf("the old messages are %v, want some that were told of and some that are held", states)
		}
		slices.Sort(untold)
		// Nor by a tag, whether a step for it is there or not (TAG-R13, E4 of phase 5). The newest message came
		// just now, and a step that is made in the same second counts as there: this one is made after it.
		newest, err := time.Parse(time.DateTime, value(t, s.DB(), "SELECT datetime(max(created_at)) FROM submissions"))
		if err != nil {
			t.Fatal(err)
		}
		for n, form := range formsBefore(t, openRead(t, before)) {
			if n%2 == 0 {
				if _, err := s.AddStep(store.Step{FormID: form.id, Kind: store.StepWebhook, On: true, Target: "https://hooks.example.com/zz-lead", OnlyTag: "Lead", AddedAt: newest.Add(time.Second)}); err != nil {
					t.Fatal(err)
				}
			}
		}
		owner := as(t, r, s, "admin")
		told := map[string][]string{}
		for range 3 {
			for _, id := range ids {
				if value(t, s.DB(), "SELECT is_held FROM submissions WHERE id = ?", id) == "0" {
					if _, err := s.HoldByHand(id, "admin", store.NoLimit()); err != nil {
						t.Fatal(err)
					}
				}
			}
			must(t, owner.post("/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": ids}), http.StatusSeeOther)
			if held := value(t, s.DB(), "SELECT count(*) FROM submissions WHERE is_held <> 0"); held != "0" {
				t.Fatalf("%s of %d are still held", held, len(ids))
			}
			for _, id := range ids {
				hasTags(t, s, id, "Lead")
			}
			ctx, done := context.WithTimeout(context.Background(), support.Hangs)
			left := work.Wait(ctx)
			done()
			if len(left) > 0 {
				t.Fatalf("after %v these are under way: %v", support.Hangs, left)
			}
			for way, box := range map[string]mailbox{"email": mails, "chat": chats} {
				for len(box) > 0 {
					told[way] = append(told[way], <-box)
				}
				slices.Sort(told[way])
				if !slices.Equal(told[way], untold) {
					t.Errorf("GRD-R3 %s, of messages that are %v: told of were\n%q\nwant each of these once\n%q", way, states, told[way], untold)
				}
			}
		}
	})
}

// Said by hand, so that the rule does not rest on the recording alone.
func TestAnOldAddressStillTakesMessages(t *testing.T) { // GRD-AC4, GRD-R4, GRD-AC3
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	db := openRead(t, after)
	last := func(table string) string {
		t.Helper()
		return value(t, db, "SELECT id FROM "+table+" ORDER BY rowid DESC LIMIT 1")
	}
	send := func(to, ip, accept string, body url.Values) *http.Response {
		t.Helper()
		req, err := support.Post{To: to, IP: ip, Accept: accept, ContentType: "application/x-www-form-urlencoded", Body: body.Encode()}.Request(oldAddress)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := through(r)(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := send("/f/"+old.ID["careers"], "192.0.2.210", "text/html", url.Values{"message": {"I apply again"}})
	if to := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || to != "https://www.example.com/danke?von=formular&x=1#oben" {
		t.Errorf("GRD-AC4 a browser is sent with %d to %q, want where the form says", resp.StatusCode, to)
	}
	if got, err := s.GetSubmission(last("submissions")); err != nil || got.FormID != old.ID["careers"] || got.Data["message"] != "I apply again" || got.IsHeld {
		t.Errorf("GRD-AC4 the message is stored as %+v, %v", got, err)
	}

	resp = send("/f/"+old.ID["contact"], "192.0.2.211", "application/json", url.Values{"message": {"from a script"}})
	if body := bodyOf(t, resp); resp.StatusCode != http.StatusOK || strings.TrimSpace(body) != `{"success":true}` {
		t.Errorf("GRD-AC4 a program is answered %d %q", resp.StatusCode, body)
	}

	resp = send("/f/"+old.ID["contact"], "192.0.2.212", "text/html", url.Values{"email": {"rude.person@example.com"}, "message": {"let me in"}})
	if to := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || to != "/f/"+old.ID["contact"]+"/thanks" {
		t.Errorf("GRD-AC3 a blocked sender is told %d %q, want what everybody is told", resp.StatusCode, to)
	}
	held, err := s.GetHeldSubmission(last("submissions"))
	if err != nil {
		t.Fatalf("GRD-AC3 a sender blocked in 1.3.0 was not held: %v", err)
	}
	why, err := s.SubmissionSignals(held.ID)
	if err != nil || len(why) != 1 || why[0].Check != "rule" || why[0].Match != "rude.person@example.com" {
		t.Errorf("GRD-AC3 it is held for %+v, %v, want the rule of 1.3.0 alone", why, err)
	}

	resp = send("/w/"+old.ID["launch"], "192.0.2.213", "text/html", url.Values{"email": {"late@example.com"}, "name": {"Late"}})
	if to := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || to != "https://www.example.com/launch?joined=yes&position=7" {
		t.Errorf("GRD-R4 a signup is sent with %d to %q, want the page of its waitlist, as the seventh", resp.StatusCode, to)
	}
	if got := value(t, db, "SELECT waitlist_id || ' ' || email FROM waitlist_entries WHERE id = ?", last("waitlist_entries")); got != old.ID["launch"]+" late@example.com" {
		t.Errorf("GRD-R4 the signup is stored as %q", got)
	}
}

// TestHostileTextIsShownAsText: what was stored by 1.3.0 and what comes now, on
// every page that shows it.
func TestHostileTextIsShownAsText(t *testing.T) { // GRD-AC4
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	owner := as(t, r, s, "admin")
	req, err := support.Post{To: "/f/" + old.ID["contact"], IP: "192.0.2.220", ContentType: "application/x-www-form-urlencoded", Body: url.Values{
		`<script>alert("name")</script>`: {`<img src=x onerror=alert('value')>`}, "name": {"{{.Secret}}"}, "message": {`"><svg onload=alert(1)>`}}.Encode()}.Request(oldAddress)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := through(r)(req); err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("GRD-AC4 it is answered %+v, %v", resp, err)
	}
	now := value(t, openRead(t, after), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
	contact := "/admin/forms/" + old.ID["contact"]
	for _, tc := range []struct {
		path  string
		shows []string
	}{
		{contact + "/submissions/" + old.ID["hostile message"], []string{`<script>alert("name")</script>`, `<img src=x onerror=alert('value')>`, "{{.Secret}}", "=1+1"}},
		{contact + "/submissions/" + now, []string{`<script>alert("name")</script>`, `<img src=x onerror=alert('value')>`, "{{.Secret}}", `"><svg onload=alert(1)>`}},
		{contact, []string{"{{.Secret}}"}},
		{"/admin/quarantine?sel=" + old.ID["held, markup in it"], []string{`<b onmouseover="alert(1)">field</b>`}},
	} {
		page := must(t, owner.get(tc.path), http.StatusOK)
		for _, want := range tc.shows {
			if !strings.Contains(page.words, want) {
				t.Errorf("GRD-AC4 %s does not show %q as text", tc.path, want)
			}
		}
		for _, el := range page.elements {
			if strings.Contains(el.text, "alert(") || el.has("onerror") || el.has("onload") || el.has("onmouseover") || el.name == "a" && strings.Contains(el.attr("href"), "y.example.com") {
				t.Errorf("GRD-AC4 %s has what a visitor typed as an element: %+v", tc.path, el)
			}
		}
	}
}

// messagesOf are the messages an agent gets from one form, by id.
func messagesOf(t *testing.T, do func(*http.Request) (*http.Response, error), token, form string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, m := range ask(t, do, token, "list_submissions", map[string]any{"form_id": form, "status": "all", "limit": 100})["submissions"].([]any) {
		out[m.(map[string]any)["id"].(string)] = true
	}
	return out
}

// reach are the forms a token is told of, by the name the tests have for them.
func (old *oldInstall) reach(t *testing.T, do func(*http.Request) (*http.Response, error), token string) []string {
	t.Helper()
	var out []string
	for _, f := range ask(t, do, token, "list_forms", nil)["forms"].([]any) {
		id := f.(map[string]any)["id"]
		name := fmt.Sprint(id)
		for called, known := range old.ID {
			if known == id {
				name = called
			}
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// refusesTool fails unless a token that is known is not allowed to do this.
func refusesTool(t *testing.T, do func(*http.Request) (*http.Response, error), token, tool string, args map[string]any) {
	t.Helper()
	status, answer, err := support.Ask(do, oldAddress, token, tool, args)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || answer["refused"] == nil {
		t.Errorf("%s %v: answered %d %v, want a refusal", tool, args, status, answer)
	}
}

// TestAnOpenSessionOfTheOldFileGoesOn, for as long as it was to last. 1.3.0 kept the
// SHA-256 of what a browser holds, in hex; what that was for the sessions of the old file
// nobody wrote down, so the test puts in its own. The browser holds it under the name of
// today: that the old name signs nobody in was decided (GRD-D5).
func TestAnOpenSessionOfTheOldFileGoesOn(t *testing.T) { // ORG-AC29, GRD-R4
	t.Parallel()
	_, before, _ := upgraded(t)
	db := openOld(t, before)
	for browser, until := range map[string]string{"open": "+1 hour", "over": "-1 hour"} {
		if _, err := db.Exec("INSERT INTO sessions (token_hash, user_id, expires_at) SELECT ?, id, datetime('now', ?) FROM users WHERE username = 'jonas'",
			fmt.Sprintf("%x", sha256.Sum256([]byte(browser))), until); err != nil {
			t.Fatal(err)
		}
	}
	inOneFile(t, db)
	r, _ := serve(t, before)
	for browser, in := range map[string]bool{"open": true, "over": false, "made up": false} {
		v := newVisitor(t, r)
		v.hold(auth.CookieName, browser)
		page := v.get("/admin/account")
		if in && (page.status != http.StatusOK || !strings.Contains(page.words, "jonas")) {
			t.Errorf("ORG-AC29 with a session of the old file the account page answers %d, to %q: %.300s", page.status, page.to, page.words)
		}
		if !in && (page.status != http.StatusFound || !strings.HasPrefix(page.to, "/admin/login")) {
			t.Errorf("ORG-AC29 with a session that is %s the account page answers %d, to %q; want the sign-in", browser, page.status, page.to)
		}
	}
}

func TestOldTokensDoWhatTheyDid(t *testing.T) { // GRD-AC5, GRD-R4
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	do := through(r)
	everyForm := []string{"careers", "contact", "first form", "orders", "quiet"}

	// Reading reaches from before to after the upgrade, and no further than reading.
	if _, err := s.TakeSubmission(store.Submission{ID: "after-the-upgrade", FormID: old.ID["careers"], RawData: `{"message":"new"}`}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	if got := messagesOf(t, do, old.Token["reads"], old.ID["careers"]); !got["after-the-upgrade"] || !got[old.ID["careers message"]] || len(got) != 3 {
		t.Errorf("GRD-AC5 a token that may read gets %v, want the two old messages and the new one", got)
	}
	if got := old.reach(t, do, old.Token["reads"]); !slices.Equal(got, everyForm) {
		t.Errorf("GRD-AC5 a token for every form reaches %q", got)
	}
	message := map[string]any{"submission_id": old.ID["careers message"]}
	refusesTool(t, do, old.Token["reads"], "mark_read", message)
	refusesTool(t, do, old.Token["reads"], "mark_spam", message)
	refusesTool(t, do, old.Token["reads"], "delete_submission", message)

	// One limited to a form reads and writes there, deletes nothing, and sees no other.
	limited := old.Token["careers alone"]
	if got := old.reach(t, do, limited); !slices.Equal(got, []string{"careers"}) {
		t.Errorf("GRD-AC5 a token for one form reaches %q", got)
	}
	elsewhere := map[string]any{"submission_id": old.ID["hostile message"]}
	ask(t, do, limited, "get_submission", message)
	ask(t, do, limited, "mark_read", map[string]any{"submission_id": old.ID["careers message"], "read": false})
	refusesTool(t, do, limited, "get_submission", elsewhere)
	refusesTool(t, do, limited, "mark_read", elsewhere)
	refusesTool(t, do, limited, "mark_spam", elsewhere)
	refusesTool(t, do, limited, "delete_submission", message)
	if got := messagesOf(t, do, limited, old.ID["contact"]); len(got) != 0 {
		t.Errorf("GRD-AC5 a token for one form is given %d messages of another", len(got))
	}
	if got := old.reach(t, do, old.Token["two forms"]); !slices.Equal(got, []string{"careers", "quiet"}) {
		t.Errorf("GRD-AC5 a token for two forms reaches %q", got)
	}

	// One that may do everything still may.
	ask(t, do, old.Token["everything"], "delete_submission", elsewhere)
	if _, err := s.GetSubmission(old.ID["hostile message"]); err == nil {
		t.Error("GRD-AC5 a token that may delete was told so, and the message is there")
	}

	for name, token := range map[string]string{
		"its time ran out":                      old.Token["expired"],
		"it was revoked":                        old.Token["taken back"],
		"its app was disconnected":              old.App["disconnected"].Access,
		"its app was not used for too long":     old.App["idle"].Access,
		"it is one that was never made":         "dsf_" + strings.Repeat("0", 64),
		"it is an old one with the new name on": "fwd_" + strings.TrimPrefix(old.Token["reads"], "dsf_"),
	} {
		if status, answer, err := support.Ask(do, oldAddress, token, "list_forms", nil); err != nil || status != http.StatusUnauthorized {
			t.Errorf("GRD-AC5 GRD-R4 a token is refused when %s: answered %d %v, %v", name, status, answer, err)
		}
	}
}

// keys are what an app gets when it renews.
type keys struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
	Error   string `json:"error"`
}

// renew has an app ask for new keys with its renewal key, as it does by itself.
func renew(t *testing.T, do func(*http.Request) (*http.Response, error), client, refresh string) (int, keys) {
	t.Helper()
	return getsKeys(t, do, url.Values{"grant_type": {"refresh_token"}, "client_id": {client}, "refresh_token": {refresh}})
}

// getsKeys sends an app's question for new keys, and gives the answer.
func getsKeys(t *testing.T, do func(*http.Request) (*http.Response, error), form url.Values) (int, keys) {
	t.Helper()
	req, err := http.NewRequest("POST", oldAddress+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := do(req)
	if err != nil {
		t.Fatal(err)
	}
	var got keys
	if err := json.Unmarshal([]byte(bodyOf(t, resp)), &got); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, got
}

func works(t *testing.T, do func(*http.Request) (*http.Response, error), token string) bool {
	t.Helper()
	status, _, err := support.Ask(do, oldAddress, token, "list_forms", nil)
	if err != nil {
		t.Fatal(err)
	}
	return status == http.StatusOK
}

func TestOldAppsRenew(t *testing.T) { // GRD-AC6, GRD-R4
	t.Parallel()
	refused := func(t *testing.T, why string, status int, got keys) {
		t.Helper()
		if status != http.StatusBadRequest || got.Error != "invalid_grant" || got.Access != "" {
			t.Errorf("%s: answered %d %+v, want it refused as invalid_grant", why, status, got)
		}
	}
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, old *oldInstall, do func(*http.Request) (*http.Response, error), s *store.Store)
	}{
		{"GRD-AC6 an app gets new keys with the same rights and forms", func(t *testing.T, old *oldInstall, do func(*http.Request) (*http.Response, error), s *store.Store) {
			for name, want := range map[string]struct {
				scope string
				forms []string
				write bool
			}{
				"assistant": {"read write", []string{"careers"}, true},
				"helper":    {"read", []string{"careers", "contact", "first form", "orders", "quiet"}, false},
			} {
				app := old.App[name]
				if !works(t, do, app.Access) {
					t.Errorf("%s: the key it had, which is still good for an hour, is refused", name)
				}
				status, got := renew(t, do, app.ClientID, app.Refresh)
				if status != http.StatusOK || got.Scope != want.scope || got.Refresh == "" || got.Refresh == app.Refresh || got.Access == app.Access {
					t.Fatalf("%s: answered %d %+v", name, status, got)
				}
				if forms := old.reach(t, do, got.Access); !slices.Equal(forms, want.forms) {
					t.Errorf("%s reaches %q, want %q", name, forms, want.forms)
				}
				read := map[string]any{"submission_id": old.ID["careers message"]}
				if want.write {
					ask(t, do, got.Access, "mark_read", read)
				} else {
					refusesTool(t, do, got.Access, "mark_read", read)
				}
				refusesTool(t, do, got.Access, "delete_submission", read)
				if status, _ := renew(t, do, app.ClientID, got.Refresh); status != http.StatusOK {
					t.Errorf("%s: the next renewal is answered %d", name, status)
				}
			}
		}},
		{"GRD-AC6 a renewal key used twice ends the connection", func(t *testing.T, old *oldInstall, do func(*http.Request) (*http.Response, error), s *store.Store) {
			app := old.App["helper"]
			_, got := renew(t, do, app.ClientID, app.Refresh)
			if !works(t, do, got.Access) {
				t.Fatal("the new key does not work")
			}
			status, again := renew(t, do, app.ClientID, app.Refresh)
			refused(t, "the same key again", status, again)
			if works(t, do, got.Access) || works(t, do, app.Access) {
				t.Error("the keys of the connection still work")
			}
			status, next := renew(t, do, app.ClientID, got.Refresh)
			refused(t, "the key that came with them", status, next)
			if assistant := old.App["assistant"]; !works(t, do, assistant.Access) {
				t.Error("another app was ended with it")
			}
		}},
		{"GRD-AC6 a renewal key used before the upgrade ends the connection", func(t *testing.T, old *oldInstall, do func(*http.Request) (*http.Response, error), s *store.Store) {
			app := old.App["assistant"]
			status, got := renew(t, do, app.ClientID, app.Used)
			refused(t, "a key that was used in 1.3.0", status, got)
			status, got = renew(t, do, app.ClientID, app.Refresh)
			refused(t, "the key that was good until then", status, got)
			if works(t, do, app.Access) {
				t.Error("its access still works")
			}
		}},
		{"GRD-AC6 another app can't renew, and the right one still can", func(t *testing.T, old *oldInstall, do func(*http.Request) (*http.Response, error), s *store.Store) {
			app := old.App["helper"]
			status, got := renew(t, do, old.App["assistant"].ClientID, app.Refresh)
			refused(t, "from another app", status, got)
			if status, _ := renew(t, do, app.ClientID, app.Refresh); status != http.StatusOK {
				t.Errorf("then the right app is answered %d", status)
			}
		}},
		{"GRD-R4 an app that was disconnected, and one not used for too long", func(t *testing.T, old *oldInstall, do func(*http.Request) (*http.Response, error), s *store.Store) {
			for _, name := range []string{"disconnected", "idle"} {
				status, got := renew(t, do, old.App[name].ClientID, old.App[name].Refresh)
				refused(t, name, status, got)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			old, _, after := upgraded(t)
			r, s := serve(t, after)
			tc.do(t, old, through(r), s)
		})
	}
}
