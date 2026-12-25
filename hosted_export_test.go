package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/takeout"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An owner takes everything of the organization along in one file (T28 of phase 3, PAY-R20,
// PAY-AC33 to AC35): the page that prepares it, the email, who may have it and for how long, and
// what a stop, a full disk and a restore leave. What is in the file is tested in
// internal/takeout, and the words of the email in internal/hosted. What the page says is drawn
// in planning/design/batch-2, org.export.

const (
	dataPage   = "/admin/organization/data"
	theFile    = dataPage + "/file"
	prepare    = "Prepare the export"
	prepareNew = "Prepare a new one"
	onceMore   = "Try again"
	download   = "Download"
	isMade     = "Preparing."
	halfway    = "The export stopped halfway. Nothing is lost. Try again, and write to us if it fails twice."
)

// asDrawn is the moment in the drawings, some years on.
var asDrawn = time.Date(2031, time.December, 21, 10, 0, 0, 0, time.UTC)

// steps makes a file in place of takeout.Write: it writes half of one, says so, and goes on when
// the test says so.
type steps struct {
	came        chan string // the organization of a file that is half written
	end         chan error  // nil has the rest written
	first, more int         // so many bytes more, in its first half and in all the rest
	// reads is asked of the moment that is held, before the rest is written.
	reads        func(*store.Whole) error
	begun        atomic.Int64
	inside, most atomic.Int64
}

func inSteps() *steps { return &steps{came: make(chan string, 100), end: make(chan error, 100)} }

// write holds one moment of the organization open all the while, as takeout.Write does.
func (s *steps) write(ctx context.Context, w io.Writer, _ *service.Main, id string, own *store.Store) (err error) {
	n, now := s.begun.Add(1), s.inside.Add(1)
	defer s.inside.Add(-1)
	moment, err := store.ReadWhole(ctx, own)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, moment.Close()) }()
	for was := s.most.Load(); now > was && !s.most.CompareAndSwap(was, now); was = s.most.Load() {
	}
	if _, err := w.Write([]byte("half of " + strings.Repeat("x", s.first))); err != nil {
		return err
	}
	s.came <- id
	select {
	case err := <-s.end:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	if s.reads != nil {
		if err := s.reads(moment); err != nil {
			return err
		}
	}
	_, err = w.Write([]byte(wholeFile(n)[len("half of "):] + strings.Repeat("x", s.more)))
	return err
}

// wholeFile is the nth file that is made.
func wholeFile(n int64) string { return fmt.Sprintf("half of file %d, and the rest.", n) }

// exports is the service where files are made in steps, with a mailbox, at the drawn moment.
func exports(t *testing.T, s *steps, more ...func(*hostedDeps)) (*hosted, *postbox.Box) {
	t.Helper()
	box := postbox.Open(t)
	h := theService(t, func(d *hostedDeps) {
		withExports(s, box)(d)
		for _, change := range more {
			change(d)
		}
	})
	h.clock.Store(asDrawn.UnixNano())
	return h, box
}

func withExports(s *steps, box *postbox.Box) func(*hostedDeps) {
	return func(d *hostedDeps) {
		withContact(d)
		d.sendsTo(box)
		if s != nil {
			d.takeOut = s.write
		}
	}
}

// half waits until half of a file is written.
func (s *steps) half(t *testing.T) (id string) {
	t.Helper()
	return support.Within(t, answersSoon, s.came, "half of a file to be written")
}

// ---- the page ----

func (v *visitor) data() answer { v.t.Helper(); return plainly(v.at("/organization/data")) }

// asksForFile presses a button of the page, and gives the page after it.
func (v *visitor) asksForFile(button string) answer {
	v.t.Helper()
	return plainly(v.lands(v.press(v.data(), button, nil)))
}

func (a answer) hasLink(words string) bool {
	for _, one := range strings.Split(a.body, "<a ")[1:] {
		one, _, _ = strings.Cut("<a "+one, "</a>")
		if _, says := readHTML(one); says == words {
			return true
		}
	}
	return false
}

// comesTo waits until the page of the export is as a test wants it, and gives it.
func (v *visitor) comesTo(what string, is func(answer) bool) (page answer) {
	v.t.Helper()
	support.Comes(v.t, what, func() (any, bool) {
		page = v.data()
		return mainOf(page).reads(), is(page)
	})
	return page
}

func isThere(a answer) bool { return a.hasLink(download) && !strings.Contains(a.reads(), isMade) }

// loads is what the link of the page gives.
func (v *visitor) loads(page answer) answer {
	v.t.Helper()
	return must(v.t, v.get(page.link(v.t, download)), http.StatusOK)
}

// makesFile has somebody ask for the file, and waits until it is there.
func (v *visitor) makesFile(s *steps) answer {
	v.t.Helper()
	page, button := v.data(), prepare
	if page.buttonOf(prepare) == nil {
		button = prepareNew
	}
	v.press(page, button, nil)
	if s != nil {
		s.half(v.t)
		s.end <- nil
	}
	return v.comesTo("the file to be there", isThere)
}

// hasItsFile has an owner prepare the file of an organization, so that whoever follows every link
// finds that of the file too. A service without the page has none, and no link to it.
func (h *hosted) hasItsFile(who access.User, id string) {
	h.t.Helper()
	v := h.as(who, id)
	if a := v.post(v.root+dataPage, nil); a.status == http.StatusNotFound || a.status == http.StatusMethodNotAllowed {
		return
	}
	v.comesTo("the file to be there", isThere)
	h.settled()
}

