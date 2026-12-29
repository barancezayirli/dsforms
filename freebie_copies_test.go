package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A copy of an install has its freebies, however large that makes it, and can be put back (T41 of
// phase 4). One organization's copy is in hosted_freebie_test.go, the command's in internal/cli and
// the file with everything in internal/takeout.

const putBackAt = "/admin/backups/import"

func TestAnInstallPutBackGivesAsBefore(t *testing.T) { // ACT-AC39
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Quote")
	content := someBytes(tenMegabytes)
	givesFile(t, s, "f1", "Größe.pdf", content)
	givesLink(t, s, "f2", "https://boxworks.example/guide", "The box guide")
	_, path, _ := isGiven(t, r, 1, "f1", elif)
	_, link, _ := isGiven(t, r, 2, "f2", elif)
	copied := must(t, admin(t, r).get("/admin/backups/export"), http.StatusOK)

	elsewhere, there := testRouter(t)
	aForm(t, there, "f1", "Of another install")
	givesFile(t, there, "f1", "theirs.pdf", []byte("theirs"))
	kind, body := uploadOf(t, []byte(copied.body))
	if a := admin(t, elsewhere).saves(putBackAt, kind, body); a.status != http.StatusFound || !strings.Contains(a.to, "/admin/login") {
		t.Fatalf("ACT-AC39 the copy is not put back: %d to %q", a.status, a.to)
	}
	v := newVisitor(t, elsewhere)
	if a := v.get(path); !strings.Contains(a.words, "Größe.pdf") {
		t.Errorf("ACT-AC39 put back, the page of a key from before says %q", a.words)
	}
	isDownload(t, "ACT-AC39 put back, the file of a key from before", v.get(path+"/file"), "Größe.pdf", content)
	if a := v.get(link); !slices.Equal(hrefs(a, "Open"), []string{"https://boxworks.example/guide"}) {
		t.Errorf("ACT-AC39 put back, the page of a link from before says %q", a.words)
	}
	if _, at, page := isGiven(t, elsewhere, 3, "f1", elif); at == path || !strings.Contains(page.words, "Größe.pdf") {
		t.Errorf("ACT-AC39 who comes after it lands on %q, which says %q", at, page.words)
	}
}

// aBigCopy is a file of more than 100 MB that a restore takes: forms that each give 10 MB.
func aBigCopy(t *testing.T) (path string, size int64) {
	t.Helper()
	_, s := testRouter(t)
	content := someBytes(tenMegabytes)
	for i := range 11 {
		id := fmt.Sprint("big", i)
		aForm(t, s, id, id)
		givesFile(t, s, id, id+".pdf", content)
	}
	path = filepath.Join(t.TempDir(), "big.db")
	if _, err := s.DB().Exec("VACUUM INTO ?", path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 105<<20 {
		t.Fatalf("the copy has %d bytes, so this tests nothing", info.Size())
	}
	return path, info.Size()
}

// seen calls look after each megabyte that is read.
type seen struct {
	io.Reader
	read int64
	look func(read int64)
}

func (s *seen) Read(p []byte) (int, error) {
	n, err := s.Reader.Read(p)
	was := s.read
	if s.read += int64(n); was>>20 != s.read>>20 {
		s.look(s.read)
	}
	return n, err
}

// TestACopyOfMoreThanAHundredMegabytesIsPutBack without being held in memory or in the folder of
// passing files, while messages come in; and one that breaks off leaves nothing. It looks at the
// memory of the whole program, so nothing runs beside it.
func TestACopyOfMoreThanAHundredMegabytesIsPutBack(t *testing.T) { // ACT-AC39, design §2
	path, size := aBigCopy(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	owner := admin(t, r)
	folder := filepath.Dir(value(t, s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'"))
	head, tail := around(chosen("file", "backup.db", ""))
	was, before := everything(t, s), under(t, folder)

	sends := func(until int64, look func(read int64)) answer {
		t.Helper()
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		var body io.Reader = io.MultiReader(strings.NewReader(head), file, strings.NewReader(tail))
		if until < size {
			body = cutOff{io.LimitReader(body, until)}
		}
		return owner.saves(putBackAt, inPartsType, &seen{Reader: body, look: look})
	}
	a := sends(104<<20, func(int64) {})
	if a.status != http.StatusFound || a.to != "/admin/backups" {
		t.Errorf("ACT-AC39 a copy that breaks off: %d to %q, want the page of the backups", a.status, a.to)
	}
	if page := owner.get("/admin/backups"); !strings.Contains(page.body, "notice-error") {
		t.Errorf("ACT-AC39 a copy that breaks off, and the page says %q", mainOf(page).words)
	}
	if now := under(t, folder); !slices.Equal(now, before) {
		t.Errorf("ACT-AC39 a copy that broke off leaves %q, and before there was %q", now, before)
	}
	if now := everything(t, s); now != was {
		t.Errorf("ACT-AC39 a copy that broke off changed %s to %s", was, now)
	}

	start, most, n := heap(), int64(0), 0
	a = sends(size, func(read int64) {
		if read>>20%8 != 0 {
			return
		}
		most = max(most, heap()-start)
		if found := under(t, temp); len(found) != 1 {
			t.Errorf("ACT-AC39 after %d MB files appear in the folder of passing files: %q", read>>20, found[1:])
		}
		n++
		if _, a := fillsIn(t, r, n, "f1", chrome, elif); a.status != http.StatusFound {
			t.Errorf("ACT-AC39 after %d MB of the copy a message is answered %d", read>>20, a.status)
		}
	})
	if most > 8<<20 {
		t.Errorf("ACT-AC39 while a copy of %d MB is read %d MB more are in use, want at most 8", size>>20, most>>20)
	}
	if n < 10 {
		t.Errorf("ACT-AC39 only looked %d times: the copy was not read to its end", n)
	}
	if a.status != http.StatusFound || !strings.Contains(a.to, "/admin/login") {
		t.Fatalf("ACT-AC39 a copy of %d MB is not put back: %d to %q", size>>20, a.status, a.to)
	}
	if forms := value(t, s.DB(), "SELECT count(*) FROM freebies WHERE size = 10485760"); forms != "11" {
		t.Errorf("ACT-AC39 put back, %s forms give their 10 MB, want 11", forms)
	}
	_, path, _ = isGiven(t, r, 90, "big7", elif)
	isDownload(t, "ACT-AC39 a freebie of a large copy", newVisitor(t, r).get(path+"/file"), "big7.pdf", someBytes(tenMegabytes))
	if now := under(t, folder); !slices.Equal(now, before) {
		t.Errorf("ACT-AC39 put back, there is %q beside the database, and before %q", now, before)
	}
}

// TestNothingSaysThatACopyMayHaveAHundredMegabytes, now that it may have any size.
func TestNothingSaysThatACopyMayHaveAHundredMegabytes(t *testing.T) { // ACT-AC39, design §2
	t.Parallel()
	r, _ := testRouter(t)
	says := map[string]string{"the page of the backups": must(t, admin(t, r).get("/admin/backups"), http.StatusOK).words}
	for _, page := range []string{"README.md", "docs/operations.md"} {
		says[page] = contentOf(t, page)
	}
	for where, words := range says {
		for _, m := range regexp.MustCompile(`(?i)[^.]*\b100 ?MB\b[^.]*`).FindAllString(words, -1) {
			if !regexp.MustCompile(`(?i)\bfree\b|\broom\b`).MatchString(m) {
				t.Errorf("ACT-AC39 %s says %q", where, strings.TrimSpace(m))
			}
		}
	}
}

// TestACopyWithoutRoomIsRefusedBeforeItIsRead: three times its size and 100 MB more have to be
// free, so that messages still find room while it is put back.
func TestACopyWithoutRoomIsRefusedBeforeItIsRead(t *testing.T) { // ACT-AC39, design §2
	t.Parallel()
	var free uint64
	var trouble error
	var asked []string
	r, s := testRouterWith(t, func(d *serverDeps) {
		d.room = func(dir string) (uint64, error) {
			asked = append(asked, dir)
			return free, trouble
		}
	})
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "list.pdf", someBytes(tenMegabytes))
	owner := admin(t, r)
	copied := []byte(must(t, owner.get("/admin/backups/export"), http.StatusOK).body)
	folder := filepath.Dir(value(t, s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'"))
	was, before := everything(t, s), under(t, folder)
	const mega = 1 << 20
	needs := uint64(3*len(copied) + 100*mega)

	refused := func(where string, length int64, mayRead int64) {
		t.Helper()
		kind, upload := uploadOf(t, copied)
		body := &feed{t: t, head: upload.String(), length: length}
		if length > 0 {
			body.length = int64(upload.Len())
		}
		a := owner.saves(putBackAt, kind, body)
		if a.status != http.StatusFound || a.to != "/admin/backups" {
			t.Errorf("ACT-AC39 %s: %d to %q, want the page of the backups", where, a.status, a.to)
		}
		if body.read > mayRead {
			t.Errorf("ACT-AC39 %s: %d bytes of it are read before the refusal", where, body.read)
		}
		page := owner.get("/admin/backups")
		if !strings.Contains(page.body, "notice-error") || !regexp.MustCompile(`(?i)\b(room|space|free)\b`).MatchString(page.words) ||
			!regexp.MustCompile(`\d+(\.\d+)? (MB|GB)`).MatchString(notices(page)) || !strings.Contains(page.words, "unchanged") {
			t.Errorf("ACT-AC39 %s: the page does not say how much room is missing, and that nothing changed: %q", where, notices(page))
		}
		if now := everything(t, s); now != was {
			t.Errorf("ACT-AC39 %s: it changed %s to %s", where, was, now)
		}
		if now := under(t, folder); !slices.Equal(now, before) {
			t.Errorf("ACT-AC39 %s: beside the database is %q, and before %q", where, now, before)
		}
	}
	for what, room := range map[string]uint64{"no room at all": 0, "room for the copy alone": uint64(len(copied)) + mega, "room for three times it": uint64(3*len(copied)) + mega, "nearly enough": needs - mega} {
		free = room
		refused(what, 1, mostRead)
	}
	free = 50 * mega
	refused("no room, for one that does not say how long it is", -1, int64(2*len(copied)))
	whole := func(dir string) string { // on a Mac the folder of a test has two names
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		return real
	}
	if len(asked) == 0 || slices.ContainsFunc(asked, func(dir string) bool { return whole(dir) != whole(folder) }) {
		t.Errorf("ACT-AC39 the room is asked of %q, want of the folder of the database %q", asked, folder)
	}
	// Nobody is told that there is no room where that can't be read, and nothing is lost.
	trouble = errors.New("zz-disk")
	kind, upload := uploadOf(t, copied)
	if a := owner.saves(putBackAt, kind, upload); a.status == http.StatusFound && a.to == "/admin/backups" {
		if page := owner.get("/admin/backups"); strings.Contains(page.body, "zz-disk") || everything(t, s) != was {
			t.Errorf("ACT-AC39 the free room can't be read, and the page says %q", notices(page))
		}
		owner = admin(t, r)
	} else {
		owner = admin(t, r) // it was put back, and everybody is signed out
	}
	trouble, free = nil, needs+mega
	kind, upload = uploadOf(t, copied)
	if a := owner.saves(putBackAt, kind, upload); a.status != http.StatusFound || !strings.Contains(a.to, "/admin/login") {
		t.Errorf("ACT-AC39 with room enough the copy is not put back: %d to %q", a.status, a.to)
	}
	if got := givenBy(t, s, "f1"); !strings.HasPrefix(got, "list.pdf|") {
		t.Errorf("ACT-AC39 put back, the form gives %.100q", got)
	}
}
