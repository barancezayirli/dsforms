package main

import (
	"encoding/base64"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
)

// The page of the backups (T13). What a restore does to the data file is in
// upgrade_restore_test.go and datafile_restore_test.go; here is what a person
// sees and is asked.

// inTheFile is what the page says is in the data file.
var inTheFile = regexp.MustCompile(`In it (\S+) forms?, (\S+) messages?, (\S+) waitlists?\b`)

func TestTheBackupsPageSaysWhatACopyHasInIt(t *testing.T) { // GRD-AC28, settings.backups, ready
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	empty := must(t, v.get("/admin/backups"), 200)
	if !strings.Contains(empty.words, "In it 0 forms, 0 messages, 0 waitlists") {
		t.Errorf("GRD-AC28 with nothing in it the page says %q", mainOf(empty).words)
	}
	aForm(t, s, "f1", "Contact")
	aWaitlist(t, s, "w1", "Launch", 2)
	aWaitlist(t, s, "w2", "Later", 0)
	accepted(t, s, "f1", "one", 0, nil)
	accepted(t, s, "f1", "two", 0, nil)
	held(t, s, "f1", "three", 0, nil) // it is in the file as well
	if err := s.MarkRead("one"); err != nil {
		t.Fatal(err)
	}
	a := must(t, v.get("/admin/backups"), 200)
	for _, says := range []string{
		"routes.db", "In it 1 form, 3 messages, 2 waitlists",
		"Safe while people are using it. Access tokens and sign-ins are left out. Keep the file private: the messages are in it.",
		"This replaces everything here with the file. Everyone is signed out, you too, and every access token stops working.", "100 MB",
	} {
		if !strings.Contains(a.words, says) {
			t.Errorf("GRD-AC28 the page does not say %q: %q", says, mainOf(a).words)
		}
	}
	for what, is := range map[string]string{"size": `\bSize [\d.]+ [KM]B\b`, "journal": `(?i)\bjournal WAL\b`, "unread": `(?i)\bunread 1\b`} { // as today
		if !regexp.MustCompile(is).MatchString(a.words) {
			t.Errorf("GRD-AC28 the page does not show the %s: %q", what, mainOf(a).words)
		}
	}
	if to := hrefs(mainOf(a), "Download a copy"); len(to) != 1 || to[0] != "/admin/backups/export" {
		t.Errorf("GRD-AC28 the copy is downloaded from %q", to)
	}
}

func TestARestoreCanBeChosenWithoutJavaScript(t *testing.T) { // GRD-R13, GRD-AC28: the page as the server sends it
	t.Parallel()
	r, _ := testRouter(t)
	a := must(t, admin(t, r).get("/admin/backups"), 200)
	form, field, button := 0, false, false
	for _, el := range a.elements {
		if el.name == "form" && el.attr("action") == "/admin/backups/import" {
			form = el.form
			if el.attr("method") != "POST" && el.attr("method") != "post" || el.attr("enctype") != "multipart/form-data" {
				t.Errorf("GRD-R13 the form sends no file: %v", el.attrs)
			}
		}
		if form == 0 || el.form != form {
			continue
		}
		shut := el.has("disabled") || el.has("hidden") || strings.Contains(el.attr("style"), "none")
		switch {
		case el.name == "input" && el.attr("type") == "file":
			field = true
			if shut || el.attr("name") != "file" || !el.has("required") {
				t.Errorf("GRD-R13 no file can be chosen without JavaScript: %v", el.attrs)
			}
		case el.name == "button":
			button = true
			if shut {
				t.Errorf("GRD-R13 the button does nothing without JavaScript: %v", el.attrs)
			}
		}
	}
	if !field || !button {
		t.Errorf("GRD-R13 the form has a field for a file: %v, and a button: %v", field, button)
	}
}

func TestBeforeARestoreItIsAskedWithAllThatGoes(t *testing.T) { // GRD-AC28, settings.backups, confirm; decided for T13
	t.Parallel()
	r, _ := testRouter(t)
	title, text := questionBefore(must(t, admin(t, r).get("/admin/backups"), 200), "/admin/backups/import")
	if title != "Replace everything?" {
		t.Errorf("GRD-AC28 the question is %q, want \"Replace everything?\"", title)
	}
	const more = "Messages that came in before the restore began are replaced too."
	if strings.Count(text, more) != 1 {
		t.Errorf("GRD-AC28 the question does not say %q: %q", more, text)
	}
	for what, is := range map[string]string{"that all is replaced": `(?i)replace`, "that everyone is signed out": `(?i)signed out`, "that the tokens stop": `(?i)token`, "that it can't be undone": cantBeUndone.String()} {
		if !regexp.MustCompile(is).MatchString(text) {
			t.Errorf("GRD-AC28 the question does not say %s: %q", what, text)
		}
	}
}

// aPicture is a PNG of one point.
const aPicture = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func TestAPictureUploadedAsABackupChangesNothing(t *testing.T) { // GRD-AC28, settings.backups, refused
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "one", 0, nil)
	picture, err := base64.StdEncoding.DecodeString(aPicture)
	if err != nil {
		t.Fatal(err)
	}
	was := everything(t, s)
	a := v.upload(picture)
	if !strings.Contains(a.body, "notice-error") || !regexp.MustCompile(`(?i)nothing was changed|is unchanged`).MatchString(a.words) {
		t.Errorf("GRD-AC28 the page does not say that it is refused and nothing was changed: %q", mainOf(a).words)
	}
	if is := everything(t, s); is != was {
		t.Errorf("GRD-AC28 there is %s now, was %s", is, was)
	}
	if mainHeadings(a) != 1 || len(hrefs(mainOf(a), "Download a copy")) != 1 {
		t.Error("GRD-AC28 after it the page is not the one of the backups")
	}
	// Sent without a file, which a browser stops and a script does not.
	if b := must(t, said(t, v, v.post("/admin/backups/import", nil)), 200); !strings.Contains(b.body, "notice-error") {
		t.Errorf("GRD-AC28 without a file the page says %q", mainOf(b).words)
	}
}

