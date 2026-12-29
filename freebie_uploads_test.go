package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Files of freebies that are being uploaded, each of which lies beside the database until it is
// saved (T41 of phase 4): how many at once, the room they take on the disk, and that nothing is
// left however one ends. The numbers are those of the task.

const (
	uploadsOfOne = 2 // organization of the service
	uploadsOfAll = 8
	aFile        = 3 << 20 // is how large one is here
	// aPart is how much of it has come where the rest is waited for.
	aPart   = 64 << 10
	noPlace = `(?i)\btry again in a moment\b`
	noRoom  = `(?i)\b(room|space)\b`
)

// anUpload is the page of a freebie as a browser sends it, with the file where it is drawn: before
// the words of the email. first ends within the file.
func anUpload(name string, holds []byte) (first, rest string) {
	words := wordsOfIt("file")
	_, body := inParts(append([]entry{words[0], chosen("file", name, string(holds))}, words[1:]...)...)
	at := min(strings.Index(body, "\r\n\r\n"+string(holds[:min(len(holds), 16)]))+aPart, len(body))
	return body[:at], body[at:]
}

// sendsLong is a post of the visitor's that says how long it is.
func (v *visitor) sendsLong(path, kind string, long int, body io.Reader) answer {
	v.t.Helper()
	req := httptest.NewRequest("POST", site+path, body)
	req.ContentLength = int64(long)
	for name, value := range map[string]string{"Content-Type": kind, "Origin": site, "Sec-Fetch-Site": "same-origin"} {
		req.Header.Set(name, value)
	}
	return v.send(req)
}

// uploads begins to send a file, from a tab of its own, and returns once the rest is waited for.
func (v *visitor) uploads(path, name string, holds []byte) *partSent {
	v.t.Helper()
	first, rest := anUpload(name, holds)
	return v.uploadsPart(path, name, first, strings.NewReader(rest), len(first)+len(rest))
}

func (v *visitor) uploadsPart(path, name, first string, rest io.Reader, long int) *partSent {
	v.t.Helper()
	tab := v.twin()
	return sendsPart(v.t, "the upload of "+name, strings.NewReader(first), rest, func(body io.Reader) answer {
		return tab.sendsLong(path, inPartsType, long, body)
	})
}

// uploadsWhole sends all of it at once.
func (v *visitor) uploadsWhole(path, name string, holds []byte) answer {
	v.t.Helper()
	first, rest := anUpload(name, holds)
	return v.twin().sendsLong(path, inPartsType, len(first)+len(rest), strings.NewReader(first+rest))
}

// lieAside is how many files lie beside the databases of a folder.
func lieAside(t *testing.T, folder string) int {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(folder, sqlfile.PutAside))
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

// isSaved fails unless an upload was taken.
func isSaved(t *testing.T, what string, a answer) {
	t.Helper()
	if a.status != http.StatusFound || !strings.HasSuffix(a.to, "/freebie") {
		t.Errorf("ACT-AC32 %s: %d to %q %.300q, want it saved", what, a.status, a.to, mainOf(a).words)
	}
}

// isPutOff fails unless an upload was answered with its page, which says so and has what was typed.
func isPutOff(t *testing.T, what string, a answer, says string) {
	t.Helper()
	if a.to != "" || !strings.Contains(a.body, "</html>") {
		t.Errorf("ACT-AC32 %s: %d to %q, want the page", what, a.status, a.to)
		return
	}
	if !regexp.MustCompile(says).MatchString(mainOf(a).words) {
		t.Errorf("ACT-AC32 %s: the page does not say %s: %q", what, says, mainOf(a).words)
	}
	for _, typed := range []string{"Your price list", "Hello {{name}}, here it is."} {
		if !strings.Contains(a.body, typed) {
			t.Errorf("ACT-AC32 %s: %q was typed, and is gone from the page", what, typed)
		}
	}
}

// ofForm is the page of the freebie of a form.
func ofForm(form string) string { return "/admin/forms/" + form + "/freebie" }

