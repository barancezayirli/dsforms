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
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The section "Freebie" of a form's settings, where its owner says what is given (T41 of phase 4,
// form.freebie.* in planning/design/batch-3).

const (
	tenMegabytes = 10 * 1024 * 1024
	giveALink    = "give a link"
	keptNothing  = `(?i)\bnot (kept|saved)\b`
	notItsFault  = `(?i)not the file|n[o']t (at fault|the file's fault)|nothing is wrong with the file|the file is fine`
)

// throughMail is an install that can send emails.
func throughMail(t *testing.T) func(*serverDeps) {
	box := postbox.Open(t)
	return func(d *serverDeps) {
		m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site}
		d.mailer, d.sendMailer = m, m
	}
}

// givenBy is what a form gives, with every byte of its file, "none" for nothing.
func givenBy(t *testing.T, s *store.Store, form string) string {
	t.Helper()
	f, err := s.Freebie(form)
	if err != nil {
		return "none"
	}
	var file bytes.Buffer
	if f.Link == "" {
		if err := s.FreebieFile(f, &file); err != nil {
			t.Fatalf("ACT-AC32 the freebie of %s is not whole: %v", form, err)
		}
		if int64(file.Len()) != f.Size {
			t.Errorf("ACT-AC32 the freebie of %s says %d bytes and has %d", form, f.Size, file.Len())
		}
	}
	return fmt.Sprintf("%s|%s|%s|%s|%x", f.Name, f.Link, f.Subject, f.Text, file.Bytes())
}

func TestThePageOfTheFreebieSaysWhatIsGiven(t *testing.T) { // ACT-AC32, form.freebie.none, .file, .link
	t.Parallel()
	r, s := testRouterWith(t, throughMail(t))
	aForm(t, s, "f1", "Quote request")
	v := admin(t, r)
	says := func(where string, a answer, all ...string) {
		t.Helper()
		must(t, a, http.StatusOK)
		for _, words := range all {
			if !strings.Contains(a.words, words) {
				t.Errorf("ACT-AC32 %s does not say %q: %q", where, words, mainOf(a).words)
			}
		}
		for _, never := range []string{"SMTP_HOST", "Email is not"} {
			if strings.Contains(a.words, never) {
				t.Errorf("ACT-AC32 %s says %q, and emails can be sent", where, never)
			}
		}
	}
	none := v.get(itsFreebie)
	says("the page of a form that gives nothing", none, "Give something back", "A price list, a guide or a discount page, for whoever fills in the form.", "Add a freebie")
	leads := hrefs(none, "Add a freebie")
	if len(leads) != 1 {
		t.Fatalf("ACT-AC32 \"Add a freebie\" leads to %q, want one place, without a script too", leads)
	}
	adds := v.get(leads[0])
	says("the page that adds one", adds, "A file", "A link", "Up to 10 MB", "Subject", "Text", "You can use {{name}} and {{email}}.", "Save changes")
	for _, field := range []string{"give", "file", "link", "link_name", "subject", "text"} {
		if !slices.ContainsFunc(adds.elements, func(el element) bool { return el.attr("name") == field }) {
			t.Errorf("ACT-AC32 the page that adds one has no field %q", field)
		}
	}
	sendsFiles := false
	for _, el := range adds.elements {
		sendsFiles = sendsFiles || el.name == "form" && el.attr("enctype") == "multipart/form-data" && el.attr("action") == itsFreebie && strings.EqualFold(el.attr("method"), "post")
	}
	if !sendsFiles {
		t.Error("ACT-AC32 the page has no form that can send a file to its own address")
	}
	if n := value(t, s.DB(), "SELECT count(*) FROM freebies"); n != "0" {
		t.Errorf("ACT-AC32 looking added %s freebies", n)
	}

	if err := s.SaveFreebie(store.Freebie{FormID: "f1", Name: "Price list 2027.pdf", Subject: "Your price list", Text: "Hello {{name}}, here it is.", Since: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}, bytes.NewReader(make([]byte, 1800*1024))); err != nil {
		t.Fatal(err)
	}
	file := v.get(itsFreebie)
	says("the page with a file", file, "The freebie", "Price list 2027.pdf", "1.8 MB, added December 2", "Replace", "Remove", "The email", "What they see",
		"The visitor gets it on the thank-you page and by email.", "See the page")
	if !strings.Contains(file.body, "Your price list") || !strings.Contains(file.body, "here it is.") {
		t.Error("ACT-AC32 the page does not show the subject and the text that are kept")
	}
	for _, to := range hrefs(file, "See the page") {
		if page := v.get(to); page.status != http.StatusOK || !strings.Contains(page.words, came) {
			t.Errorf("ACT-AC32 \"See the page\" leads to %q, %d: %q", to, page.status, page.words)
		}
	}
	givesLink(t, s, "f1", "https://boxworks.example/guide?a=1&b=2", "The box guide")
	link := v.get(itsFreebie)
	says("the page with a link", link, "The freebie", "Remove")
	if !slices.ContainsFunc(link.elements, func(el element) bool {
		return el.attr("name") == "link" && el.attr("value") == "https://boxworks.example/guide?a=1&b=2"
	}) {
		t.Error("ACT-AC32 the page does not show the link as it was typed")
	}
}