// onTheDisk is every file that is kept for owners, by its name, with what is in it.
func (h *hosted) onTheDisk() map[string]string {
	h.t.Helper()
	all := map[string]string{}
	entries, err := os.ReadDir(filepath.Join(h.dir, "exports"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
		h.t.Fatal(err)
	}
	for _, e := range entries {
		content, err := os.ReadFile(filepath.Join(h.dir, "exports", e.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue // it was removed since
		}
		if err != nil {
			h.t.Fatal(err)
		}
		all[e.Name()] = string(content)
	}
	return all
}

// aboutFiles is how many emails about a file went out, to anybody.
func aboutFiles(box *postbox.Box) (n int) {
	for _, m := range box.Got() {
		if strings.Contains(m.Raw, "Your export is ready") {
			n++
		}
	}
	return n
}

// ---- its states ----

// TestAnOwnerTakesEverythingAlong: asked for, being made, there, each as it is drawn, and one
// email to whoever asked with the size and the day that the page has.
func TestAnOwnerTakesEverythingAlong(t *testing.T) { // PAY-AC33, PAY-AC41, PAY-R20
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	s.more = 4404019 - len(wholeFile(1)) // 4.2 times 1024 times 1024 in all
	h.becomes(h.mia, h.acme, roles.Owner)
	ada := h.as(h.ada, h.acme)

	general := ada.at("/organization")
	if to := general.link(t, "Data"); to != ada.root+dataPage {
		t.Errorf("PAY-AC33 the tab leads to %q", to)
	}
	page := ada.data()
	page.saysAll(t, "PAY-AC33", "Acme zz-acme", "You are an owner.", "Export everything", "Every form, message, waitlist and rule, as files a spreadsheet can open.")
	page.saysNone(t, "PAY-AC33", isMade, halfway, download, ".zip")
	if to := page.link(t, "General"); to != ada.root+"/admin/organization" {
		t.Errorf("PAY-AC33 the other tab leads to %q", to)
	}

	page = ada.asksForFile(prepare)
	if id := s.half(t); id != h.acme {
		t.Errorf("PAY-AC33 the file is one of %s", id)
	}
	for when, page := range map[string]answer{"right after": page, "opened again": ada.data(), "for the other owner": h.as(h.mia, h.acme).data()} {
		page.saysAll(t, "PAY-AC33 "+when, "Preparing. We email ada@people.example when it is ready. You can leave this page.")
		if page.buttonOf(prepare) != nil || page.hasLink(download) {
			t.Errorf("PAY-AC33 %s: while it is made the page offers it, or another one: %s", when, mainOf(page).reads())
		}
	}
	if n := aboutFiles(box); n != 0 {
		t.Errorf("PAY-AC33 %d emails say it is ready while it is made", n)
	}

	s.end <- nil
	page = ada.comesTo("the file to be there", isThere)
	const name = "acme-zz-acme-2031-12-21.zip"
	page.saysAll(t, "PAY-AC33", name, "4.2 MB, until December 28")
	got := ada.loads(page)
	if want := wholeFile(1) + strings.Repeat("x", s.more); got.body != want {
		t.Errorf("PAY-AC33 the file has %d bytes that begin with %.40q, want %d", len(got.body), got.body, len(want))
	}
	kind, params, err := mime.ParseMediaType(got.header.Get("Content-Disposition"))
	if err != nil || kind != "attachment" || params["filename"] != name || got.header.Get("Content-Type") != "application/zip" {
		t.Errorf("PAY-AC33 the browser is told %v; want a zip that it keeps as %s", got.header, name)
	}
	if keeps := got.header.Get("Cache-Control"); !strings.Contains(keeps, "no-store") {
		t.Errorf("PAY-AC35 a browser or what is between may keep the file: Cache-Control %q", keeps)
	}

	mail := mailTo(t, box, h.ada.Username, 1)
	h.settled()
	if mail.Subject != "Your export is ready" {
		t.Errorf("PAY-AC33 the email is called %q", mail.Subject)
	}
	mail.Says(t, "Your export is ready", "Everything from", "Acme zz-acme", "4.2 MB", "until December 28", download)
	mail.NeverSays(t, ".zip", theFile, "exports/")
	if to := linkAt(t, h.site, mail); to != ada.root+dataPage {
		t.Errorf("PAY-AC41 the email leads to %q, want the page", to)
	}
	h.behind.Round(context.Background())
	h.settled()
	if n := aboutFiles(box); n != 1 || len(lettersTo(box, h.mia.Username)) != 0 {
		t.Errorf("PAY-AC33 %d emails about the file went out, want one, to whoever asked", n)
	}
}

// inTheZip is all that is in a zip: the name of each file, and what it holds.
func inTheZip(t *testing.T, content string) string {
	t.Helper()
	z, err := zip.NewReader(strings.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatalf("PAY-AC34 it is no zip: %v", err)
	}
	var all strings.Builder
	for _, one := range z.File {
		r, err := one.Open()
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(&all, one.Name)
		if _, err := io.Copy(&all, r); err != nil {
			t.Fatal(err)
		}
	}
	return all.String()
}

// TestTheFileIsThatOfItsOrganization: with nothing in place of what makes it, it opens, and has
// the words of Acme and none of Boxworks.
func TestTheFileIsThatOfItsOrganization(t *testing.T) { // PAY-AC34, PAY-AC33
	t.Parallel()
	h, _ := exports(t, nil)
	h.puts()
	h.hides()
	ada := h.as(h.ada, h.acme)
	all := inTheZip(t, ada.loads(ada.makesFile(nil)).body)
	for _, want := range []string{"Quotes zz-acme", "About zz-acme", "Offer zz-acme", "Launch zz-acme", "News zz-acme", "casino zz-acme", h.ada.Username, h.mia.Username} {
		if !strings.Contains(all, want) {
			t.Errorf("PAY-AC34 the file has no %q", want)
		}
	}
	if strings.Contains(all, "zz-box") || strings.Contains(all, "Boxworks") || strings.Contains(all, h.ben.Username) {
		t.Error("PAY-AC34 the file has something of Boxworks")
	}
	if found := keptBack.FindString(all); found != "" {
		t.Errorf("PAY-AC34 the file has %q of what waits or is over the allowance", found)
	}
}

// TestNobodyWaitsWhileAFileIsMade: visitors write, a form is deleted, and other pages open, while
// one moment of the organization is held. It isn't closed under it either, however long it takes.
func TestNobodyWaitsWhileAFileIsMade(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	s := inSteps()
	var reads atomic.Value
	s.reads = func(moment *store.Whole) error {
		forms, err := moment.Forms()
		reads.Store(fmt.Sprint(len(forms), err))
		return err
	}
	h, _ := exports(t, s)
	h.addsForm(h.acme, store.Form{ID: "gone-soon", Name: "Gone soon"})
	ada := h.as(h.ada, h.acme)
	ada.asksForFile(prepare)
	s.half(t)
	thanked(t, "a message", soonAnswered(t, "a visitor who writes", func() answer { return writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-during") }))
	thanked(t, "a sign-up", soonAnswered(t, "a visitor who signs up", func() answer { return writes(t, h, 1, "/w/zz-acme-w", chrome, "email=zz-during@example.org") }))
	must(t, soonAnswered(t, "a form that is deleted", func() answer { return ada.post(ada.root+"/admin/forms/gone-soon/delete", nil) }), http.StatusFound)
	must(t, soonAnswered(t, "a page of another organization", func() answer { return h.as(h.ben, h.box).get(rootOf(h.box) + "/admin/forms") }), http.StatusOK)
	if n := h.has(h.acme, "submissions", "zz-during"); n != 1 {
		t.Errorf("PAY-AC33 a message that came while the file is made is there %d times", n)
	}
	h.later(time.Hour)
	h.orgs.CloseIdle()
	s.end <- nil
	ada.comesTo("the file to be there", isThere)
	if got := reads.Load(); got != "2 <nil>" {
		t.Errorf("E20 after an hour what makes the file reads %v, want the two forms of the moment in which it began", got)
	}
}

// TestTwoOwnersMakeOneFile: both press at the same moment, and again while it is made.
func TestTwoOwnersMakeOneFile(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	h.becomes(h.mia, h.acme, roles.Owner)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	done := make(chan answer, 2)
	for v, page := range map[*visitor]answer{ada: ada.data(), mia: mia.data()} {
		path, form := v.fills(page, prepare, nil)
		go func() { done <- v.post(path, form) }()
	}
	for range 2 {
		if a := support.Within(t, answersSoon, done, "the answer to an owner"); a.status != http.StatusSeeOther {
			t.Errorf("PAY-AC33 an owner is answered %d", a.status)
		}
	}
	s.half(t)
	must(t, ada.post(ada.root+dataPage, nil), http.StatusSeeOther) // a page that was open since before
	asked := regexp.MustCompile(`We email (\S+) when`).FindStringSubmatch(ada.data().reads())
	if asked == nil || !strings.Contains(mia.data().reads(), asked[0]) {
		t.Fatalf("PAY-AC33 the two are told %q and %q, want one name", mainOf(ada.data()).reads(), mainOf(mia.data()).reads())
	}
	s.end <- nil
	for _, v := range []*visitor{ada, mia} {
		if got := v.loads(v.comesTo("the file to be there", isThere)).body; got != wholeFile(1) {
			t.Errorf("PAY-AC33 an owner gets %q", got)
		}
	}
	mailTo(t, box, asked[1], 1)
	h.settled()
	if n := s.begun.Load(); n != 1 || aboutFiles(box) != 1 || len(h.onTheDisk()) != 1 {
		t.Errorf("PAY-AC33 %d files were made, %d emails sent and %d files kept; want one each", n, aboutFiles(box), len(h.onTheDisk()))
	}
}

// TestTheOldFileStaysUntilTheNewOneIsThere, and where the new one fails.
func TestTheOldFileStaysUntilTheNewOneIsThere(t *testing.T) { // PAY-AC33, PAY-AC35
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	ada := h.as(h.ada, h.acme)
	ada.makesFile(s)
	h.later(48 * time.Hour)
	ada = h.as(h.ada, h.acme)

	page := ada.asksForFile(prepareNew)
	s.half(t)
	page.saysAll(t, "PAY-AC33", isMade, "until December 28")
	if got := ada.loads(page).body; got != wholeFile(1) {
		t.Errorf("PAY-AC33 while a new one is made the old one is %q", got)
	}
	s.end <- syscall.ENOSPC
	page = ada.comesTo("the page to say that it failed", func(a answer) bool { return strings.Contains(a.reads(), halfway) })
	if got := ada.loads(page).body; got != wholeFile(1) {
		t.Errorf("PAY-AC33 after a new one that failed the old one is %q", got)
	}
	ada.asksForFile(onceMore)
	s.half(t)
	s.end <- nil
	page = ada.comesTo("the new file to be there", func(a answer) bool { return isThere(a) && strings.Contains(a.reads(), "until December 30") })
	page.saysAll(t, "PAY-AC33", "2031-12-23.zip")
	page.saysNone(t, "PAY-AC33", halfway, "December 28")
	if got := ada.loads(page).body; got != wholeFile(3) {
		t.Errorf("PAY-AC33 the new file is %q", got)
	}
	mailTo(t, box, h.ada.Username, 2)
	h.settled()
	if kept := h.onTheDisk(); len(kept) != 1 || aboutFiles(box) != 2 {
		t.Errorf("PAY-AC33 %d files are kept and %d emails went out, want the new one, and one for each that is there", len(kept), aboutFiles(box))
	}
}

// TestTheServiceMakesTwoFilesAtATime: a third is asked for at once, and begun when there is room.
func TestTheServiceMakesTwoFilesAtATime(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	s := inSteps()
	h, _ := exports(t, s)
	who := map[string]access.User{h.acme: h.ada, h.box: h.ben, h.organizationOf(h.jon, "Of Jon"): h.jon, h.organizationOf(h.mia, "Of Mia"): h.mia}
	for id, one := range who {
		h.as(one, id).asksForFile(prepare).saysAll(t, "PAY-AC33", isMade)
	}
	made := map[string]int{s.half(t): 1, s.half(t): 1}
	for id := range who { // the others wait, and say what the rest say
		h.as(who[id], id).data().saysAll(t, "PAY-AC33", isMade)
	}
	for range 2 {
		s.end <- nil
		made[s.half(t)]++
	}
	s.end <- nil
	s.end <- nil
	for id, one := range who {
		h.as(one, id).comesTo("each to have its file", isThere)
	}
	if s.most.Load() != 2 || len(made) != 4 || s.begun.Load() != 4 {
		t.Errorf("E20 at most %d files were made at a time, for %d organizations, %d in all; want 2, 4 and 4", s.most.Load(), len(made), s.begun.Load())
	}
}

// ---- what goes wrong ----

// TestAFileThatFailedSaysSo: no part of it is left or can be had, nobody is told that it is
// ready, visitors go on writing, and the next try works.
func TestAFileThatFailedSaysSo(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	const plenty = 1 << 50
	for what, tt := range map[string]struct {
		begins bool // whether any of the file is written
		ends   error
		before func(t *testing.T, h *hosted, free *atomic.Uint64)
		mended func(t *testing.T, h *hosted, free *atomic.Uint64)
	}{
		"the disk is full halfway": {begins: true, ends: fmt.Errorf("write: %w", syscall.ENOSPC)},
		"something can't be read":  {begins: true, ends: errors.New("a page of the database is damaged")},
		"a bug":                    {begins: true, ends: errBug},
		"too little room to begin": {
			before: func(_ *testing.T, _ *hosted, free *atomic.Uint64) { free.Store(1) },
			mended: func(_ *testing.T, _ *hosted, free *atomic.Uint64) { free.Store(plenty) },
		},
		"no folder for it": {
			before: func(t *testing.T, h *hosted, _ *atomic.Uint64) {
				if err := os.WriteFile(filepath.Join(h.dir, "exports"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			},
			mended: func(t *testing.T, h *hosted, _ *atomic.Uint64) {
				if err := os.Remove(filepath.Join(h.dir, "exports")); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var free atomic.Uint64
			free.Store(plenty)
			s := inSteps()
			h, box := exports(t, s, func(d *hostedDeps) {
				d.room = func(string) (uint64, error) { return free.Load(), nil }
				d.takeOut = func(ctx context.Context, w io.Writer, m *service.Main, id string, own *store.Store) error {
					err := s.write(ctx, w, m, id, own)
					if errors.Is(err, errBug) {
						panic(err)
					}
					return err
				}
			})
			if tt.before != nil {
				tt.before(t, h, &free)
			}
			ada := h.as(h.ada, h.acme)
			ada.asksForFile(prepare)
			if tt.begins {
				s.half(t)
				s.end <- tt.ends
			}
			page := ada.comesTo("the page to say that it failed", func(a answer) bool { return strings.Contains(a.reads(), halfway) })
			page.saysNone(t, "PAY-AC33", isMade, ".zip", download)
			h.settled()
			if n := s.begun.Load(); n > 0 != tt.begins {
				t.Errorf("E20 %d files were begun", n)
			}
			if left := h.onTheDisk(); len(left) != 0 || aboutFiles(box) != 0 {
				t.Errorf("PAY-AC33 of a file that failed there is %q left, and %d emails say that it is there", left, aboutFiles(box))
			}
			if a := ada.get(ada.root + theFile); strings.Contains(a.body, "half of") {
				t.Errorf("PAY-AC33 half of a file can be had: %q", a.body)
			}
			thanked(t, "a visitor", writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-after"))
			if n := h.has(h.acme, "submissions", "zz-after"); n != 1 {
				t.Errorf("PAY-AC33 afterwards a message is there %d times", n)
			}

			if tt.mended != nil {
				tt.mended(t, h, &free)
			}
			ada.asksForFile(onceMore)
			s.half(t)
			s.end <- nil
			if got := ada.loads(ada.comesTo("the file to be there", isThere)).body; got != wholeFile(s.begun.Load()) {
				t.Errorf("PAY-AC33 the second try gives %q", got)
			}
		})
	}
}

var errBug = errors.New("a bug")

// TestAStopHalfwayIsNotForEver: the program is told to stop, or is killed, while a file is made.
// After the next start it is made anew. A stop that was asked for says nothing of the file, and
// happens as often as somebody likes; what broke off by itself twice is not begun a third time,
// and the page says that it stopped halfway. No part of a file is left.
func TestAStopHalfwayIsNotForEver(t *testing.T) { // PAY-AC33, E20, review 8
	t.Parallel()
	const stop, kill = "stop", "kill"
	for how, ends := range map[string][]string{
		"told to stop":              {stop, stop, stop, stop},
		"killed":                    {kill, kill},
		"killed once, among stops":  {stop, kill, stop, stop},
		"killed twice, among stops": {stop, kill, stop, kill},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s := inSteps()
			h, box := exports(t, s)
			h.as(h.ada, h.acme).asksForFile(prepare)
			s.half(t)
			kills := 0
			for i, end := range ends {
				s = inSteps()
				if end == kill {
					kills++
					h = h.onAFolderLike(h.dir, withExports(s, box))
				} else {
					h.startsAgain(withExports(s, box))
				}
				h.behind.Start()
				page := h.as(h.ada, h.acme).comesTo(fmt.Sprintf("the page to say what became of it after end %d", i+1), func(a answer) bool {
					return len(s.came) > 0 || !strings.Contains(a.reads(), isMade)
				})
				if kills < 2 {
					if len(s.came) == 0 {
						t.Fatalf("PAY-AC33 after end %d, by itself %d times, the file is not made anew: %s", i+1, kills, mainOf(page).reads())
					}
					s.half(t)
					h.as(h.ada, h.acme).data().saysAll(t, "PAY-AC33", isMade)
					continue
				}
				if len(s.came) > 0 {
					t.Fatal("PAY-AC33 a file that was cut off twice is begun a third time by itself")
				}
				page.saysAll(t, "PAY-AC33", halfway)
			}
			thanked(t, "a visitor", writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-after"))
			ada := h.as(h.ada, h.acme)
			if kills == 2 {
				support.Comes(t, "nothing to be left of the file that was cut off", func() (any, bool) { left := h.onTheDisk(); return left, len(left) == 0 })
				ada.asksForFile(onceMore)
				s.half(t)
			}
			s.end <- nil
			if got := ada.loads(ada.comesTo("the file to be there", isThere)).body; got != wholeFile(1) {
				t.Errorf("PAY-AC33 after the start the file is %q", got)
			}
			mailTo(t, box, h.ada.Username, 1)
			h.settled()
			if n, left := aboutFiles(box), h.onTheDisk(); n != 1 || len(left) != 1 {
				t.Errorf("PAY-AC33 %d emails say that it is ready, and there are %d files; want one each", n, len(left))
			}
		})
	}
}

// TestAFileInNobodysHandIsNotForEver: at the start the database can't say which files are to be
// made, so nobody makes them. Whoever opens the page then, or asks for one, gets a file all the
// same, and is not told for ever that it is being made.
func TestAFileInNobodysHandIsNotForEver(t *testing.T) { // PAY-AC33, E20, review 2
	t.Parallel()
	for how, then := range map[string]func(t *testing.T, ada *visitor){
		"the page is opened": func(t *testing.T, ada *visitor) {
			page := ada.data()
			for _, button := range []string{onceMore, prepare} {
				if page.buttonOf(button) != nil {
					ada.asksForFile(button)
					break
				}
			}
		},
		"one is asked for": func(t *testing.T, ada *visitor) { // by a page that was open since before
			must(t, ada.post(ada.root+dataPage, nil), http.StatusSeeOther)
		},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s := inSteps()
			h, box := exports(t, s)
			h.as(h.ada, h.acme).asksForFile(prepare)
			s.half(t)
			s = inSteps()
			s.end <- nil // whatever is begun from here on goes through
			s.end <- nil
			h.startsAgain(withExports(s, box))
			q := dbfail.Watch(t, h.main.DB())
			refused := 0
			q.During(func(int) bool {
				if !strings.Contains(string(debug.Stack()), "(*Exports).Recover") {
					return false
				}
				refused++
				return true
			}, h.behind.Start)
			if refused == 0 || s.begun.Load() != 0 {
				t.Fatalf("%d reads of the start were refused and %d files are begun, so this tests nothing", refused, s.begun.Load())
			}
			ada := h.as(h.ada, h.acme)
			then(t, ada)
			if got := ada.loads(ada.comesTo("the file to be there", isThere)).body; got != wholeFile(1) {
				t.Errorf("PAY-AC33 after such a start the file is %q", got)
			}
			mailTo(t, box, h.ada.Username, 1)
			h.settled()
			if n := s.begun.Load(); n != 1 || aboutFiles(box) != 1 || len(h.onTheDisk()) != 1 {
				t.Errorf("PAY-AC33 %d files were begun, %d emails sent and %d files kept; want one each", n, aboutFiles(box), len(h.onTheDisk()))
			}
		})
	}
}

// TestAFileInSomebodysHandNeverCountsAsStopped: from the moment in which one is asked for until it
// is there, whoever looks is told that it is being made, and whoever asks begins no second one.
func TestAFileInSomebodysHandNeverCountsAsStopped(t *testing.T) { // PAY-AC33, E20, review 2
	t.Parallel()
	const rounds = 40
	var begun atomic.Int64
	h, _ := exports(t, nil)
	all := ofservice.NewExports(ofservice.ExportOptions{Main: h.main, Orgs: h.orgs, Work: h.work, Dir: h.dir, Accounts: &ofservice.Accounts{},
		TakeOut: func(_ context.Context, w io.Writer, _ *service.Main, _ string, _ *store.Store) error {
			_, err := fmt.Fprint(w, wholeFile(begun.Add(1)))
			return err
		}})
	over := make(chan struct{})
	var looking sync.WaitGroup
	defer looking.Wait()
	defer sync.OnceFunc(func() { close(over) })()
	for range 4 {
		looking.Go(func() {
			for {
				select {
				case <-over:
					return
				default:
				}
				if is, err := all.Of(h.acme); err != nil || is.Failed {
					t.Errorf("PAY-AC33 while files are made and nothing fails the page says %+v, %v", is, err)
					return
				}
			}
		})
	}
	for round := range int64(rounds) {
		var asking sync.WaitGroup
		for range 4 {
			asking.Go(func() {
				if err := all.Ask(h.acme, h.ada.ID); err != nil {
					t.Error(err)
				}
			})
		}
		asking.Wait()
		h.settled()
		if is, err := all.Of(h.acme); err != nil || is.Making != nil || is.Ready == nil {
			t.Fatalf("PAY-AC33 after round %d it stands %+v, %v", round, is, err)
		}
	}
	h.settled()
	if left := h.onTheDisk(); len(left) != 1 {
		t.Errorf("PAY-AC33 %d files are left, want the last one", len(left))
	}
}

// spare is what stays free on the disk beside a file, for the messages that come meanwhile.
const spare = 100 << 20

// sizeOf is how many bytes an organization's database has.
func (h *hosted) sizeOf(id string) (bytes uint64) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		size, err := store.Size(s)
		if err != nil {
			h.t.Fatal(err)
		}
		bytes = uint64(size)
	})
	return bytes
}

// TestTwoFilesDoNotCountOnTheSameRoom: the disk has enough for either, and not for both. The
// second says that it failed, before any of it is written, until the first is done or has failed.
func TestTwoFilesDoNotCountOnTheSameRoom(t *testing.T) { // PAY-AC33, E20, review 5
	t.Parallel()
	for what, end := range map[string]error{"the first is made": nil, "the first fails": syscall.ENOSPC} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := inSteps()
			var free atomic.Uint64
			h, _ := exports(t, s, func(d *hostedDeps) { d.room = func(string) (uint64, error) { return free.Load(), nil } })
			one, two := h.sizeOf(h.acme), h.sizeOf(h.box)
			free.Store(max(one, two) + spare + min(one, two)/2)
			ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
			ada.asksForFile(prepare)
			s.half(t)
			ben.asksForFile(prepare)
			ben.comesTo("the second to say that it failed", func(a answer) bool { return len(s.came) > 0 || strings.Contains(a.reads(), halfway) }).
				saysAll(t, "E20 with room for one of the two", halfway)
			if n := s.begun.Load(); n != 1 {
				t.Fatalf("E20 %d files are written with room for one", n)
			}
			s.end <- end
			ada.comesTo("the first to be over", func(a answer) bool { return !strings.Contains(a.reads(), isMade) })
			h.settled()
			ben.asksForFile(onceMore)
			s.half(t)
			s.end <- nil
			ben.comesTo("the second to be there", isThere)
		})
	}
}

