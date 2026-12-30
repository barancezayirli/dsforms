package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// What a visitor gets of a form that gives something: the page of thanks, with the freebie or
// without (T41 of phase 4). Its page of the settings is in freebie_page_test.go.

const elif = "name=Elif&email=elif@example.com&message=the+price+list,+please"

func TestWhoeverIsLetInGetsTheFreebieOnThePageOfThanks(t *testing.T) { // ACT-AC33, public.thanks.file, .link
	t.Parallel()
	r, s := testRouter(t)
	content := someBytes(1<<20 + 800*1024) // 1.78 MB
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "Price list 2027.pdf", content)
	v, path, page := isGiven(t, r, 1, "f1", elif)
	where := "ACT-AC33 the page with a file"
	must(t, page, http.StatusOK)
	publicHeaders(t, where, page)
	framed(t, where, page, true)
	isKeptNowhere(t, where, page)
	for _, words := range []string{came, hereItIs, "Price list 2027.pdf", "1.8 MB", "Download"} {
		if !strings.Contains(page.words, words) {
			t.Errorf("%s does not say %q: %q", where, words, page.words)
		}
	}
	if strings.Contains(page.words, closeIt) {
		t.Errorf("%s says %q, as if that were all", where, closeIt)
	}
	if got := hrefs(page, "Download"); !slices.Equal(got, []string{path + "/file"}) {
		t.Fatalf("%s has a Download that leads to %q, want %q", where, got, path+"/file")
	}
	isDownload(t, "ACT-AC33 the file", v.get(path+"/file"), "Price list 2027.pdf", content)
	// The page was kept, and is opened by somebody whom it was sent on to.
	again := newVisitor(t, r)
	if differs := sameAnswer(again.get(path), page); differs != "" {
		t.Errorf("ACT-AC33 the page is another one when it is opened again: %s", differs)
	}
	isDownload(t, "ACT-AC33 the file, opened again", again.get(path+"/file"), "Price list 2027.pdf", content)

	n := 1
	for name, says := range map[string]string{"The box guide": "The box guide", "": "boxworks.example/guide", "<b>Größe</b> & co": "<b>Größe</b> & co"} {
		const link = "https://boxworks.example/guide?size=a&b=%2F#top"
		aForm(t, s, "f2", "Quote")
		givesLink(t, s, "f2", link, name)
		where := fmt.Sprintf("ACT-AC33 the page with a link called %q", name)
		n++
		_, path, page := isGiven(t, r, n, "f2", elif)
		must(t, page, http.StatusOK)
		isKeptNowhere(t, where, page)
		for _, words := range []string{came, hereItIs, says, "boxworks.example/guide", "Open"} {
			if !strings.Contains(page.words, words) {
				t.Errorf("%s does not say %q: %q", where, words, page.words)
			}
		}
		if got := hrefs(page, "Open"); !slices.Equal(got, []string{link}) {
			t.Errorf("%s has an Open that leads to %q, want the link as it was typed", where, got)
		}
		if a := newVisitor(t, r).get(path + "/file"); a.status != http.StatusNotFound || a.to != "" {
			t.Errorf("%s: its file is %d to %q, want that there is none", where, a.status, a.to)
		}
		if err := s.DeleteForm("f2"); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAKeyWorksForThirtyDays, and then the page asks to fill in the form again.
func TestAKeyWorksForThirtyDays(t *testing.T) { // ACT-AC33, design E33, D17
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		r, s := testRouter(t)
		aForm(t, s, "f1", "Contact")
		content := someBytes(3000)
		givesFile(t, s, "f1", "list.pdf", content)
		v, path, page := isGiven(t, r, 1, "f1", elif)
		must(t, page, http.StatusOK)
		time.Sleep(30*24*time.Hour - time.Hour)
		if a := v.get(path); !strings.Contains(a.words, "list.pdf") {
			t.Errorf("ACT-AC33 an hour before the 30 days are over the page says %q", a.words)
		}
		isDownload(t, "ACT-AC33 an hour before the 30 days are over", v.get(path+"/file"), "list.pdf", content)
		time.Sleep(2 * time.Hour)
		a := v.get(path)
		ownPage(t, "ACT-AC33 after 30 days", a, a.status, askedAgain)
		if a.status >= 500 || strings.Contains(a.words, "list.pdf") || strings.Contains(a.words, notGiven) {
			t.Errorf("ACT-AC33 after 30 days the page is %d and says %q", a.status, a.words)
		}
		if a := v.get(path + "/file"); a.status != http.StatusNotFound && a.status != http.StatusGone || bytes.Contains([]byte(a.body), content[:16]) {
			t.Errorf("ACT-AC33 after 30 days the file is %d with %d bytes", a.status, len(a.body))
		}
		// Whoever fills it in again gets it again.
		if _, other, page := isGiven(t, r, 2, "f1", elif); other == path || !strings.Contains(page.words, "list.pdf") {
			t.Errorf("ACT-AC33 filled in again, the visitor lands on %q, which says %q", other, page.words)
		}
	})
}