// TestThePageSaysWhoGetsIt: without a mail server, and where the visitor lands elsewhere.
func TestThePageSaysWhoGetsIt(t *testing.T) { // ACT-AC33, design E32, form.freebie.nomail
	t.Parallel()
	const (
		noMail = "Email is not set up on this server, so the freebie shows only on the thank-you page. Set SMTP_HOST to send it too."
		both   = "The visitor gets it on the thank-you page and by email."
		nobody = `(?i)\bnobody gets\b`
		byMail = `(?i)\bonly by email\b|\bby email (only|alone)\b`
	)
	for _, tc := range []struct {
		mails, own bool
		says       string
	}{{true, false, regexp.QuoteMeta(both)}, {false, false, regexp.QuoteMeta(noMail)}, {true, true, byMail}, {false, true, nobody}} {
		change := func(*serverDeps) {}
		if tc.mails {
			change = throughMail(t)
		}
		r, s := testRouterWith(t, change)
		form := store.Form{ID: "f1", Name: "Contact"}
		if tc.own {
			form.Redirect = "https://boxworks.example/thanks"
		}
		if err := s.CreateForm(form); err != nil {
			t.Fatal(err)
		}
		givesFile(t, s, "f1", "list.pdf", []byte("a list"))
		a := must(t, admin(t, r).get(itsFreebie), http.StatusOK)
		where := fmt.Sprintf("ACT-AC33 with a mail server %v, and a page of the owner's own %v", tc.mails, tc.own)
		for _, one := range []string{regexp.QuoteMeta(both), regexp.QuoteMeta(noMail), byMail, nobody} {
			if is := regexp.MustCompile(one).MatchString(a.words); is != (one == tc.says) {
				t.Errorf("%s, that the page says %s is %v: %q", where, one, is, mainOf(a).words)
			}
		}
	}
}