// givesNow is what a form of an organization gives.
func (h *hosted) givesNow(id, form string) (got string) {
	h.t.Helper()
	h.in(id, func(s *store.Store) { got = givenBy(h.t, s, form) })
	return got
}

// TestAnOrganizationUploadsTwoFilesAtOnce: of a third nothing is put aside, its page says to try
// again and has what was typed, and once one of the two is over it is taken. Whatever has no file
// is saved as ever, and so are the files of others.
func TestAnOrganizationUploadsTwoFilesAtOnce(t *testing.T) { // ACT-AC32, E3
	t.Parallel()
	h := theService(t, nil)
	h.hasFreebies(true)
	for _, form := range []string{"f1", "f2", "f3"} {
		h.addsForm(h.acme, store.Form{ID: form, Name: "Contact"})
	}
	h.addsForm(h.box, store.Form{ID: "f9", Name: "Contact"})
	h.gives(h.acme, "f3", "old.pdf", []byte("the old one"))
	folder := filepath.Dir(h.file(h.acme))
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	at := func(form string) string { return ada.root + ofForm(form) }

	var both []*partSent
	for n := range uploadsOfOne {
		both = append(both, ada.uploads(at(fmt.Sprintf("f%d", n+1)), "one.pdf", someBytes(aFile+n)))
	}
	if n := lieAside(t, folder); n != uploadsOfOne {
		t.Fatalf("ACT-AC32 of %d uploads %d files lie aside", uploadsOfOne, n)
	}
	third := ada.uploads(at("f3"), "three.pdf", someBytes(aFile))
	if n := lieAside(t, folder); n != uploadsOfOne {
		t.Errorf("ACT-AC32 of a third upload at once something is put aside: %d files are", n)
	}
	before := h.givesNow(h.acme, "f3")
	isPutOff(t, "a third upload at once", third.ends(nil), noPlace)
	kind, body := typedFreebie("three.pdf", "a list") // its words come first here
	isPutOff(t, "a third upload at once, with its words before it", ada.twin().saves(at("f3"), kind, strings.NewReader(body)), noPlace)
	if now := h.givesNow(h.acme, "f3"); now != before {
		t.Errorf("ACT-AC32 a third upload at once is put off, and the form gives %.100q", now)
	}

	kind, body = typedFreebie("", "")
	isSaved(t, "the words alone beside two uploads", ada.twin().saves(at("f3"), kind, strings.NewReader(body)))
	if now := h.givesNow(h.acme, "f3"); !strings.HasPrefix(now, "old.pdf||Your price list|") {
		t.Errorf("ACT-AC32 the words alone were saved, and the form gives %.100q", now)
	}
	isSaved(t, "a link, with a file still chosen, beside two uploads", ada.twin().saves(at("f3"), inPartsType, asOnThePage(t, "link", "big.pdf", aFile, "https://boxworks.example/guide", "", "S", "T")))
	h.gives(h.acme, "f3", "old.pdf", []byte("the old one"))
	isSaved(t, "an upload to another organization", ben.uploadsWhole(ben.root+ofForm("f9"), "guide.pdf", someBytes(aFile)))
	if _, a := fillsIn(t, h, 1, "f3", chrome, elif); a.status != http.StatusFound {
		t.Errorf("ACT-AC32 beside two uploads a message is answered %d", a.status)
	}

	isSaved(t, "the first of two uploads", both[0].ends(nil))
	third = ada.uploads(at("f3"), "three.pdf", someBytes(aFile))
	if n := lieAside(t, folder); n != uploadsOfOne {
		t.Errorf("ACT-AC32 one of two uploads is over, and with the next one %d files lie aside", n)
	}
	isPutOff(t, "again a third one", ada.uploadsWhole(at("f1"), "four.pdf", someBytes(aFile)), noPlace)
	isSaved(t, "the second of two uploads", both[1].ends(nil))
	isSaved(t, "the third, begun once one was over", third.ends(nil))
	if now := h.givesNow(h.acme, "f3"); !strings.HasPrefix(now, "three.pdf|") {
		t.Errorf("ACT-AC32 the third was sent again, and the form gives %.100q", now)
	}
	if n := lieAside(t, folder); n != 0 {
		t.Errorf("ACT-AC32 every upload is over, and %d files lie aside", n)
	}
}