// TestWhoGetsNothingSeesOnePlainPage: held, trapped, with a key that nobody has or that is of
// another form, and without a key. None can be told from another. One that waits is asked for in
// hosted_freebie_test.go: an install has no limit.
func TestWhoGetsNothingSeesOnePlainPage(t *testing.T) { // ACT-AC33, design E2, public.thanks.plain
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Other")
	givesFile(t, s, "f1", "list.pdf", someBytes(3000))
	givesFile(t, s, "f2", "other.pdf", someBytes(3000))
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "ada@example.com", ""); err != nil {
		t.Fatal(err)
	}
	_, path, page := isGiven(t, r, 1, "f1", elif)
	key := freebieKeyOf(t, "ACT-AC33", path)
	never := strings.Repeat("a", len(key))
	pages := map[string]answer{}
	files := map[string]string{
		"a key that nobody has": "/f/f1/thanks/" + never, "a key of another form": "/f/f2/thanks/" + key,
		"a key in other letters": "/f/f1/thanks/" + swappedCase(key), "half a key": "/f/f1/thanks/" + key[:10], "any sign": "/f/f1/thanks/%25",
		"a very long key": "/f/f1/thanks/" + strings.Repeat("a", 5000), "a key with an address in it": "/f/f1/thanks/..%2Ff2", "code": "/f/f1/thanks/%3Cscript%3Ealert(1)",
	}
	for what, at := range files {
		pages[what] = withoutKey(newVisitor(t, r).get(at), strings.TrimPrefix(strings.TrimPrefix(at, "/f/f1/thanks/"), "/f/f2/thanks/"))
	}
	pages["no key"] = newVisitor(t, r).get("/f/f1/thanks")
	for what, typed := range map[string]string{"held": "email=ada@example.com&message=hello", "trapped": elif + "&_honeypot=x", "held and trapped": "email=ada@example.com&_honeypot=x"} {
		v, a := fillsIn(t, r, 5, "f1", chrome, typed)
		if a.status != http.StatusFound {
			t.Fatalf("ACT-AC33 one that is %s is answered %d", what, a.status)
		}
		key := freebieKeyOf(t, "ACT-AC33 one that is "+what, a.to)
		pages[what] = withoutKey(v.get(a.to), key)
		files[what] = a.to
	}
	first := pages["trapped"]
	isPlain(t, "ACT-AC33 one that is trapped", first, false)
	for what, a := range pages {
		if differs := sameAnswer(a, first); differs != "" {
			t.Errorf("ACT-AC33 the page of %s is not that of one that is trapped: %s", what, differs)
		}
	}
	lost := newVisitor(t, r).get("/f/f1/thanks/" + never + "/file")
	if lost.status != http.StatusNotFound || lost.header.Get("Content-Disposition") != "" {
		t.Errorf("ACT-AC33 the file of a key that nobody has: %d, %q", lost.status, lost.header.Get("Content-Disposition"))
	}
	for what, at := range files {
		if strings.HasSuffix(at, "/thanks") {
			at += "/" + never // without a key there is no address of a file
		}
		if differs := sameAnswer(newVisitor(t, r).get(at+"/file"), lost); differs != "" {
			t.Errorf("ACT-AC33 the file of %s is not that of a key that nobody has: %s", what, differs)
		}
	}
	if strings.Contains(page.words, closeIt) || !strings.Contains(page.words, "list.pdf") {
		t.Errorf("ACT-AC33 and with the key the page says %q", page.words)
	}
	// Whoever is held gets nothing, however often the message is looked at.
	if n := value(t, s.DB(), "SELECT count(*) FROM gifts"); n != "1" {
		t.Errorf("ACT-AC33 %s got the freebie, want the one that was let in", n)
	}
}