// TestAFileOfTenMegabytesIsTakenAndOneByteMoreIsNot. A browser that runs scripts says so before
// it sends anything (e2e/freebie.spec.ts); here it is sent.
func TestAFileOfTenMegabytesIsTakenAndOneByteMoreIsNot(t *testing.T) { // ACT-AC32, design E34, form.freebie.big
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	sends := func(name string, n int64, said bool) (answer, *feed) {
		t.Helper()
		head, tail := around(chosen("file", name, ""), wordsOfIt("file")...)
		body := everyByte(t, head, n, tail)
		if !said {
			body.length = -1
		}
		return v.saves(itsFreebie, inPartsType, body), body
	}
	if a, _ := sends("Catalogue.pdf", tenMegabytes, true); a.status != http.StatusFound || a.to != itsFreebie {
		t.Fatalf("ACT-AC32 a file of exactly 10 MB: %d to %q %.300q, want it saved", a.status, a.to, mainOf(a).words)
	}
	whole, err := io.ReadAll(&feed{t: t, fill: content, n: tenMegabytes})
	if err != nil {
		t.Fatal(err)
	}
	before := givenBy(t, s, "f1")
	if want := fmt.Sprintf("Catalogue.pdf||Your price list|Hello {{name}}, here it is.|%x", whole); before != want {
		t.Errorf("ACT-AC32 the file that is given is not the one that was sent: %.200q, want %.200q", before, want)
	}
	if a := v.get(itsFreebie); !strings.Contains(a.words, "Catalogue.pdf") || !strings.Contains(a.words, "10 MB, added ") {
		t.Errorf("ACT-AC32 the page says %q", mainOf(a).words)
	}
	for _, tc := range []struct {
		n    int64
		said bool // how long it is
		size string
	}{{tenMegabytes + 1, true, `10\.1 MB`}, {tenMegabytes + 1, false, `[0-9.]+ MB|too large|over 10 MB`}, {24 << 20, true, `24(\.1)? MB`}, {24 << 20, false, `[0-9.]+ MB|too large|over 10 MB`}} {
		where := fmt.Sprintf("ACT-AC32 a file of %d bytes, whose length is said: %v", tc.n, tc.said)
		a, _ := sends("Other.pdf", tc.n, tc.said)
		if a.status >= 500 || a.to != "" {
			t.Errorf("%s: %d to %q, want the page with why", where, a.status, a.to)
		}
		if says := regexp.MustCompile(`Other\.pdf is (?:` + tc.size + `)\. Choose a file up to 10 MB, or give a link\.`); !says.MatchString(a.words) {
			t.Errorf("%s: the page does not say %s: %q", where, says, mainOf(a).words)
		}
		if strings.Contains(a.words, "is 10 MB.") {
			t.Errorf("%s: the page says that 10 MB are more than 10 MB", where)
		}
		if now := givenBy(t, s, "f1"); now != before {
			t.Errorf("%s: the freebie is another one now: %.200q", where, now)
		}
	}
	// Whoever says that it is 5 GB is not listened to until the end.
	head, _ := around(chosen("file", "huge.bin", ""), wordsOfIt("file")...)
	huge := &feed{t: t, head: head, fill: content, n: 5 << 30, length: 5 << 30}
	if a := v.saves(itsFreebie, inPartsType, huge); a.status == http.StatusFound || givenBy(t, s, "f1") != before {
		t.Errorf("ACT-AC32 a file of 5 GB is answered %d", a.status)
	}
}

// TestOfWordsThatNeverCameNothingIsSaid: the first file of a form is too large, and the words of its
// email did not arrive with it. Whoever sent it is told of the file alone.
func TestOfWordsThatNeverCameNothingIsSaid(t *testing.T) { // TAG-R13, ACT-AC32, form.freebie.big
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	head, tail := around(chosen("file", "Other.pdf", ""), wordsOfIt("file")[:3]...)
	a := admin(t, r).saves(itsFreebie, inPartsType, everyByte(t, head, tenMegabytes+1, tail))
	if marked := markedAt(a); a.status != http.StatusOK || len(marked) != 1 || !strings.HasPrefix(marked["file"], "Other.pdf is ") {
		t.Errorf("TAG-R13 a file that is too large, without words: %d, and at its fields %q; want the file alone", a.status, marked)
	}
	a.saysNone(t, "TAG-R13 the words never came", "Write a subject.", "Write the text of the email.")
	if now := givenBy(t, s, "f1"); now != "none" {
		t.Errorf("TAG-R13 the form gives %.200q", now)
	}
}

// cutOff ends as a connection does that breaks.
type cutOff struct{ io.Reader }