func TestAfterARestoreThePageToSignInSaysSo(t *testing.T) { // GRD-AC28, settings.backups, done; GRD-R13: no script takes part
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	r, s := testRouter(t)
	v, other := admin(t, r), admin(t, r)
	aForm(t, s, "f1", "Contact")
	copied := must(t, v.get("/admin/backups/export"), 200)
	aForm(t, s, "f2", "Made after the copy")

	const done = "Everything is back as it was when the copy was made. Use the user name and password from then."
	kind, body := uploadOf(t, []byte(copied.body))
	req := httptest.NewRequest("POST", site+"/admin/backups/import", body)
	req.Header.Set("Content-Type", kind)
	// signsIn is the page to sign in, wherever the browser is sent before it.
	signsIn := func(v *visitor, path string) answer {
		a := v.get(path)
		for range 3 {
			if a.to != "" {
				a = v.get(a.to)
			}
		}
		if must(t, a, 200); !strings.Contains(a.body, `name="password"`) {
			t.Fatalf("GRD-AC28 after a restore the browser is on %s, want that it signs in again: %q", a.path, a.words)
		}
		return a
	}
	a := must(t, v.send(req), 302)
	login := signsIn(v, a.to)
	if notices(login) != done {
		t.Errorf("GRD-AC28 the page to sign in says %q, want %q", notices(login), done)
	}
	if again := notices(signsIn(v, login.path)); again != "" {
		t.Errorf("GRD-AC28 the page to sign in, opened again, says %q: it was said before", again)
	}
	// Only there: another device was signed out as well, and a stranger may have the address.
	for who, one := range map[string]*visitor{"another device": other, "a stranger": newVisitor(t, r)} {
		for _, path := range []string{a.to, login.path, "/admin", "/admin/login"} {
			if says := signsIn(one, path); strings.Contains(says.words, "Everything is back") {
				t.Errorf("GRD-AC28 %s is told of the restore on %s", who, path)
			}
		}
	}
	in := must(t, v.signIn(login, "admin", "admin"), 302)
	for _, path := range []string{in.to, "/admin/backups", "/admin/login"} {
		page := v.get(path)
		if page.to != "" {
			page = v.get(page.to)
		}
		if says := notices(must(t, page, 200)); regexp.MustCompile(`(?i)restored|as it was`).MatchString(says) {
			t.Errorf("GRD-AC28 signed in again, %s says %q: it was said before", path, says)
		}
	}
	forms, err := s.ListForms(access.AllForms())
	if err != nil || len(forms) != 1 || forms[0].ID != "f1" {
		t.Errorf("GRD-AC28 there are the forms %v, want the one of the copy (%v)", forms, err)
	}
}

func TestWhatIsInTheFileIsNeverFalseWhicheverQueryFails(t *testing.T) { // GRD-D22, GRD-AC28, design E9
	t.Parallel()
	r, s := testRouter(t)
	fillAmounts(t, s)
	v := admin(t, r)
	truth := numbers{}
	read := func(a answer) numbers {
		if m := inTheFile.FindStringSubmatch(a.words); m != nil {
			return numbers{"forms": m[1], "messages": m[2], "waitlists": m[3]}
		}
		return nil
	}
	var forms, messages, waitlists int
	if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM forms), (SELECT count(*) FROM submissions), (SELECT count(*) FROM waitlists)").Scan(&forms, &messages, &waitlists); err != nil {
		t.Fatal(err)
	}
	for name, n := range map[string]int{"forms": forms, "messages": messages, "waitlists": waitlists} {
		truth[name] = fmt.Sprint(n)
	}
	if got := read(must(t, v.get("/admin/backups"), 200)); fmt.Sprint(got) != fmt.Sprint(truth) {
		t.Errorf("GRD-AC28 in the file are %v, want %v", got, truth)
	}
	q := watchQueries(t, s)
	unknown := false
	q.eachRefused(v, func() answer { return v.get("/admin/backups") }, func(where string, a answer) {
		if a.status != 200 {
			inTheLook(t, "GRD-AC28 "+where, a, 500, "Something went wrong")
			return
		}
		got := read(a)
		neverFalse(t, where, a, got, truth)
		if regexp.MustCompile(`(?i)\bunread 0\b`).MatchString(a.words) {
			t.Errorf("GRD-D22 %s: no unread messages, which is not known", where)
		}
		unknown = unknown || got["messages"] == dash
	})
	if !unknown {
		t.Error("GRD-D22 what is in the file was always known, whichever query failed: a copy can still be downloaded")
	}
	q.eachRefused(v, func() answer { return v.get("/admin/backups/export") }, func(where string, a answer) {
		inTheLook(t, "GRD-AC28 "+where, a, 500, "Something went wrong")
		if h := a.header.Get("Content-Disposition"); h != "" {
			t.Errorf("GRD-AC28 %s: the page for what went wrong is downloaded as a file: %s", where, h)
		}
	})
}