func swappedCase(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z':
			return r - 'A' + 'a'
		}
		return r
	}, s)
}

// TestAFormThatGivesNothingThanksAsBefore, a program too, and its page of thanks is the plain one.
func TestAFormThatGivesNothingThanksAsBefore(t *testing.T) { // ACT-AC33
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v, a := fillsIn(t, r, 1, "f1", chrome, elif)
	if a.status != http.StatusFound {
		t.Fatalf("ACT-AC33 a message is answered %d", a.status)
	}
	isPlain(t, "ACT-AC33 after a message to a form that gives nothing", v.get(a.to), false)
	isPlain(t, "ACT-AC33 the page of thanks of a form that gives nothing", v.get("/f/f1/thanks"), false)
	if _, a := fillsIn(t, r, 2, "f1", asJSON, elif); strings.TrimSpace(a.body) != `{"success":true}` {
		t.Errorf("ACT-AC33 a program is told %q by a form that gives nothing, want what it was always told", a.body)
	}
	if n := value(t, s.DB(), "SELECT (SELECT count(*) FROM gifts) + (SELECT count(*) FROM runs)"); n != "0" {
		t.Errorf("ACT-AC33 a form that gives nothing has %s gifts and runs", n)
	}
}

// TestWhatBecomesOfAPageThatIsOpen when the freebie is changed behind it.
func TestWhatBecomesOfAPageThatIsOpen(t *testing.T) { // ACT-AC33, design E11, E33
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "old.pdf", []byte("the old one"))
	v, path, _ := isGiven(t, r, 1, "f1", elif)

	newer := someBytes(5000)
	givesFile(t, s, "f1", "new.pdf", newer)
	if a := v.get(path); !strings.Contains(a.words, "new.pdf") || strings.Contains(a.words, "old.pdf") {
		t.Errorf("ACT-AC33 replaced, the page says %q, want the new one", a.words)
	}
	isDownload(t, "ACT-AC33 replaced", v.get(path+"/file"), "new.pdf", newer)
	givesLink(t, s, "f1", "https://boxworks.example/guide", "The box guide")
	if a := v.get(path); !slices.Equal(hrefs(a, "Open"), []string{"https://boxworks.example/guide"}) || strings.Contains(a.words, "new.pdf") {
		t.Errorf("ACT-AC33 replaced by a link, the page says %q", a.words)
	}
	if a := v.get(path + "/file"); a.status != http.StatusNotFound {
		t.Errorf("ACT-AC33 replaced by a link, the file is %d", a.status)
	}

	if err := s.RemoveFreebie("f1"); err != nil {
		t.Fatal(err)
	}
	isRemoved := func(when string) {
		t.Helper()
		a := v.get(path)
		ownPage(t, "ACT-AC33 "+when, a, a.status, regexp.QuoteMeta(notGiven))
		if a.status >= 500 || strings.Contains(a.words, ".pdf") || strings.Contains(a.words, "guide") {
			t.Errorf("ACT-AC33 %s the page is %d and says %q", when, a.status, a.words)
		}
		if a := v.get(path + "/file"); a.status != http.StatusNotFound && a.status != http.StatusGone || a.header.Get("Content-Disposition") != "" {
			t.Errorf("ACT-AC33 %s the file is %d, %q", when, a.status, a.header.Get("Content-Disposition"))
		}
	}
	isRemoved("removed")
	givesFile(t, s, "f1", "another.pdf", newer)
	isRemoved("removed, and another one given")
	if _, _, page := isGiven(t, r, 2, "f1", elif); !strings.Contains(page.words, "another.pdf") {
		t.Errorf("ACT-AC33 who comes after gets %q, want the other one", page.words)
	}

	if err := s.DeleteForm("f1"); err != nil {
		t.Fatal(err)
	}
	for _, end := range []string{"", "/file"} {
		if differs := sameAnswer(v.get(path+end), v.get(strings.Replace(path, "/f/f1/", "/f/gone/", 1)+end)); differs != "" {
			t.Errorf("ACT-AC33 the form is deleted, and %s%s is not as for a form that is not there: %s", path, end, differs)
		}
	}
	if a := v.get(path); a.status != http.StatusNotFound {
		t.Errorf("ACT-AC33 the form is deleted, and the page is %d", a.status)
	}
}