func (c cutOff) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func TestWhatIsNotAWholeFileChangesNothing(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	for _, first := range []bool{false, true} { // whether something is given already
		r, s := testRouter(t)
		aForm(t, s, "f1", "Contact")
		if first {
			givesFile(t, s, "f1", "old.pdf", someBytes(700<<10))
		}
		v := admin(t, r)
		before := givenBy(t, s, "f1")
		_, whole := typedFreebie("new.pdf", string(someBytes(900<<10)))
		_, empty := typedFreebie("new.pdf", "")
		_, none := typedFreebie("", "")
		_, noField := inParts(wordsOfIt("file")...)
		for what, tc := range map[string]struct {
			body   io.Reader
			status int
			says   string
		}{
			"cut off in the file":       {cutOff{strings.NewReader(whole[:len(whole)/2])}, 0, keptNothing},
			"cut off at its end":        {cutOff{strings.NewReader(whole[:len(whole)-30])}, 0, keptNothing},
			"without its last line":     {strings.NewReader(whole[:len(whole)/2]), 0, keptNothing},
			"empty":                     {strings.NewReader(empty), http.StatusOK, `(?i)\bempty\b`},
			"none chosen":               {strings.NewReader(none), http.StatusOK, `(?i)\bchoose a file\b`},
			"no field of a file at all": {strings.NewReader(noField), http.StatusOK, `(?i)\bchoose a file\b`},
		} {
			if first && (what == "none chosen" || what == "no field of a file at all") {
				continue // that saves the email and leaves the file: below
			}
			a := v.saves(itsFreebie, inPartsType, tc.body)
			where := fmt.Sprintf("ACT-AC32 %s, with a freebie from before: %v", what, first)
			if a.to != "" || tc.status != 0 && a.status != tc.status || !strings.Contains(a.body, "</html>") {
				t.Errorf("%s: %d to %q, want a page that says so", where, a.status, a.to)
			}
			if !regexp.MustCompile(tc.says).MatchString(a.words) {
				t.Errorf("%s: the page does not say %s: %q", where, tc.says, mainOf(a).words)
			}
			if tc.status != 0 && !strings.Contains(a.body, "Hello {{name}}, here it is.") {
				t.Errorf("%s: what was typed is gone", where)
			}
			if now := givenBy(t, s, "f1"); now != before {
				t.Errorf("%s: the freebie is %.100q now, and was %.100q", where, now, before)
			}
		}
		if n := value(t, s.DB(), "SELECT count(*) FROM freebie_files WHERE freebie_id NOT IN (SELECT id FROM freebies)"); n != "0" {
			t.Errorf("ACT-AC32 %s pieces of files are left over", n)
		}
	}
	// The words of the email are changed without sending the file again.
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "old.pdf", []byte("a list"))
	kind, body := typedFreebie("", "")
	if a := admin(t, r).saves(itsFreebie, kind, strings.NewReader(body)); a.status != http.StatusFound {
		t.Errorf("ACT-AC32 the words alone are saved with %d %q", a.status, mainOf(a).words)
	}
	if now, want := givenBy(t, s, "f1"), fmt.Sprintf("old.pdf||Your price list|Hello {{name}}, here it is.|%x", "a list"); now != want {
		t.Errorf("ACT-AC32 after the words alone were saved the freebie is %q, want %q", now, want)
	}
}

// TestTheWordsThatComeAfterTheFileAreKeptToo: a browser sends the fields as they stand on the
// page, where the file is drawn over the email.
func TestTheWordsThatComeAfterTheFileAreKeptToo(t *testing.T) { // ACT-AC32, form.freebie.file
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	words := wordsOfIt("file")
	sent := func(name string, n int64) *feed {
		head, end := around(chosen("file", name, ""), words[:3]...)
		_, after := inParts(words[3:]...)
		return everyByte(t, head, n, end[:strings.Index(end, "--"+boundary)]+after)
	}
	last := ""
	for _, tc := range []struct {
		name string
		n    int64
	}{{"small.pdf", 3}, {"Catalogue.pdf", tenMegabytes}} {
		if a := v.saves(itsFreebie, inPartsType, sent(tc.name, tc.n)); a.status != http.StatusFound || a.to != itsFreebie {
			t.Fatalf("ACT-AC32 %s before its words: %d to %q %.300q, want it saved", tc.name, a.status, a.to, mainOf(a).words)
		}
		file, err := io.ReadAll(&feed{t: t, fill: content, n: tc.n})
		if err != nil {
			t.Fatal(err)
		}
		last = givenBy(t, s, "f1")
		if want := fmt.Sprintf("%s||Your price list|Hello {{name}}, here it is.|%x", tc.name, file); last != want {
			t.Errorf("ACT-AC32 %s before its words is kept as %.200q, want %.200q", tc.name, last, want)
		}
	}
	// All of the file is there, and it breaks off within the words.
	all, err := io.ReadAll(sent("cut.pdf", 3))
	if err != nil {
		t.Fatal(err)
	}
	if a := v.saves(itsFreebie, inPartsType, cutOff{bytes.NewReader(all[:len(all)-60])}); a.status >= 500 || a.to != "" || !regexp.MustCompile(keptNothing).MatchString(a.words) {
		t.Errorf("ACT-AC32 broken off within the words: %d to %q %.300q, want the page that says that nothing was kept", a.status, a.to, mainOf(a).words)
	}
	if now := givenBy(t, s, "f1"); now != last {
		t.Errorf("ACT-AC32 broken off within the words, and the freebie is %.200q", now)
	}
}