// TestWhatIsWrittenIsNotAskedForAgain: of a file that is being made only the rest still needs
// room. What of it is on the disk is gone from what is free already.
func TestWhatIsWrittenIsNotAskedForAgain(t *testing.T) { // E20, review 5
	t.Parallel()
	s := inSteps()
	var free atomic.Uint64
	h, _ := exports(t, s, func(d *hostedDeps) { d.room = func(string) (uint64, error) { return free.Load(), nil } })
	one, two := h.sizeOf(h.acme), h.sizeOf(h.box)
	s.first = int(2 * one)
	free.Store(1 << 50)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	ada.asksForFile(prepare)
	s.half(t)
	free.Store(two + spare + min(one, two)/2) // and not once more what the first has written
	ben.asksForFile(prepare)
	page := ben.comesTo("the second to be written, or to fail", func(a answer) bool { return len(s.came) > 0 || strings.Contains(a.reads(), halfway) })
	if strings.Contains(page.reads(), halfway) {
		t.Fatal("E20 there is room for the second, and it fails: what the first has written is counted once more")
	}
	s.end <- nil
	s.end <- nil
	ada.comesTo("the first to be there", isThere)
	ben.comesTo("the second to be there", isThere)
}

// ---- its email ----

// holdsLetters is a mailbox that gets the email about a file and says nothing until it is let go,
// before the service ends, and what says that it got one.
func holdsLetters(t *testing.T) (box *postbox.Box, got chan struct{}, letGo func()) {
	t.Helper()
	over := make(chan struct{})
	got = make(chan struct{}, 10)
	box = postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if strings.Contains(m.Raw, "Your export is ready") {
			got <- struct{}{}
			<-over
			return "451 later"
		}
		return ""
	}})
	return box, got, sync.OnceFunc(func() { close(over) })
}