// TestASlowDownloadIsWholeOrVisiblyBrokenOff: over a real connection, while the freebie is
// replaced, and while others write.
func TestASlowDownloadIsWholeOrVisiblyBrokenOff(t *testing.T) { // ACT-AC33, design E33
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	old := someBytes(10 << 20)
	givesFile(t, s, "f1", "old.pdf", old)
	_, path, _ := isGiven(t, r, 1, "f1", elif)
	at, _, _ := isServed(t, r)
	resp, err := http.Get(at + path + "/file")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength != int64(len(old)) {
		t.Fatalf("ACT-AC33 the file is %d and says that it has %d bytes, want %d", resp.StatusCode, resp.ContentLength, len(old))
	}
	first := make([]byte, 1000)
	if _, err := io.ReadFull(resp.Body, first); err != nil {
		t.Fatal(err)
	}
	// Now nobody reads. A message comes, and somebody replaces the file.
	if _, a := fillsIn(t, r, 2, "f1", chrome, elif); a.status != http.StatusFound {
		t.Errorf("ACT-AC33 beside a slow download a message is answered %d", a.status)
	}
	givesFile(t, s, "f1", "new.pdf", someBytes(9<<20))
	rest, err := io.ReadAll(resp.Body)
	got := append(first, rest...)
	if err == nil && !bytes.Equal(got, old) || err != nil && !bytes.HasPrefix(old, got) {
		t.Errorf("ACT-AC33 replaced meanwhile, the download has %d bytes and ends with %v; want all of the old one, or its beginning and an error", len(got), err)
	}
}