func TestOfTwoWhoSaveAtOnceOneFileIsWhole(t *testing.T) { // ACT-AC32
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	want := map[string]bool{}
	var both sync.WaitGroup
	for i := range 4 {
		v := admin(t, r)
		name, holds := fmt.Sprintf("list-%d.pdf", i), someBytes(1<<20+i)
		want[fmt.Sprintf("%s||Your price list|Hello {{name}}, here it is.|%x", name, holds)] = true
		both.Go(func() {
			kind, body := typedFreebie(name, string(holds))
			if a := v.saves(itsFreebie, kind, strings.NewReader(body)); a.status != http.StatusFound {
				t.Errorf("ACT-AC32 one of four who save at once is answered %d %q", a.status, mainOf(a).words)
			}
		})
	}
	both.Wait()
	if got := givenBy(t, s, "f1"); !want[got] {
		t.Errorf("ACT-AC32 four saved at once, and the freebie is none of theirs: %.200q", got)
	}
	if n := value(t, s.DB(), "SELECT count(DISTINCT freebie_id || ' ' || file) FROM freebie_files"); n != "1" {
		t.Errorf("ACT-AC32 %s files are kept, want the one that is given", n)
	}
}

// TestADiskThatTakesNothingIsNotTheFilesFault: each write is refused, one after another.
func TestADiskThatTakesNothingIsNotTheFilesFault(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "old.pdf", []byte("the old one"))
	v, path, _ := isGiven(t, r, 1, "f1", elif)
	owner := admin(t, r)
	before := givenBy(t, s, "f1")
	kind, body := typedFreebie("new.pdf", string(someBytes(100<<10)))
	n := 1
	for _, trouble := range []string{
		"CREATE TRIGGER zz_full BEFORE INSERT ON freebie_files BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END",
		"CREATE TRIGGER zz_full BEFORE UPDATE ON freebies BEGIN SELECT RAISE(ABORT, 'attempt to write a readonly database'); END",
	} {
		if _, err := s.DB().Exec(trouble); err != nil {
			t.Fatal(err)
		}
		a := owner.saves(itsFreebie, kind, strings.NewReader(body))
		if a.status != http.StatusInternalServerError && a.status != http.StatusInsufficientStorage || !regexp.MustCompile(keptNothing).MatchString(a.words) || !regexp.MustCompile(notItsFault).MatchString(a.words) {
			t.Errorf("ACT-AC32 %s: %d %q, want that it was not kept and that it is not the file's fault", trouble, a.status, mainOf(a).words)
		}
		if strings.Contains(a.words, "readonly") || strings.Contains(a.words, "disk is full") {
			t.Errorf("ACT-AC32 the page has the words of the database: %q", mainOf(a).words)
		}
		if now := givenBy(t, s, "f1"); now != before {
			t.Errorf("ACT-AC32 %s: the freebie is %q now, and was %q", trouble, now, before)
		}
		isDownload(t, "ACT-AC32 the freebie from before", v.get(path+"/file"), "old.pdf", []byte("the old one"))
		n++
		if _, _, page := isGiven(t, r, n, "f1", elif); !strings.Contains(page.words, "old.pdf") {
			t.Errorf("ACT-AC32 %s: who comes now gets %q", trouble, page.words)
		}
		if _, err := s.DB().Exec("DROP TRIGGER zz_full"); err != nil {
			t.Fatal(err)
		}
	}
}