// killed is the next start after a kill while the service waits for a mail server, and does
// nothing else: no organization is written to while the folder is copied.
func (h *hosted) killed(change func(*hostedDeps)) *hosted {
	h.t.Helper()
	if err := h.orgs.Close(); err != nil {
		h.t.Fatal(err)
	}
	return h.onAFolderLike(h.dir, change)
}

// TestTheEmailThatAKillCutOffGoesOutAfterTheStart: the file is there and noted as ready, and the
// program ends before the mail server took the email. It goes out after the next start, once, and
// to nobody who may not have the file any more, or when there is none.
func TestTheEmailThatAKillCutOffGoesOutAfterTheStart(t *testing.T) { // PAY-AC33, PAY-AC35, review 7
	t.Parallel()
	for what, tt := range map[string]struct {
		change func(h *hosted) error
		want   int
	}{
		"an owner still":    {func(*hosted) error { return nil }, 1},
		"an admin now":      {func(h *hosted) error { return h.main.SetRole(h.acme, h.ada.ID, service.Admin, h.mia.ID) }, 0},
		"its days are over": {func(h *hosted) error { h.later(9 * 24 * time.Hour); return nil }, 0},
		"the file is gone":  {func(h *hosted) error { return os.RemoveAll(filepath.Join(h.dir, "exports")) }, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := inSteps()
			holds, got, letGo := holdsLetters(t)
			defer letGo()
			h, _ := exports(t, s, func(d *hostedDeps) { d.sendsTo(holds) })
			h.becomes(h.mia, h.acme, roles.Owner)
			h.as(h.ada, h.acme).asksForFile(prepare)
			s.half(t)
			s.end <- nil
			support.Within(t, answersSoon, got, "the email to be on its way")

			box := postbox.Open(t)
			h = h.killed(withExports(s, box))
			if err := tt.change(h); err != nil {
				t.Fatal(err)
			}
			h.behind.Start()
			if tt.want > 0 {
				mail := mailTo(t, box, h.ada.Username, 1)
				mail.Says(t, "Your export is ready", "Acme zz-acme", "until December 28", download)
			}
			h.settled()
			h.startsAgain(withExports(s, box))
			h.behind.Start()
			h.settled()
			if n := aboutFiles(box); n != tt.want {
				t.Errorf("PAY-AC33 after two starts %d emails about the file went out, want %d", n, tt.want)
			}
			if n := s.begun.Load(); n != 1 {
				t.Errorf("PAY-AC33 the file was made %d times for its email", n)
			}
		})
	}
}