// TestAnInstallHasNoNumberOfUploads: whoever runs it is alone on its disk, whose room is asked.
func TestAnInstallHasNoNumberOfUploads(t *testing.T) { // ACT-AC32
	t.Parallel()
	r, s := testRouter(t)
	owner := admin(t, r)
	var all []*partSent
	for n := range uploadsOfOne + 2 {
		form := fmt.Sprintf("f%d", n+1)
		aForm(t, s, form, "Contact")
		all = append(all, owner.uploads(ofForm(form), form+".pdf", someBytes(200<<10)))
	}
	for n, one := range all {
		isSaved(t, fmt.Sprintf("upload %d of four at once", n+1), one.ends(nil))
	}
}

// TestTheServiceHasEightUploadsAtOnce, of all its organizations.
func TestTheServiceHasEightUploadsAtOnce(t *testing.T) { // ACT-AC32, E3
	t.Parallel()
	h := theService(t, nil)
	h.hasFreebies(true)
	kim, err := h.main.CreateAccount("kim@people.example", theirPassphrase, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	type owner struct {
		*visitor
		at string
	}
	var five []owner
	gives := func(who access.User, id, form string) {
		h.addsForm(id, store.Form{ID: form, Name: "Contact"})
		v := h.as(who, id)
		five = append(five, owner{v, v.root + ofForm(form)})
	}
	gives(h.ada, h.acme, "o1")
	gives(h.ben, h.box, "o2")
	for n, who := range []access.User{h.mia, h.jon, kim} { // each may have one
		one, err := h.main.CreateOrganization(fmt.Sprint("Number ", n+3), who.ID)
		if err != nil {
			t.Fatal(err)
		}
		gives(who, one.ID, fmt.Sprint("o", n+3))
	}
	folder := filepath.Dir(h.file(h.acme))
	var all []*partSent
	for n := range uploadsOfAll {
		o := five[n/uploadsOfOne]
		all = append(all, o.uploads(o.at, fmt.Sprintf("list-%d.pdf", n), someBytes(200<<10)))
	}
	fifth := five[4]
	ninth := fifth.uploads(fifth.at, "ninth.pdf", someBytes(200<<10))
	if n := lieAside(t, folder); n != uploadsOfAll {
		t.Errorf("ACT-AC32 with a ninth upload at once %d files lie aside, want %d", n, uploadsOfAll)
	}
	isPutOff(t, "the first upload of an organization, while others have eight", ninth.ends(nil), noPlace)
	if _, a := fillsIn(t, h, 1, "o5", chrome, "message=zz"); a.status != http.StatusFound {
		t.Errorf("ACT-AC32 beside eight uploads a message is answered %d", a.status)
	}
	isSaved(t, "the first of eight", all[0].ends(nil))
	isSaved(t, "an upload once one of eight is over", fifth.uploadsWhole(fifth.at, "ninth.pdf", someBytes(200<<10)))
	for n, one := range all[1:] {
		isSaved(t, fmt.Sprintf("upload %d of eight", n+2), one.ends(nil))
	}
}

// ---- the room on the disk ----

// toTheNearest is how exactly leastRoom finds it.
const toTheNearest = aPart

// leastRoom is how much has to be free so that a file is taken: more than is kept free beside it.
func leastRoom(t *testing.T, free *atomic.Uint64, isTaken func() answer) uint64 {
	t.Helper()
	low, high := uint64(spare), uint64(spare+100<<20)
	for _, tc := range []struct {
		free  uint64
		taken bool
	}{{low, false}, {high, true}} {
		free.Store(tc.free)
		if a := isTaken(); (a.status == http.StatusFound) != tc.taken {
			t.Fatalf("ACT-AC32 with %d MB free a file of %d MB is answered %d %.200q; taken it has to be: %v", tc.free>>20, aFile>>20, a.status, mainOf(a).words, tc.taken)
		}
	}
	for high-low > toTheNearest {
		half := (low + high) / 2
		if free.Store(half); isTaken().status == http.StatusFound {
			high = half
		} else {
			low = half
		}
	}
	return high
}

// giver is somebody who can upload a file for a form, on a disk with so much room.
type giver struct {
	routes http.Handler
	*visitor
	at     string // the page
	folder string
	free   *atomic.Uint64
	gives  func() string
}

// givers are one on the service and one on an install.
func givers(t *testing.T) map[string]func(t *testing.T) giver {
	t.Helper()
	return map[string]func(t *testing.T) giver{
		"the service": func(t *testing.T) giver {
			free := &atomic.Uint64{}
			h := theService(t, func(d *hostedDeps) { d.room = func(string) (uint64, error) { return free.Load(), nil } })
			h.hasFreebies(true)
			h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
			h.gives(h.acme, "f1", "old.pdf", []byte("the old one"))
			v := h.as(h.ada, h.acme)
			return giver{h, v, v.root + itsFreebie, filepath.Dir(h.file(h.acme)), free, func() string { return h.givesNow(h.acme, "f1") }}
		},
		"an install": func(t *testing.T) giver {
			free := &atomic.Uint64{}
			r, s := testRouterWith(t, func(d *serverDeps) { d.room = func(string) (uint64, error) { return free.Load(), nil } })
			aForm(t, s, "f1", "Contact")
			givesFile(t, s, "f1", "old.pdf", []byte("the old one"))
			folder := filepath.Dir(value(t, s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'"))
			return giver{r, admin(t, r), itsFreebie, folder, free, func() string { return givenBy(t, s, "f1") }}
		},
	}
}

// TestAFileWithoutRoomIsRefusedAndMessagesStillComeIn: what is kept free for messages is not for
// files. Nothing of one is put aside, whether it says how long it is or not.
func TestAFileWithoutRoomIsRefusedAndMessagesStillComeIn(t *testing.T) { // ACT-AC32, design §2, E34
	t.Parallel()
	for where, made := range givers(t) {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			g := made(t)
			before := g.gives()
			first, rest := anUpload("new.pdf", someBytes(aFile))
			for what, free := range map[string]uint64{"nothing": 0, "what is kept for messages": spare, "nearly enough": spare + aFile - 1<<20} {
				for said, long := range map[string]int{"says its length": len(first) + len(rest), "does not say its length": -1} {
					if what == "nearly enough" && long < 0 {
						continue // how much of it is read before that is seen is open
					}
					where := fmt.Sprintf("with %s free, an upload that %s", what, said)
					g.free.Store(free)
					one := g.uploadsPart(g.at, "new.pdf", first, strings.NewReader(rest), long)
					if n := lieAside(t, g.folder); n != 0 {
						t.Errorf("ACT-AC32 %s: %d files are put aside", where, n)
					}
					isPutOff(t, where, one.ends(nil), noRoom)
					if now := g.gives(); now != before {
						t.Errorf("ACT-AC32 %s: the form gives %.100q", where, now)
					}
				}
				if _, a := fillsIn(t, g.routes, 1, "f1", chrome, elif); a.status != http.StatusFound {
					t.Errorf("ACT-AC32 with %s free a message is answered %d", what, a.status)
				}
			}
			kind, body := typedFreebie("", "")
			isSaved(t, "the words alone, without room", g.saves(g.at, kind, strings.NewReader(body)))
			g.free.Store(1 << 40)
			isSaved(t, "with room", g.uploadsWhole(g.at, "new.pdf", someBytes(aFile)))
			if now := g.gives(); !strings.HasPrefix(now, "new.pdf|") {
				t.Errorf("ACT-AC32 with room, the form gives %.100q", now)
			}
		})
	}
}

// TestAFileThatIsPutOffSaysWhyHoweverLargeItIs: also where it is so large that it is not read to its end.
func TestAFileThatIsPutOffSaysWhyHoweverLargeItIs(t *testing.T) { // ACT-AC32, design E34, N2
	t.Parallel()
	saysWhy := func(t *testing.T, g giver, why string) {
		t.Helper()
		before, aside := g.gives(), lieAside(t, g.folder)
		for _, mega := range []int64{5, 39, 45} {
			a := g.twin().saves(g.at, inPartsType, asOnThePage(t, "file", "big.pdf", mega<<20, "", "", "My words", "My text"))
			said := mainOf(a).words
			if a.to != "" || !strings.Contains(a.body, "</html>") {
				t.Errorf("ACT-AC32 N2 a file of %d MB is answered %d to %q, want the page", mega, a.status, a.to)
				continue
			}
			if !regexp.MustCompile(why).MatchString(said) || regexp.MustCompile(brokeOff).MatchString(said) {
				t.Errorf("ACT-AC32 N2 a file of %d MB is put off, and the page does not say %s alone: %q", mega, why, said)
			}
			if now, n := g.gives(), lieAside(t, g.folder); now != before || n != aside {
				t.Errorf("ACT-AC32 N2 a file of %d MB is put off, %d more lie aside, and the form gives %.100q", mega, n-aside, now)
			}
		}
	}
	for where, made := range givers(t) {
		t.Run(where+", without room", func(t *testing.T) {
			t.Parallel()
			g := made(t)
			g.free.Store(spare)
			saysWhy(t, g, noRoom)
		})
	}
	t.Run("the service, beside two others", func(t *testing.T) {
		t.Parallel()
		g := givers(t)["the service"](t)
		g.free.Store(1 << 40)
		var both []*partSent
		for n := range uploadsOfOne {
			both = append(both, g.uploads(g.at, "one.pdf", someBytes(aFile+n)))
		}
		saysWhy(t, g, noPlace)
		for _, one := range both {
			isSaved(t, "one of the two others", one.ends(nil))
		}
	})
}

// TestAnUploadAndACopyThatIsPutBackCountTheRoomOnce, on an install whose disk has enough for either
// and not for both. The second is refused, whichever it is, until the first is over.
func TestAnUploadAndACopyThatIsPutBackCountTheRoomOnce(t *testing.T) { // ACT-AC32, ACT-AC39, design §2
	t.Parallel()
	g := givers(t)["an install"](t)
	holds := someBytes(aFile)
	g.free.Store(1 << 40)
	isSaved(t, "the file that the copy has", g.uploadsWhole(g.at, "list.pdf", holds))
	kind, copied := uploadOf(t, []byte(must(t, g.get("/admin/backups/export"), http.StatusOK).body))
	least := leastRoom(t, g.free, func() answer { return g.uploadsWhole(g.at, "new.pdf", holds) })
	g.free.Store(max(least, uint64(spare+3*copied.Len()+1<<20)))
	first, rest := copied.String()[:aPart], copied.String()[aPart:]
	putsBack := func() *partSent {
		tab := g.twin()
		return sendsPart(t, "a copy that is put back", strings.NewReader(first), strings.NewReader(rest), func(body io.Reader) answer {
			return tab.sendsLong(putBackAt, kind, copied.Len(), body)
		})
	}

	back := putsBack()
	isPutOff(t, "an upload while a copy is put back", g.uploadsWhole(g.at, "new.pdf", holds), noRoom)
	if a := back.ends(io.ErrUnexpectedEOF); a.to != "/admin/backups" {
		t.Errorf("ACT-AC39 a copy that broke off is answered %d to %q", a.status, a.to)
	}
	one := g.uploads(g.at, "new.pdf", holds)
	if n := lieAside(t, g.folder); n != 1 {
		t.Fatalf("ACT-AC32 the copy is over, and of an upload %d files lie aside", n)
	}
	if a := g.twin().sendsLong(putBackAt, kind, copied.Len(), strings.NewReader(first+rest)); a.to != "/admin/backups" {
		t.Errorf("ACT-AC39 while a file is uploaded a copy is put back for which there is no room: %d to %q", a.status, a.to)
	}
	isSaved(t, "the upload", one.ends(nil))
	if a := putsBack().ends(nil); !strings.Contains(a.to, "/admin/login") {
		t.Errorf("ACT-AC39 the upload is over, and the copy is not put back: %d to %q", a.status, a.to)
	}
}

// TestOrganizationsCountTheRoomOfOneDiskOnce: the disk of the service has room for the upload of one
// of them, and not for two; nor for one beside the file of everything that another has made.
func TestOrganizationsCountTheRoomOfOneDiskOnce(t *testing.T) { // ACT-AC32, PAY-AC33, E20
	t.Parallel()
	var free atomic.Uint64
	s := inSteps()
	h, _ := exports(t, s, func(d *hostedDeps) { d.room = func(string) (uint64, error) { return free.Load(), nil } })
	h.hasFreebies(true)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsForm(h.box, store.Form{ID: "f9", Name: "Contact"})
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	its, hers, holds := ben.root+ofForm("f9"), ada.root+ofForm("f1"), someBytes(aFile)
	least := leastRoom(t, &free, func() answer { return ben.uploadsWhole(its, "guide.pdf", holds) })
	free.Store(least)

	one := ada.uploads(hers, "list.pdf", holds)
	isPutOff(t, "an upload, with room for one of two organizations", ben.uploadsWhole(its, "guide.pdf", holds), noRoom)
	isSaved(t, "the first", one.ends(nil))
	isSaved(t, "the second, once the first is over", ben.uploadsWhole(its, "guide.pdf", holds))

	size := h.sizeOf(h.acme)
	if size < 4*toTheNearest {
		t.Fatalf("the database of Acme has %d bytes, too few for this test", size)
	}
	free.Store(max(least, size+spare+toTheNearest))
	ada.asksForFile(prepare)
	s.half(t)
	isPutOff(t, "an upload while the file of everything is made", ben.uploadsWhole(its, "guide.pdf", holds), noRoom)
	s.end <- nil
	ada.comesTo("the file to be there", isThere)
	h.settled()
	isSaved(t, "an upload once that file is there", ben.uploadsWhole(its, "guide.pdf", holds))
}

// TestAnUploadHasItsRoomBesideTheFileOfEverything: the upload of one organization is under way, and
// on the same disk the file of everything of another fails that has no room beside it. It is
// made once the upload is over.
func TestAnUploadHasItsRoomBesideTheFileOfEverything(t *testing.T) { // PAY-AC33, ACT-AC32, E20
	t.Parallel()
	var free atomic.Uint64
	s := inSteps()
	h, _ := exports(t, s, func(d *hostedDeps) { d.room = func(string) (uint64, error) { return free.Load(), nil } })
	h.hasFreebies(true)
	h.addsForm(h.box, store.Form{ID: "f9", Name: "Contact"})
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	its, holds := ben.root+ofForm("f9"), someBytes(aFile)
	least := leastRoom(t, &free, func() answer { return ben.uploadsWhole(its, "guide.pdf", holds) })
	free.Store(max(least, h.sizeOf(h.acme)+spare+toTheNearest)) // enough for either

	one := ben.uploads(its, "guide.pdf", holds)
	ada.asksForFile(prepare)
	ada.comesTo("the file of everything to be written, or to fail", func(a answer) bool { return len(s.came) > 0 || strings.Contains(a.reads(), halfway) })
	if n := s.begun.Load(); n != 0 {
		t.Errorf("E20 a file is uploaded, and the file of everything is written with room for one of the two")
		s.end <- nil
	}
	isSaved(t, "the upload", one.ends(nil))
	if s.begun.Load() > 0 {
		return
	}
	h.settled()
	ada.asksForFile(onceMore)
	s.half(t)
	s.end <- nil
	ada.comesTo("the file to be there", isThere)
}

// ---- how an upload ends ----

// aBug is the rest of a body whose reading is a bug.
type aBug struct{}

func (aBug) Read([]byte) (int, error) { panic(errBug) }

// TestHoweverAnUploadEndsNothingIsLeftOfIt: twice in each way, on a disk that has room for two.
// Nothing lies aside then, and two others find their place and their room.
func TestHoweverAnUploadEndsNothingIsLeftOfIt(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	holds := someBytes(aFile)
	first, rest := anUpload("new.pdf", holds)
	long := len(first) + len(rest)
	one := func(rest io.Reader, how error, saved bool) func(t *testing.T, g giver) {
		return func(t *testing.T, g giver) {
			var both []*partSent
			for range uploadsOfOne {
				both = append(both, g.uploadsPart(g.at, "new.pdf", first, rest, long))
			}
			if n := lieAside(t, g.folder); n != uploadsOfOne {
				t.Fatalf("ACT-AC32 of two uploads %d files lie aside", n)
			}
			for _, one := range both {
				if a := one.ends(how); (a.status == http.StatusFound) != saved {
					t.Errorf("ACT-AC32 it is answered %d to %q", a.status, a.to)
				}
			}
		}
	}
	whole := func(name string, holds []byte) func(t *testing.T, g giver) {
		return func(t *testing.T, g giver) {
			for range uploadsOfOne + 1 {
				if a := g.uploadsWhole(g.at, name, holds); a.to != "" || a.status >= 500 {
					t.Errorf("ACT-AC32 %s is answered %d to %q, want why it is not taken", name, a.status, a.to)
				}
			}
		}
	}
	for how, ends := range map[string]func(t *testing.T, g giver){
		"it breaks off":          one(nil, io.ErrUnexpectedEOF, false),
		"its time is up":         one(nil, os.ErrDeadlineExceeded, false),
		"it ends before its end": one(strings.NewReader(""), nil, false),
		"a bug":                  one(aBug{}, nil, false),
		"it is a program":        whole("setup.exe", holds),
		"it is empty":            whole("new.pdf", nil),
		"it is too large":        whole("new.pdf", someBytes(tenMegabytes+1)),
		"the disk takes no more": nil,
		"it is saved":            nil,
		"the form is not there":  nil,
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			g := givers(t)["the service"](t)
			h := g.routes.(*hosted)
			h.addsForm(h.acme, store.Form{ID: "f2", Name: "Contact"})
			least := leastRoom(t, g.free, func() answer { return g.uploadsWhole(g.at, "new.pdf", holds) })
			g.free.Store(1 << 40)
			switch how {
			case "it is saved":
				for range uploadsOfOne + 1 {
					isSaved(t, "an upload", g.uploads(g.at, "new.pdf", holds).ends(nil))
				}
			case "the disk takes no more":
				h.in(h.acme, func(s *store.Store) {
					if _, err := s.DB().Exec("CREATE TRIGGER zz_full BEFORE INSERT ON freebie_files BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END"); err != nil {
						t.Fatal(err)
					}
				})
				for range uploadsOfOne + 1 {
					if a := g.uploadsWhole(g.at, "new.pdf", holds); a.status == http.StatusFound {
						t.Errorf("ACT-AC32 the disk takes nothing, and the upload is answered %d to %q", a.status, a.to)
					}
				}
				h.in(h.acme, func(s *store.Store) {
					if _, err := s.DB().Exec("DROP TRIGGER zz_full"); err != nil {
						t.Fatal(err)
					}
				})
			case "the form is not there":
				for range uploadsOfOne + 1 {
					if a := g.uploadsWhole(g.root+ofForm("never-was"), "new.pdf", holds); a.status != http.StatusNotFound {
						t.Errorf("ACT-AC32 an upload for a form that never was is answered %d", a.status)
					}
				}
			default:
				ends(t, g)
			}
			if n := lieAside(t, g.folder); n != 0 {
				t.Errorf("ACT-AC32 %s, and %d files lie aside", how, n)
			}
			g.free.Store(2*least - spare) // what each takes, and once what is kept free
			var both []*partSent
			for n := range uploadsOfOne {
				both = append(both, g.uploads(g.root+ofForm(fmt.Sprintf("f%d", n+1)), "next.pdf", holds))
			}
			if n := lieAside(t, g.folder); n != uploadsOfOne {
				t.Errorf("ACT-AC32 %s, and of the next two uploads %d files lie aside: their place or their room is not given back", how, n)
			}
			g.free.Store(1 << 40)
			isPutOff(t, "a third one beside the next two", g.uploadsWhole(g.at, "third.pdf", holds), noPlace)
			for _, one := range both {
				isSaved(t, how+", and the next one", one.ends(nil))
			}
		})
	}
}