// TestADownloadHasTheNameOfItsFile, whatever that was; what a name becomes is tested in
// internal/freebie.
func TestADownloadHasTheNameOfItsFile(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	owner := admin(t, r)
	for i, tc := range []struct{ sent, name string }{
		{"Größe – 価格表 📦.pdf", "Größe – 価格表 📦.pdf"},
		{`C:\Users\elif\list.pdf`, "list.pdf"},
		{"../../etc/list.pdf", "list.pdf"},
		{`my "best"; filename=x.pdf`, `my "best"; filename=x.pdf`},
		{"list.pdf\r\nSet-Cookie: zz=1\r\n\r\n<script>.pdf", ""},
		{"list\u202efdp.zip", "listfdp.zip"},
		{"....", "freebie"},
	} {
		kind, body := typedFreebie(tc.sent, "a list")
		if a := owner.saves(itsFreebie, kind, strings.NewReader(body)); a.status != http.StatusFound {
			t.Errorf("ACT-AC32 a file called %q: %d %q", tc.sent, a.status, mainOf(a).words)
			continue
		}
		v, path, page := isGiven(t, r, i, "f1", elif)
		a := v.get(path + "/file")
		if tc.name != "" {
			isDownload(t, fmt.Sprintf("ACT-AC32 a file called %q", tc.sent), a, tc.name, []byte("a list"))
			if !strings.Contains(page.words, tc.name) {
				t.Errorf("ACT-AC32 a file called %q: the page says %q", tc.sent, page.words)
			}
		}
		for head, values := range a.header {
			if strings.ContainsAny(strings.Join(values, ""), "\r\n") || head == "Set-Cookie" || len(values) != 1 {
				t.Errorf("ACT-AC32 a file called %q: the answer has the head %s: %q", tc.sent, head, values)
			}
		}
	}
}

func TestAProgramIsRefusedAndAnythingElseIsOnlyDownloaded(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "old.pdf", []byte("the old one"))
	owner := admin(t, r)
	before := givenBy(t, s, "f1")
	for name, holds := range map[string]string{
		"Setup.EXE": "hello", "list.pdf.exe": "hello", "setup.exe.": "hello", "run.sh": "echo", "macro.JS": "x",
		"list.pdf": "MZ\x90\x00\x03", "price.pdf": "\x7fELF\x02\x01", "guide.txt": "#!/bin/sh\nrm x\n",
	} {
		kind, body := typedFreebie(name, holds)
		a := owner.saves(itsFreebie, kind, strings.NewReader(body))
		if a.status != http.StatusOK || a.to != "" || !strings.Contains(a.words, giveALink) || !strings.Contains(a.words, strings.TrimRight(name, ".")) {
			t.Errorf("ACT-AC32 the program %q: %d to %q %q, want it refused by its name, and %q", name, a.status, a.to, mainOf(a).words, giveALink)
		}
		if now := givenBy(t, s, "f1"); now != before {
			t.Errorf("ACT-AC32 the program %q is given: %q", name, now)
		}
	}
	for i, tc := range []struct{ name, holds string }{{"all.zip", "PK\x03\x04zz"}, {"page.html", "<!DOCTYPE html><script>alert(1)</script>"}, {"drawing.svg", "<svg onload='alert(1)'/>"}} {
		kind, body := typedFreebie(tc.name, tc.holds)
		if a := owner.saves(itsFreebie, kind, strings.NewReader(body)); a.status != http.StatusFound {
			t.Errorf("ACT-AC32 %s: %d %q, want it taken", tc.name, a.status, mainOf(a).words)
			continue
		}
		v, path, _ := isGiven(t, r, i, "f1", elif)
		isDownload(t, "ACT-AC32 "+tc.name, v.get(path+"/file"), tc.name, []byte(tc.holds))
	}
}