// TestAnEmailThatWentOutIsNotSentAgain by a start, nor by one after a night.
func TestAnEmailThatWentOutIsNotSentAgain(t *testing.T) { // PAY-AC33, review 7
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	h.as(h.ada, h.acme).makesFile(s)
	mailTo(t, box, h.ada.Username, 1)
	h.settled()
	for range 2 {
		h.startsAgain(withExports(s, box))
		h.behind.Start()
		h.behind.Round(context.Background())
		h.settled()
	}
	if n := aboutFiles(box); n != 1 || !isThere(h.as(h.ada, h.acme).data()) {
		t.Errorf("PAY-AC33 after two more starts %d emails about the one file went out, want one", n)
	}
}

// TestAnEmailThatMayHaveArrivedIsSentOnceMoreAtMost: the program is killed each time while the
// mail server has the email and has not said so.
func TestAnEmailThatMayHaveArrivedIsSentOnceMoreAtMost(t *testing.T) { // PAY-AC33, review 7
	t.Parallel()
	s := inSteps()
	holds, got, letGo := holdsLetters(t)
	defer letGo()
	h, _ := exports(t, s, func(d *hostedDeps) { d.sendsTo(holds) })
	h.as(h.ada, h.acme).asksForFile(prepare)
	s.half(t)
	s.end <- nil
	support.Within(t, answersSoon, got, "the email to be on its way")
	h = h.killed(withExports(s, holds))
	h.behind.Start()
	support.Within(t, answersSoon, got, "the email to be on its way once more")

	box := postbox.Open(t)
	h = h.killed(withExports(s, box))
	h.behind.Start()
	h.settled()
	if n := aboutFiles(box); n != 0 {
		t.Errorf("PAY-AC33 an email that may have arrived twice is sent %d times more", n)
	}
	if page := h.as(h.ada, h.acme).data(); !isThere(page) {
		t.Errorf("PAY-AC33 the file is not there any more: %s", mainOf(page).reads())
	}
}