// TestWhoLandsElsewhereSeesNothingOfTheFreebie: on a page of the owner's own, by the settings or
// by the website. It comes by email, which T42 sends.
func TestWhoLandsElsewhereSeesNothingOfTheFreebie(t *testing.T) { // ACT-AC33, design E32
	t.Parallel()
	r, s := testRouter(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", Redirect: "https://boxworks.example/thanks"}); err != nil {
		t.Fatal(err)
	}
	aForm(t, s, "f2", "Quote")
	for _, form := range []string{"f1", "f2"} {
		givesFile(t, s, form, "list.pdf", []byte("a list"))
	}
	for n, tc := range []struct{ form, typed, to string }{
		{"f1", elif, "https://boxworks.example/thanks"},
		{"f1", elif + "&_redirect=" + url.QueryEscape("https://boxworks.example/other"), "https://boxworks.example/other"},
		{"f2", elif + "&_redirect=" + url.QueryEscape(site+"/zz-mine"), site + "/zz-mine"},
		{"f2", elif + "&_redirect=/zz-mine", "/zz-mine"},
	} {
		_, a := fillsIn(t, r, n+1, tc.form, chrome, tc.typed)
		if a.status != http.StatusFound || a.to != tc.to {
			t.Errorf("ACT-AC33 %s, %q: %d to %q, want %q and no key in it", tc.form, tc.typed, a.status, a.to, tc.to)
		}
	}
	if n := value(t, s.DB(), "SELECT count(*) || ' ' || sum(on_page) FROM gifts"); n != "4 0" {
		t.Errorf("ACT-AC33 of four who landed elsewhere, how many got it, and how many on the page: %s, want 4 0", n)
	}
	// A place that nobody vouched for is left out, and then the page is ours.
	_, a := fillsIn(t, r, 9, "f2", chrome, elif+"&_redirect="+url.QueryEscape("https://evil.example/"))
	if freebieKeyOf(t, "ACT-AC33 with a _redirect that is refused", a.to) == "" {
		t.Errorf("ACT-AC33 with a _redirect that is refused the visitor lands on %q", a.to)
	}
}

// TestAProgramIsToldThePageOfThanksForEveryMessageAlike: let in, held or trapped, and also where
// the form has a page of its owner's.
func TestAProgramIsToldThePageOfThanksForEveryMessageAlike(t *testing.T) { // ACT-AC33, design E70
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	if err := s.CreateForm(store.Form{ID: "f2", Name: "Quote", Redirect: "https://boxworks.example/thanks"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "ada@example.com", ""); err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"f1", "f2"} {
		givesFile(t, s, form, "list.pdf", []byte("a list"))
		plain := map[string]answer{}
		for n, what := range []string{"let in", "held", "trapped"} {
			typed := map[string]string{"let in": elif, "held": "email=ada@example.com&message=hello", "trapped": elif + "&_honeypot=x"}[what]
			where := "ACT-AC33 a program whose message to " + form + " is " + what
			v, a := fillsIn(t, r, n+1, form, asJSON, typed)
			publicHeaders(t, where, a)
			isKeptNowhere(t, where, a)
			at, ours := strings.CutPrefix(toldTheProgram(t, where, a).Thanks, site) // whole, as the website is another one
			if !ours {
				t.Errorf("%s is told %q, want an address of ours", where, a.body)
				continue
			}
			key := freebieKeyOf(t, where, at)
			page := v.get(at)
			if what == "let in" {
				if key == "" || !strings.Contains(page.words, "list.pdf") {
					t.Errorf("%s: the page %q says %q, want the freebie", where, at, page.words)
				}
				continue
			}
			isPlain(t, where, page, false)
			plain[what] = withoutKey(a, key)
		}
		if differs := sameAnswer(plain["held"], plain["trapped"]); differs != "" {
			t.Errorf("ACT-AC33 a program of %s can tell a held message from a trapped one: %s", form, differs)
		}
	}
}