func TestALinkIsKeptAsItWasTypedAndNeverCalled(t *testing.T) { // ACT-AC32
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	owner := admin(t, r)
	called := make(chan string, 9)
	at, _, _ := isServed(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { called <- r.URL.Path }))
	send := func(link, name string) answer {
		return owner.post(itsFreebie, url.Values{"give": {"link"}, "link": {link}, "link_name": {name}, "subject": {"Yours"}, "text": {"Here"}})
	}
	kept := func(link, name string) string { return fmt.Sprintf("%s|%s|Yours|Here|", name, link) }
	last := "none"
	for _, link := range []string{"https://boxworks.example/guide?b=2&a=%2f#Top", "http://boxworks.example", at + "/guide", "https://xn--gre-6ka8i.example/%C3%BC"} {
		if a := send(link, "The box guide"); a.status != http.StatusFound || a.to != itsFreebie {
			t.Errorf("ACT-AC32 the link %q: %d %q, want it saved", link, a.status, mainOf(a).words)
		}
		if last = givenBy(t, s, "f1"); last != kept(link, "The box guide") {
			t.Errorf("ACT-AC32 the link %q is kept as %q", link, last)
		}
	}
	for _, link := range []string{"", "javascript:alert(1)", "ftp://boxworks.example/a", "boxworks.example/guide", "https://", "https:///guide", "//boxworks.example",
		"https://boxworks.example/a\r\nX: y", "https://ada:secret@boxworks.example/", "data:text/html,x", "https://box works.example/"} {
		a := send(link, "zz-typed")
		where := fmt.Sprintf("ACT-AC32 the link %q", link)
		if a.status != http.StatusOK || a.to != "" {
			t.Errorf("%s: %d to %q, want the page with why", where, a.status, a.to)
		}
		marked := slices.ContainsFunc(a.elements, func(el element) bool {
			return el.attr("name") == "link" && el.attr("aria-invalid") == "true" && el.attr("aria-describedby") != ""
		})
		if !marked || !strings.Contains(a.body, "zz-typed") {
			t.Errorf("%s: it is not marked at its field, or what was typed is gone: %q", where, mainOf(a).words)
		}
		if now := givenBy(t, s, "f1"); now != last {
			t.Errorf("%s: the freebie is %q now", where, now)
		}
	}
	if a := send(at+"/guide", "Ours"); a.status != http.StatusFound {
		t.Errorf("ACT-AC32 a link to this computer is answered %d", a.status)
	}
	isGiven(t, r, 1, "f1", elif)
	select {
	case path := <-called:
		t.Errorf("ACT-AC32 the program itself asked for the link, at %q", path)
	default:
	}
}

// TestAFreebieIsRemovedByAPostOfItsOwn, which asks first (question_test.go).
func TestAFreebieIsRemovedByAPostOfItsOwn(t *testing.T) { // ACT-AC32, ACT-AC33
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "old.pdf", []byte("the old one"))
	owner := admin(t, r)
	if a := owner.post(itsFreebie+"/remove", nil); a.status != http.StatusFound || a.to != itsFreebie {
		t.Errorf("ACT-AC32 removed: %d to %q", a.status, a.to)
	}
	if got := givenBy(t, s, "f1"); got != "none" {
		t.Errorf("ACT-AC32 removed, and the form still gives %q", got)
	}
	if n := value(t, s.DB(), "SELECT count(*) FROM freebie_files"); n != "0" {
		t.Errorf("ACT-AC32 removed, and %s pieces of its file are left", n)
	}
	if a := owner.get(itsFreebie); !strings.Contains(a.words, "Give something back") {
		t.Errorf("ACT-AC32 removed, the page says %q", mainOf(a).words)
	}
	for _, path := range []string{"/admin/forms/gone/freebie", "/admin/forms/gone/freebie/remove"} {
		if a := owner.post(path, url.Values{"give": {"link"}, "link": {"https://boxworks.example"}}); a.status != http.StatusNotFound {
			t.Errorf("ACT-AC32 %s of a form that is not there: %d", path, a.status)
		}
	}
}

// ---- how much is read ----

// mostRead is what a program may have taken from a post that it does not read: one look into it.
const mostRead = maxBody + 32<<10