// TestAFileIsThereWhateverBecomesOfItsEmail: the mail server refuses it, or there is none, and
// then the page promises none.
func TestAFileIsThereWhateverBecomesOfItsEmail(t *testing.T) { // PAY-AC33
	t.Parallel()
	refuses := postbox.Open(t, &postbox.Box{Answer: func(postbox.Mail) string { return "554 not now" }})
	for what, change := range map[string]func(*hostedDeps){
		"refused": func(d *hostedDeps) { d.sendsTo(refuses) }, "no mail server": func(d *hostedDeps) { d.cfg.SMTPHost = "" },
	} {
		s := inSteps()
		h, _ := exports(t, s, change)
		ada := h.as(h.ada, h.acme)
		page := ada.asksForFile(prepare)
		s.half(t)
		page.saysAll(t, "PAY-AC33 "+what, isMade, "You can leave this page.")
		if promised := strings.Contains(page.reads(), "We email"); promised != (what == "refused") {
			t.Errorf("PAY-AC33 %s: the page promises an email: %v", what, promised)
		}
		s.end <- nil
		if got := ada.loads(ada.comesTo("the file to be there", isThere)).body; got != wholeFile(1) {
			t.Errorf("PAY-AC33 %s: the file is %q", what, got)
		}
	}
}

// TestTheLogNamesNobodyWhoIsToldOfAFile: a mail server says the address that it refuses.
func TestTheLogNamesNobodyWhoIsToldOfAFile(t *testing.T) { // PAY-AC33, ORG-AC34
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	var tells telltale
	s := inSteps()
	h, _ := exports(t, s, func(d *hostedDeps) { d.sendsTo(postbox.Open(t, tells.box())) })
	tells.of.Store([]string{h.ada.Username})
	tells.refuses.Store(true)
	log := ownprocess.LogOf(t)
	h.as(h.ada, h.acme).makesFile(s)
	h.settled()
	said := log.String()
	for _, one := range []string{"export", h.acme, unknownThere} {
		if !strings.Contains(said, one) {
			t.Errorf("PAY-AC33 the email about a file was refused, and the log does not say %q: %s", one, said)
		}
	}
	for _, one := range []string{"@", "people.example", acmeName} {
		if strings.Contains(strings.ToLower(said), strings.ToLower(one)) {
			t.Errorf("ORG-AC34 the log has %q in it: %s", one, said)
		}
	}
}

// TestAZipThatTheDiskDoesNotTakeIsNoFile: the disk is full while the real zip is written, at its
// end too, or all is written and can't be kept. It says that it failed, no part is served or
// stays, and the one from before is there still.
func TestAZipThatTheDiskDoesNotTakeIsNoFile(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	type writes func(ctx context.Context, w io.Writer, m *service.Main, id string, own *store.Store) error
	full := func(room int) writes {
		return func(ctx context.Context, w io.Writer, m *service.Main, id string, own *store.Store) error {
			return takeout.Write(ctx, &support.FullDisk{W: w, Left: room}, m, id, own)
		}
	}
	for what, fault := range map[string]writes{
		"full at the first byte": full(0),
		"full halfway":           full(1000),
		// Where in the zip's own list it ends is in internal/takeout: an email that goes out meanwhile
		// makes the next one of another length.
		"full at the last byte": func(ctx context.Context, w io.Writer, m *service.Main, id string, own *store.Store) error {
			var all bytes.Buffer
			if err := takeout.Write(ctx, &all, m, id, own); err != nil {
				return nil // and the test says that it was made
			}
			_, err := io.Copy(&support.FullDisk{W: w, Left: all.Len() - 1}, &all)
			return err
		},
		// Whatever is asked of the file after it fails: to be kept on the disk, and to be closed.
		"not kept": func(ctx context.Context, w io.Writer, m *service.Main, id string, own *store.Store) error {
			err := takeout.Write(ctx, w, m, id, own)
			file, ok := w.(io.Closer)
			if !ok {
				return nil // and the test says that it was made
			}
			return errors.Join(err, file.Close())
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var breaks atomic.Bool
			h, box := exports(t, nil, func(d *hostedDeps) {
				d.takeOut = func(ctx context.Context, w io.Writer, m *service.Main, id string, own *store.Store) error {
					if breaks.Load() {
						return fault(ctx, w, m, id, own)
					}
					return takeout.Write(ctx, w, m, id, own)
				}
			})
			ada := h.as(h.ada, h.acme)
			failed := func(when string) answer {
				t.Helper()
				return ada.comesTo(when+" the page to say that it failed", func(a answer) bool { return strings.Contains(a.reads(), halfway) })
			}
			breaks.Store(true)
			ada.asksForFile(prepare)
			failed("the first time").saysNone(t, "PAY-AC33 "+what, isMade, ".zip", download)
			h.settled()
			if left := h.onTheDisk(); len(left) != 0 || aboutFiles(box) != 0 {
				t.Errorf("PAY-AC33 %s: %d files are left, and %d emails say that it is there", what, len(left), aboutFiles(box))
			}
			if a := ada.get(ada.root + theFile); strings.HasPrefix(a.body, "PK") {
				t.Errorf("PAY-AC33 %s: a part of the zip can be had", what)
			}

			breaks.Store(false)
			ada.asksForFile(onceMore)
			whole := ada.loads(ada.comesTo("the file to be there", isThere)).body
			if _, err := zip.NewReader(strings.NewReader(whole), int64(len(whole))); err != nil {
				t.Errorf("PAY-AC33 %s: the file of the next try is no zip: %v", what, err)
			}
			breaks.Store(true)
			ada.asksForFile(prepareNew)
			if got := ada.loads(failed("with a file there")).body; got != whole {
				t.Errorf("PAY-AC33 %s: the file from before is another now, of %d bytes and not %d", what, len(got), len(whole))
			}
			h.settled()
			if left := h.onTheDisk(); len(left) != 1 {
				t.Errorf("PAY-AC33 %s: there are %d files, want the one from before", what, len(left))
			}
		})
	}
}

