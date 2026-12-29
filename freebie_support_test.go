package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How the tests of what a form gives (T41 of phase 4) give it, ask for it as a visitor does, and
// read what a visitor is told. What is expected comes from the cases of T41 in
// planning/epics/phase-4-after-a-submit.md, its design (§2, E2, E11 to E13, E29, E32 to E34, E69,
// E70) and the pictures form.freebie.* and public.thanks.* in planning/design/batch-3.

const (
	came       = "Thanks, that came through"
	closeIt    = "You can close this page."
	hereItIs   = "Here is your freebie."
	notGiven   = "This is no longer given"
	askedAgain = `(?i)\bfill in the form again\b`
	alsoSent   = `We also send it to `
)

// someBytes are n bytes that are no text and never repeat.
func someBytes(n int) []byte {
	out := make([]byte, n)
	_, _ = rand.NewChaCha8([32]byte{byte(n), byte(n >> 8)}).Read(out)
	return out
}

// givesFile has a form give a file, and givesLink a link.
func givesFile(t *testing.T, s *store.Store, form, name string, content []byte) {
	t.Helper()
	if err := s.SaveFreebie(store.Freebie{FormID: form, Name: name, Subject: "Your freebie", Text: "Hello {{name}}", Since: time.Now()}, bytes.NewReader(content)); err != nil {
		t.Fatal(err)
	}
}

func givesLink(t *testing.T, s *store.Store, form, link, name string) {
	t.Helper()
	if err := s.SaveFreebie(store.Freebie{FormID: form, Link: link, Name: name, Subject: "Your freebie", Text: "Hello", Since: time.Now()}, nil); err != nil {
		t.Fatal(err)
	}
}

// alreadyGives writes a link into the database for a form that is only looked at: what stands
// there is no save of the test's.
func alreadyGives(t *testing.T, s *store.Store, form string) {
	t.Helper()
	if _, err := s.DB().Exec("INSERT INTO freebies (form_id, id, link, name, subject, body, since) VALUES (?, ? || '-gift', 'https://boxworks.example/' || ?, 'The guide', 'Yours', 'Here', '2026-12-02 09:00:00')", form, form, form); err != nil {
		t.Fatal(err)
	}
}

// lostItsEmail has somebody get what a form gives by a message of this name, and the email of it fail.
func lostItsEmail(t *testing.T, s *store.Store, form, message string) {
	t.Helper()
	accepted(t, s, form, message, time.Hour, map[string]string{"name": "Jane", "email": "zz-gift@visitors.example"})
	if _, err := s.DB().Exec("UPDATE runs SET state = 'failed', why = 'refused', tries = 1, said = 'It was not taken', ended_at = '2026-12-21 04:20:00' WHERE submission_id = ?", message); err != nil {
		t.Fatal(err)
	}
}

// fillsIn sends a form as the nth visitor, each from a computer of their own, and keeps to the
// same browser.
func fillsIn(t *testing.T, r http.Handler, n int, form, accept, typed string) (*visitor, answer) {
	t.Helper()
	v := newVisitor(t, r)
	return v, v.sendsFrom(fmt.Sprintf("2001:db8:41::%x", n+1), "/f/"+form, accept, urlencoded, strings.NewReader(typed))
}

// aThanks is the address of a page of thanks, with the key of a freebie or without.
var aThanks = regexp.MustCompile(`^/f/([^/]+)/thanks(?:/([A-Za-z0-9_-]{22,64}))?$`)

// freebieKeyOf is the key in the address where a visitor lands, "" for none.
func freebieKeyOf(t *testing.T, where, to string) string {
	t.Helper()
	m := aThanks.FindStringSubmatch(strings.TrimPrefix(to, site))
	if m == nil {
		t.Fatalf("%s: the visitor lands on %q, want /f/{form}/thanks with a key or without", where, to)
	}
	return m[2]
}

// isGiven sends a form and gives the page with the freebie that its visitor lands on.
func isGiven(t *testing.T, r http.Handler, n int, form, typed string) (v *visitor, path string, page answer) {
	t.Helper()
	v, a := fillsIn(t, r, n, form, chrome, typed)
	if a.status != http.StatusFound || freebieKeyOf(t, "ACT-AC33 a message that is let in", a.to) == "" {
		t.Fatalf("ACT-AC33 a message that is let in: %d to %q, want the page with the freebie", a.status, a.to)
	}
	return v, a.to, v.get(a.to)
}

// isPlain fails unless a page of thanks gives nothing, and says nothing of what it could have given. on is
// whether it has our name (ACT-R19), as the switch and the plan say: once in our one line, beside which the
// page holds what it holds without it.
func isPlain(t *testing.T, where string, a answer, on bool) {
	t.Helper()
	saysItOnce(t, where, a, on)
	if on {
		a.body = ourLine.ReplaceAllString(a.body, "") // which is there once
		a.elements, a.words = readHTML(a.body)
	}
	ownPage(t, where, a, http.StatusOK, regexp.QuoteMeta(came), regexp.QuoteMeta(closeIt))
	publicHeaders(t, where, a)
	for _, never := range []string{"freebie", "Download", "Open", "email", "@", "no longer", "again", "/file"} {
		if strings.Contains(a.words, never) || never == "/file" && strings.Contains(a.body, never) {
			t.Errorf("%s: the plain page says %q: %q", where, never, a.words)
		}
	}
}