// TestThePageSpeaksOfAnEmailOnlyWhileOneIsOnItsWay, and the same to whoever asked before.
func TestThePageSpeaksOfAnEmailOnlyWhileOneIsOnItsWay(t *testing.T) { // ACT-AC33, design E30, E69
	t.Parallel()
	box := postbox.Open(t)
	r, s := testRouterWith(t, func(d *serverDeps) {
		m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site}
		d.mailer, d.sendMailer = m, m
	})
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "list.pdf", []byte("a list"))
	v, path, _ := isGiven(t, r, 1, "f1", elif)
	_, again, _ := isGiven(t, r, 2, "f1", elif)
	_, none, _ := isGiven(t, r, 3, "f1", "message=no+address")
	const says = alsoSent + "elif@example.com"
	for _, tc := range []struct {
		state, why string
		says       bool
	}{
		{"waits", "", true}, {"done", "", true},
		{"failed", "tries", false}, {"failed", "refused", false}, {"left_out", "no_server", false}, {"left_out", "plan", false},
		{"left_out", "used_up", false}, {"left_out", "not_agreed", false}, {"failed", "copy", false}, {"left_out", "nobody_does", false},
	} {
		theEmailIs(t, s.DB(), tc.state, tc.why)
		for who, at := range map[string]string{"who asks first": path, "who asked before": again, "who left no address": none} {
			page := must(t, v.get(at), http.StatusOK)
			where := fmt.Sprintf("ACT-AC33 the email is %s %s, and the page of %s", tc.state, tc.why, who)
			if !strings.Contains(page.words, "list.pdf") {
				t.Errorf("%s has no freebie: %q", where, page.words)
			}
			if tc.says && who != "who left no address" {
				if !strings.Contains(page.words, says) {
					t.Errorf("%s does not say %q: %q", where, says, page.words)
				}
			} else if strings.Contains(strings.ToLower(page.words), "email") || strings.Contains(page.words, "@") || strings.Contains(page.words, "send") {
				t.Errorf("%s speaks of an email: %q", where, page.words)
			}
		}
		if differs := sameAnswer(withoutKey(v.get(path), freebieKeyOf(t, "", path)), withoutKey(v.get(again), freebieKeyOf(t, "", again))); differs != "" {
			t.Errorf("ACT-AC33 the email is %s, and whoever asked before can be told: %s", tc.state, differs)
		}
	}
}

// TestThePageOfWhoAsksAgainGoesByTheEmailThatTheyHave: their own was left out for an earlier one, and
// what became of that one since is what their page says.
func TestThePageOfWhoAsksAgainGoesByTheEmailThatTheyHave(t *testing.T) { // ACT-AC33, ACT-AC36, design E30, E69
	t.Parallel()
	const who = "elif@example.com"
	for became, tc := range map[string]struct {
		then func(g *giving, first string)
		says bool
	}{
		"waits": {func(*giving, string) {}, true},
		"went out": {func(g *giving, _ string) {
			g.mailSays("")
			g.startsAgain()
			g.got("ACT-AC36", who, 1)
		}, true},
		// The page says it to whoever asks for the first time, and would tell the two apart.
		"went out, and its key is over": {func(g *giving, first string) {
			g.mailSays("")
			g.startsAgain()
			g.got("ACT-AC36", who, 1)
			g.sql("UPDATE gift_keys SET until = datetime('now', '-1 hours') WHERE submission_id = '"+first+"'", "UPDATE gifts SET until = datetime('now', '-1 hours') WHERE submission_id = '"+first+"'")
		}, true},
		"failed for good": {func(g *giving, first string) {
			g.sql("UPDATE runs SET state = 'failed', why = 'tries', not_before = '' WHERE kind = 'freebie' AND submission_id = '" + first + "'")
		}, false},
		"went with its message, which is deleted": {func(g *giving, first string) {
			g.sql("PRAGMA foreign_keys = ON", "DELETE FROM submissions WHERE id = '"+first+"'")
		}, false},
		"is held back, as its message is spam": {func(g *giving, first string) { g.isSpam(first) }, false},
	} {
		t.Run(became, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			g.mailSays("451 try again later")
			first, second := g.asks("Elif", who), g.asks("Elif", who)
			if is := value(t, g.s.DB(), "SELECT state || ' ' || why FROM runs WHERE kind = 'freebie' AND submission_id = ?", second); is != "left_out has_it" {
				t.Fatalf("E30 the second email is %q, want it left out for the first", is)
			}
			tc.then(g, first)
			page := must(t, newVisitor(t, g.r).get("/f/f1/thanks/"+value(t, g.s.DB(), "SELECT key FROM gifts WHERE submission_id = ?", second)), http.StatusOK)
			if !strings.Contains(page.words, "Price list 2027.pdf") {
				t.Errorf("ACT-AC33 the page has no freebie: %q", page.words)
			}
			if speaks := strings.Contains(strings.ToLower(page.words), "email") || strings.Contains(page.words, "@") || strings.Contains(page.words, "send"); speaks != tc.says || tc.says && !strings.Contains(page.words, alsoSent+who) {
				t.Errorf("E69 the one email %s, and the page says %q; want an email in it: %v", became, page.words, tc.says)
			}
		})
	}
}