// ---- how long, and where ----

// TestAFileIsThereForSevenDays: until the end of the day that the page names, and no longer, also
// where nobody removed it yet. Then the page offers to prepare one, and an old link leads there.
func TestAFileIsThereForSevenDays(t *testing.T) { // PAY-AC35
	t.Parallel()
	s := inSteps()
	h, _ := exports(t, s)
	h.as(h.ada, h.acme).makesFile(s).saysAll(t, "PAY-AC35", "until December 28")
	at := func(day, hour, minute int) *visitor {
		h.clock.Store(time.Date(2031, time.December, day, hour, minute, 0, 0, time.UTC).UnixNano())
		return h.as(h.ada, h.acme)
	}
	at(28, 3, 30)
	h.behind.Round(context.Background())
	h.settled()
	ada := at(28, 23, 59)
	page := ada.data()
	page.saysAll(t, "PAY-AC35", "until December 28")
	if got := ada.loads(page).body; got != wholeFile(1) {
		t.Errorf("PAY-AC35 on its last day the file is %q", got)
	}

	gone := func(when string, v *visitor) {
		t.Helper()
		for _, path := range []string{dataPage, theFile} {
			a := plainly(must(t, v.opens(v.root+path), http.StatusOK))
			if a.path != v.root+dataPage || a.buttonOf(prepare) == nil || a.hasLink(download) || strings.Contains(a.body, "half of") {
				t.Errorf("PAY-AC35 %s %s leads to %s, which says %q; want the page that offers to prepare one", when, path, a.path, mainOf(a).reads())
			}
			a.saysNone(t, "PAY-AC35 "+when, ".zip", halfway)
		}
	}
	gone("the day after, with the file on the disk,", at(29, 0, 1))
	ada = at(29, 3, 30)
	h.behind.Round(context.Background())
	h.settled()
	if left := h.onTheDisk(); len(left) != 0 {
		t.Errorf("PAY-AC35 the night after its last day %d files are left", len(left))
	}
	gone("after that night", ada)
	if got := ada.loads(ada.makesFile(s)).body; got != wholeFile(2) {
		t.Errorf("PAY-AC35 the next one is %q", got)
	}
}