// TestAnUploadThatTakesTooLongGivesItsPlaceBack: two that stop halfway are told after ten minutes,
// by the program's own clock. Until then a third is put off.
func TestAnUploadThatTakesTooLongGivesItsPlaceBack(t *testing.T) { // ACT-AC32, F7
	t.Parallel()
	aFolderOfTwo(t, t.TempDir()) // what every test shares is made by the real clock
	shippedTemplates(t)
	onAClockThatStands(t, func(t *testing.T) {
		h := theService(t, nil)
		h.hasFreebies(true)
		h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
		folder := filepath.Dir(h.file(h.acme))
		ada := h.as(h.ada, h.acme)
		connect := overPipes(t, h)
		first, rest := anUpload("new.pdf", someBytes(aFile))
		sends := func(stops bool, body ...string) <-chan wasTold {
			return slowPost{path: ada.root + itsFreebie, kind: inPartsType, says: []string{ada.cookies(), "Origin: " + site, "Sec-Fetch-Site: same-origin"},
				body: body, stops: stops}.sends(connect())
		}
		var both []<-chan wasTold
		for range uploadsOfOne {
			both = append(both, sends(true, first))
		}
		support.Passes(9 * time.Minute)
		if n := lieAside(t, folder); n != uploadsOfOne {
			t.Fatalf("ACT-AC32 of two uploads that stopped halfway %d files lie aside after nine minutes", n)
		}
		if got := <-sends(false, first+rest); got.status == http.StatusFound || !regexp.MustCompile(noPlace).MatchString(got.text) {
			t.Errorf("ACT-AC32 beside two uploads that stopped halfway a third is answered %d, %v; want that it is put off", got.status, got.err)
		}
		for _, came := range both {
			got := <-came
			if got.err != nil || !strings.Contains(got.text, "took too long") || got.answered < 10*time.Minute || got.answered > 10*time.Minute+5*time.Second {
				t.Errorf("ACT-AC32 an upload that stopped halfway hears %d, %v after %v; want after ten minutes that it took too long", got.status, got.err, got.answered)
			}
		}
		if n := lieAside(t, folder); n != 0 {
			t.Errorf("ACT-AC32 two uploads took too long, and %d files lie aside", n)
		}
		for range uploadsOfOne + 1 {
			if got := <-sends(false, first+rest); got.status != http.StatusFound || got.err != nil {
				t.Errorf("ACT-AC32 two uploads took too long, and the next one is answered %d, %v", got.status, got.err)
			}
		}
	})
}