// TestWithoutAMailServerNoPageSpeaksOfAnEmail, not even right after the message came.
func TestWithoutAMailServerNoPageSpeaksOfAnEmail(t *testing.T) { // ACT-AC33, design E69
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "list.pdf", []byte("a list"))
	for n := range 20 {
		if _, _, page := isGiven(t, r, n+1, "f1", elif); strings.Contains(page.words, "@") || strings.Contains(strings.ToLower(page.words), "email") {
			t.Fatalf("ACT-AC33 without a mail server the page says %q", page.words)
		}
	}
}

// TestWhatCanNotBeReadIsNeverSaidToBeGone: each query of the page is refused, one after another.
func TestWhatCanNotBeReadIsNeverSaidToBeGone(t *testing.T) { // ACT-AC33
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	content := []byte("a list")
	givesFile(t, s, "f1", "list.pdf", content)
	_, path, _ := isGiven(t, r, 1, "f1", elif)
	v := newVisitor(t, r)
	q := watchQueries(t, s)
	for _, at := range []string{path, path + "/file"} {
		q.eachRefused(v, func() answer { return v.get(at) }, func(where string, a answer) {
			gives := strings.Contains(a.words, "list.pdf") || a.body == string(content)
			if a.status == http.StatusOK && !gives || a.status < 500 && a.status != http.StatusOK || strings.Contains(a.words, notGiven) || strings.Contains(a.words, closeIt) {
				t.Errorf("ACT-AC33 %s: %d %q, want the freebie, or that something went wrong", where, a.status, a.words)
			}
		})
	}
}

// TestTheLogHasNoKey, and nothing of who got a freebie or of what it is called: whoever reads the
// log would have the file.
func TestTheLogHasNoKey(t *testing.T) { // ACT-AC33, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	logged := ownprocess.LogOf(t)
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "zz-list.pdf", []byte("zz-content"))
	v, path, _ := isGiven(t, r, 1, "f1", "name=zz-elif&email=zz-elif@example.com")
	key := freebieKeyOf(t, "", path)
	fillsIn(t, r, 2, "f1", asJSON, elif)
	theEmailIs(t, s.DB(), "failed", "tries")
	look := func() {
		for _, at := range []string{path, path + "/file", "/f/f1/thanks/" + key + "x", "/f/f2/thanks/" + key} {
			if a := v.get(at); strings.Contains(a.words, "zz_away") || strings.Contains(a.words, "no such table") {
				t.Errorf("ACT-AC33 the page has the words of the database: %d %q", a.status, a.words)
			}
		}
	}
	look()
	for _, breaks := range []string{"UPDATE gifts SET until = 'zz'", "ALTER TABLE freebie_files RENAME TO zz_away", "ALTER TABLE gifts RENAME TO zz_gone"} {
		if _, err := s.DB().Exec(breaks); err != nil {
			t.Fatal(err)
		}
		look()
		fillsIn(t, r, 3, "f1", chrome, "email=zz-elif@example.com")
	}
	all := logged.String()
	if !strings.Contains(all, "f1") {
		t.Errorf("ACT-AC33 what broke is not in the log, so this tests nothing: %q", all)
	}
	for _, never := range []string{key, "zz-elif", "zz-list", "zz-content"} {
		if strings.Contains(all, never) {
			t.Errorf("ACT-AC33 the log has %q: %.600q", never, all)
		}
	}
}