// TestNobodyElseHasAFileRead: 10 MB of somebody signed out, or whose session is no longer good.
// Those of the hosted service are in hosted_freebie_test.go.
func TestNobodyElseHasAFileRead(t *testing.T) { // ACT-AC32
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	head, tail := around(chosen("file", "zz.pdf", ""), wordsOfIt("file")...)
	ended := admin(t, r)
	if _, err := s.DB().Exec("DELETE FROM sessions"); err != nil {
		t.Fatal(err)
	}
	for who, v := range map[string]*visitor{"signed out": newVisitor(t, r), "whose session has ended": ended} {
		body := everyByte(t, head, tenMegabytes, tail)
		a := v.saves(itsFreebie, inPartsType, body)
		if a.status != http.StatusFound && a.status != http.StatusSeeOther || !strings.Contains(a.to, "/admin/login") {
			t.Errorf("ACT-AC32 somebody %s is answered %d, to %q", who, a.status, a.to)
		}
		if body.read > mostRead {
			t.Errorf("ACT-AC32 of somebody %s %d bytes are read", who, body.read)
		}
	}
	if got := givenBy(t, s, "f1"); got != "none" {
		t.Errorf("ACT-AC32 somebody else gave %.100q", got)
	}
}

// TestNoOtherPageReadsMoreThanBefore: every post of the app, whatever it is called.
func TestNoOtherPageReadsMoreThanBefore(t *testing.T) { // ACT-AC32
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	mayReadMore := map[string]bool{"/admin/forms/{id}/freebie": true, "/admin/backups/import": true}
	asked := 0
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method != http.MethodPost || !strings.HasPrefix(route, "/admin") || mayReadMore[route] || strings.HasSuffix(route, "/logout") {
			return nil
		}
		path := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(route, "f1")
		for kind, body := range map[string]*feed{
			urlencoded:  {t: t, head: "zz=", fill: "x", n: 1 << 20, length: 3 + 1<<20},
			inPartsType: everyByte(t, "--"+boundary+"\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a\"\r\n\r\n", 1<<20, "\r\n--"+boundary+"--\r\n"),
		} {
			a := v.saves(path, kind, body)
			if asked++; a.status != http.StatusRequestEntityTooLarge || body.read > mostRead {
				t.Errorf("ACT-AC32 %s answers 1 MB with %d, and reads %d bytes of it; want 413 after 64 KB", route, a.status, body.read)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if asked < 30 {
		t.Errorf("only %d posts were made, so this tests little", asked)
	}
	// An address that only looks like that of the freebie has the limit of all.
	for _, path := range []string{itsFreebie + "/", itsFreebie + "/remove", "/admin/forms/f1/edit/freebie", "/admin/forms//freebie", "/admin/freebie"} {
		head, tail := around(chosen("file", "zz.pdf", ""), wordsOfIt("file")...)
		body := everyByte(t, head, 1<<20, tail)
		if a := v.saves(path, inPartsType, body); a.status != http.StatusRequestEntityTooLarge && a.status != http.StatusNotFound || body.read > mostRead {
			t.Errorf("ACT-AC32 %s answers 1 MB with %d, and reads %d bytes of it; want no more than 64 KB read", path, a.status, body.read)
		}
	}
}

// TestAFileIsReadOnlyWhenItIsDownloaded: with its bytes out of reach, a message, the page of thanks
// and that of the settings are as ever.
func TestAFileIsReadOnlyWhenItIsDownloaded(t *testing.T) { // ACT-AC32, design §2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "big.pdf", []byte("a list"))
	if _, err := s.DB().Exec("ALTER TABLE freebie_files RENAME TO zz_away"); err != nil {
		t.Fatal(err)
	}
	v, path, page := isGiven(t, r, 1, "f1", elif)
	if !strings.Contains(page.words, "big.pdf") {
		t.Errorf("ACT-AC32 with the bytes out of reach the page of thanks says %q", page.words)
	}
	if a := admin(t, r).get(itsFreebie); a.status != http.StatusOK || !strings.Contains(a.words, "big.pdf") {
		t.Errorf("ACT-AC32 with the bytes out of reach the settings are %d %q", a.status, mainOf(a).words)
	}
	if a := v.get(path + "/file"); a.status < 500 {
		t.Errorf("ACT-AC33 with the bytes out of reach the file is %d", a.status)
	}
}