// TestAStopLeavesNoUploadAside: over real connections, with two that don't end.
func TestAStopLeavesNoUploadAside(t *testing.T) { // ACT-AC32, F7
	// Not beside others, which would have this time too.
	was := stopWithin
	stopWithin = "1s"
	t.Cleanup(func() { stopWithin = was })
	h := theService(t, nil)
	h.hasFreebies(true)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	folder := filepath.Dir(h.file(h.acme))
	ada := h.as(h.ada, h.acme)
	at, stops, ended := isServed(t, h)
	first, rest := anUpload("new.pdf", someBytes(aFile))
	for range uploadsOfOne {
		begins(t, at, ada.root+itsFreebie, inPartsType, first+rest, ada.cookies(), "Origin: "+site, "Sec-Fetch-Site: same-origin")
	}
	aside := func(want int) error {
		return support.Until(fmt.Sprintf("%d files to lie aside", want), func() (bool, string, error) {
			n := lieAside(t, folder)
			return n == want, fmt.Sprint(n, " do"), nil
		})
	}
	if err := aside(uploadsOfOne); err != nil {
		t.Fatal(err)
	}
	stops()
	if err := support.Within(t, longest, ended, "the stop to be over"); err != nil {
		t.Errorf("F7 the stop: %v", err)
	}
	if err := aside(0); err != nil {
		t.Errorf("ACT-AC32 after a stop %v", err)
	}
}