// TestACopyOfTheServiceHasNoFile: it holds everything of an organization once more, and for good.
// After a restore the page offers to prepare one again.
func TestACopyOfTheServiceHasNoFile(t *testing.T) { // PAY-AC35, ORG-AC31
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	h.as(h.ada, h.acme).makesFile(s)
	mailTo(t, box, h.ada.Username, 1)
	h.settled()
	p, backups := h.beside()
	given := h.copies(p, backups)
	if err := filepath.WalkDir(given, func(path string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && !strings.HasSuffix(path, ".db") {
			t.Errorf("PAY-AC35 the copy has %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s = inSteps()
	after := h.onAFolderLike(given, withExports(s, box))
	ada := after.as(after.ada, after.acme)
	for _, path := range []string{dataPage, theFile} {
		a := plainly(must(t, ada.opens(ada.root+path), http.StatusOK))
		if a.path != ada.root+dataPage || a.buttonOf(prepare) == nil || a.hasLink(download) {
			t.Errorf("PAY-AC35 after a restore %s leads to %s: %q", path, a.path, mainOf(a).reads())
		}
	}
	if got := ada.loads(ada.makesFile(s)).body; got != wholeFile(1) {
		t.Errorf("PAY-AC35 after a restore a new file is %q", got)
	}
}

// TestNobodyElseOnTheComputerReadsAFile, while it is made and afterwards.
func TestNobodyElseOnTheComputerReadsAFile(t *testing.T) { // PAY-AC35
	t.Parallel()
	s := inSteps()
	h, _ := exports(t, s)
	ada := h.as(h.ada, h.acme)
	look := func(when string) {
		t.Helper()
		n := 0
		if err := filepath.WalkDir(filepath.Join(h.dir, "exports"), func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			if n++; info.Mode().Perm()&0o077 != 0 {
				t.Errorf("PAY-AC35 %s %s is %v: others may read it", when, path, info.Mode())
			}
			return nil
		}); err != nil || n < 2 {
			t.Errorf("PAY-AC35 %s there are %d files and folders in exports, %v; want the folder and the file", when, n, err)
		}
	}
	ada.asksForFile(prepare)
	s.half(t)
	look("while it is made")
	s.end <- nil
	ada.comesTo("the file to be there", isThere)
	look("afterwards")
}

// ---- who ----

// TestTheFileIsForOwnersAlone: whoever else opens the link of the email, or asks for the file, is
// answered as when there is none.
func TestTheFileIsForOwnersAlone(t *testing.T) { // PAY-AC35, PAY-R20
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	lee, err := h.main.CreateAccount("lee@people.example", theirPassphrase, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	h.joinsAs(lee, h.acme, h.ada, service.Admin)
	others := map[string]*visitor{"an admin": h.as(lee, h.acme), "a member": h.as(h.mia, h.acme), "an owner of another organization": h.as(h.ben, h.acme),
		"somebody of none": h.as(h.jon, h.acme), "nobody who is signed in": h.browser()}
	ask := func() map[string]answer {
		all := map[string]answer{}
		for who, v := range others {
			for _, path := range []string{dataPage, theFile} {
				all[who+" at "+path] = v.get(rootOf(h.acme) + path)
			}
		}
		return all
	}
	before := ask()
	owner := h.as(h.ada, h.acme)
	page := owner.makesFile(s)
	link := linkAt(t, h.site, mailTo(t, box, h.ada.Username, 1))
	if to := page.link(t, download); to != owner.root+theFile {
		t.Fatalf("the file is at %q, so this asks for another address", to)
	}
	for what, now := range ask() {
		if is := sameAnswer(before[what], now); is != "" {
			t.Errorf("PAY-AC35 to %s a file that is there answers otherwise than none: %s", what, is)
		}
		if now.status == http.StatusOK || strings.Contains(now.body, "half of") || strings.Contains(now.body, ".zip") {
			t.Errorf("PAY-AC35 %s is answered %d: %.300q", what, now.status, now.words)
		}
		if strings.HasPrefix(what, "an admin") && (now.status != http.StatusForbidden || !notThisPage.MatchString(now.words) || strings.Contains(now.words, "owners and admins")) {
			t.Errorf("PAY-AC35 an admin is answered %d, and told %q; want that the page is for owners", now.status, mainOf(now).words)
		}
	}
	for who, v := range others {
		if a := v.post(rootOf(h.acme)+dataPage, nil); a.status == http.StatusOK {
			t.Errorf("PAY-AC35 %s asks for another one, and is answered %d", who, a.status)
		}
	}
	h.settled()
	if n := s.begun.Load(); n != 1 {
		t.Errorf("PAY-AC35 %d files were begun, want that of the owner alone", n)
	}

	// Signed out, the link leads to the sign-in, and on to the page for an owner.
	for email, gets := range map[string]bool{h.ada.Username: true, lee.Username: false} {
		v := h.browser()
		signIn := must(t, v.opens(link), http.StatusOK)
		signIn.saysNone(t, "PAY-AC35", ".zip", "Export everything")
		a := v.lands(v.press(signIn, "Sign in", typing{"Email": email, "Password": theirPassphrase}))
		if a.hasLink(download) != gets || strings.Contains(a.body, ".zip") != gets {
			t.Errorf("PAY-AC35 %s signs in through the link of the email and is shown the file: %v, want %v (%s)", email, !gets, gets, mainOf(a).reads())
		}
	}
}

// TestWhoIsNoOwnerAnyMoreGetsNothing: whoever asked became an admin, or left, while the file was
// made. The owner who is left finds it, and is not told of what somebody else asked for.
func TestWhoIsNoOwnerAnyMoreGetsNothing(t *testing.T) { // PAY-AC35, PAY-AC33
	t.Parallel()
	for how, goes := range map[string]func(h *hosted) error{
		"an admin now": func(h *hosted) error { return h.main.SetRole(h.acme, h.mia.ID, service.Admin, h.ada.ID) },
		"out of it":    func(h *hosted) error { return h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID) },
	} {
		s := inSteps()
		h, box := exports(t, s)
		h.becomes(h.mia, h.acme, roles.Owner)
		mia := h.as(h.mia, h.acme)
		mia.asksForFile(prepare)
		s.half(t)
		if err := goes(h); err != nil {
			t.Fatal(err)
		}
		s.end <- nil
		ada := h.as(h.ada, h.acme)
		if got := ada.loads(ada.comesTo("the file to be there", isThere)).body; got != wholeFile(1) {
			t.Errorf("PAY-AC35 %s: the owner gets %q", how, got)
		}
		h.settled()
		if n := aboutFiles(box); n != 0 {
			t.Errorf("PAY-AC35 %s: %d emails about the file went out, want none", how, n)
		}
		for _, path := range []string{dataPage, theFile} {
			if a := mia.get(mia.root + path); a.status == http.StatusOK || strings.Contains(a.body, "half of") || strings.Contains(a.body, ".zip") {
				t.Errorf("PAY-AC35 %s: whoever asked is answered %d at %s", how, a.status, path)
			}
		}
	}
}

// TestNobodyIsPromisedAnEmailThatDoesNotCome: whoever asked is no owner any more. The page says
// that the file is being made, and neither who asked nor that anybody is told.
func TestNobodyIsPromisedAnEmailThatDoesNotCome(t *testing.T) { // PAY-AC33, PAY-AC35, review 3
	t.Parallel()
	for how, goes := range map[string]func(h *hosted) error{
		"an admin now": func(h *hosted) error { return h.main.SetRole(h.acme, h.mia.ID, service.Admin, h.ada.ID) },
		"a member now": func(h *hosted) error { return h.main.SetRole(h.acme, h.mia.ID, service.Member, h.ada.ID) },
		"out of it":    func(h *hosted) error { return h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID) },
	} {
		s := inSteps()
		h, _ := exports(t, s)
		h.becomes(h.mia, h.acme, roles.Owner)
		h.as(h.mia, h.acme).asksForFile(prepare).saysAll(t, "PAY-AC33", "We email "+h.mia.Username)
		s.half(t)
		if err := goes(h); err != nil {
			t.Fatal(err)
		}
		page := h.as(h.ada, h.acme).data()
		page.saysAll(t, "PAY-AC33 "+how, "Preparing. You can leave this page.")
		page.saysNone(t, "PAY-AC35 "+how, "We email", h.mia.Username)
		s.end <- nil
		h.as(h.ada, h.acme).comesTo("the file to be there", isThere)
	}
}

// TestTheSettingsSayWhoCanExport: an admin has no such tab, and reads whom to ask. A member is
// told nothing of it.
func TestTheSettingsSayWhoCanExport(t *testing.T) { // PAY-AC33
	t.Parallel()
	h, _ := exports(t, nil)
	const onlyOne, some = "Only the owner can export everything or delete the organization. The owner is ada@people.example.", "Only an owner can export everything or delete the organization."
	h.everyRole(func(role roles.Role, v *visitor) {
		page := plainly(v.at("/organization"))
		if page.hasLink("Data") != (role == roles.Owner) || strings.Contains(page.body, dataPage) != (role == roles.Owner) {
			t.Errorf("PAY-AC33 for %s there is a tab \"Data\": %v", role, page.hasLink("Data"))
		}
		if role == roles.Admin {
			page.saysAll(t, "PAY-AC33 an admin", onlyOne)
		} else {
			page.saysNone(t, "PAY-AC33 "+string(role), "export everything")
		}
	})
	h.joinsAs(h.jon, h.acme, h.ada, service.Owner)
	h.becomes(h.mia, h.acme, roles.Admin)
	plainly(h.as(h.mia, h.acme).at("/organization")).saysAll(t, "PAY-AC33 an admin with two owners", some, h.ada.Username, h.jon.Username)
}

// TestAnInstallHasNoExportOfAnOrganization: neither its pages nor its folder.
func TestAnInstallHasNoExportOfAnOrganization(t *testing.T) { // PAY-AC42, ORG-AC29
	t.Parallel()
	r, _, _ := public(t, nil)
	v := admin(t, r)
	for _, path := range []string{dataPage, theFile} {
		if a := v.get(path); a.status != http.StatusNotFound {
			t.Errorf("PAY-AC42 %s of an install answers %d, want 404", path, a.status)
		}
	}
	if a := v.post(dataPage, nil); a.status != http.StatusNotFound {
		t.Errorf("PAY-AC42 a post to %s of an install answers %d, want 404", dataPage, a.status)
	}
	must(t, v.get("/admin"), http.StatusOK).saysNone(t, "PAY-AC42", "Export everything")
}

// TestTwoFilesAreNamedApart: that of an organization whose name has no letter from A to Z has a
// name too, which every computer keeps.
func TestTwoFilesAreNamedApart(t *testing.T) { // PAY-AC34, PAY-AC33
	t.Parallel()
	kept := regexp.MustCompile(`^[^\\/:*?"<>|\x00-\x1f\x{202a}-\x{202e}\x{2066}-\x{2069}. -][^\\/:*?"<>|\x00-\x1f\x{202a}-\x{202e}\x{2066}-\x{2069}]{0,80}-?2031-12-21\.zip$`)
	for _, name := range []string{"شركة الصناديق", "a/b:c*", "...", "CON", strings.Repeat("Größe ", 10)[:59], `"; filename="x.exe`} {
		s := inSteps()
		h, _ := exports(t, s)
		if _, err := h.main.DB().Exec("UPDATE organizations SET name = ? WHERE id = ?", name, h.acme); err != nil {
			t.Fatal(err)
		}
		ada := h.as(h.ada, h.acme)
		got := ada.loads(ada.makesFile(s))
		_, params, err := mime.ParseMediaType(got.header.Get("Content-Disposition"))
		if err != nil || !kept.MatchString(params["filename"]) {
			t.Errorf("PAY-AC33 the file of %q is kept as %q, %v (%s)", name, params["filename"], err, got.header.Get("Content-Disposition"))
		}
	}
}