// withoutKey is a page as it is for every key.
func withoutKey(a answer, key string) answer {
	if key != "" {
		a.body = strings.ReplaceAll(a.body, key, "KEY")
	}
	return a
}

// isDownload fails unless an answer is this file, for the disk alone and kept by nobody on the way.
func isDownload(t *testing.T, where string, a answer, name string, content []byte) {
	t.Helper()
	if a.status != http.StatusOK || !bytes.Equal([]byte(a.body), content) {
		t.Errorf("%s: %d with %d bytes, which are not the %d that were given", where, a.status, len(a.body), len(content))
		return
	}
	how, says, err := mime.ParseMediaType(a.header.Get("Content-Disposition"))
	if err != nil || how != "attachment" || says["filename"] != name {
		t.Errorf("%s: Content-Disposition is %q (%v), want an attachment called %q", where, a.header.Get("Content-Disposition"), err, name)
	}
	for head, want := range map[string]string{"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff", "Content-Length": fmt.Sprint(len(content))} {
		if got := a.header.Values(head); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %s is %q, want %q", where, head, got, want)
		}
	}
	isKeptNowhere(t, where, a)
}

// isKeptNowhere fails unless an answer is stored by no browser and nothing on the way.
func isKeptNowhere(t *testing.T, where string, a answer) {
	t.Helper()
	if got := a.header.Get("Cache-Control"); !regexp.MustCompile(`\bno-store\b`).MatchString(got) {
		t.Errorf("%s: Cache-Control is %q, want no-store", where, got)
	}
	if len(a.cookies) > 0 {
		t.Errorf("%s: it sets the cookies %v", where, a.cookies)
	}
}

// saidToAProgram is what a script is told that sent the form.
type saidToAProgram struct {
	Success bool   `json:"success"`
	Thanks  string `json:"thanks"`
}

func toldTheProgram(t *testing.T, where string, a answer) saidToAProgram {
	t.Helper()
	var out saidToAProgram
	read := json.NewDecoder(strings.NewReader(a.body))
	read.DisallowUnknownFields()
	if err := read.Decode(&out); err != nil || a.status != http.StatusOK || a.to != "" || !out.Success || a.header.Get("Content-Type") != "application/json" {
		t.Errorf(`%s: %d %q %.300q, %v; want 200 and {"success": true, "thanks": "https://…"}`, where, a.status, a.header.Get("Content-Type"), a.body, err)
	}
	return out
}

// theEmailIs has the emails of every freebie stand so, once the program is through with them: who
// sends them comes with T42.
func theEmailIs(t *testing.T, db *sql.DB, state, why string) {
	t.Helper()
	// But for those that a call before this one put off.
	const waiting = "SELECT count(*) FROM runs WHERE kind = 'freebie' AND state = 'waits' AND not_before < datetime('now', '+1 hours')"
	if err := support.Until("the emails of the freebies to be dealt with", func() (bool, string, error) {
		var n int
		err := db.QueryRow(waiting).Scan(&n)
		return n == 0, fmt.Sprint(n, " wait"), err
	}); err != nil {
		t.Fatal(err)
	}
	if n := value(t, db, "SELECT count(*) FROM runs WHERE kind = 'freebie'"); n == "0" {
		t.Fatal("ACT-R16 no freebie has a run of its email")
	}
	// Far ahead, so that nobody takes one up that waits.
	if _, err := db.Exec("UPDATE runs SET state = ?, why = ?, not_before = CASE ? WHEN 'waits' THEN datetime('now', '+6 hours') ELSE '' END WHERE kind = 'freebie'", state, why, state); err != nil {
		t.Fatal(err)
	}
}

// ---- the page of the settings ----

const itsFreebie = "/admin/forms/f1/freebie"

// typedFreebie is that page as a person fills it in, with the file last: its field is "file", as
// the others are "give" ("file" or "link"), "link", "link_name", "subject" and "text".
func typedFreebie(name, content string) (kind, body string) {
	return inParts(append(wordsOfIt("file"), chosen("file", name, content))...)
}

func wordsOfIt(give string) []entry {
	return []entry{text("give", give), text("link", ""), text("link_name", ""), text("subject", "Your price list"), text("text", "Hello {{name}}, here it is.")}
}

// saves sends the page of the freebie as a browser does that has it open.
func (v *visitor) saves(path, kind string, body io.Reader) answer {
	v.t.Helper()
	return v.savesAs(path, kind, body, map[string]string{"Origin": site, "Sec-Fetch-Site": "same-origin"})
}

func (v *visitor) savesAs(path, kind string, body io.Reader, says map[string]string) answer {
	v.t.Helper()
	req := httptest.NewRequest("POST", site+path, body)
	if f, made := body.(*feed); made {
		req.ContentLength = f.length
	}
	req.Header.Set("Content-Type", kind)
	for name, value := range says {
		req.Header.Set(name, value)
	}
	return v.send(req)
}
