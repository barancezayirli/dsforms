package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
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
	free := uint64(1 << 40) // while the copy is made, which takes room too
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
	asked = nil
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

// aCopyWithBoth is a copy of an install in which one form gives a file and another a link.
func aCopyWithBoth(t *testing.T) (content []byte) {
	t.Helper()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Quote")
	givesFile(t, s, "f1", "list.pdf", someBytes(600_000))
	givesLink(t, s, "f2", "https://boxworks.example/guide", "The box guide")
	return []byte(must(t, admin(t, r).get("/admin/backups/export"), http.StatusOK).body)
}

// madeSo is a copy after what somebody did to it.
func madeSo(t *testing.T, copied []byte, one support.AFreebie) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "given.db")
	if err := errors.Join(os.WriteFile(path, copied, 0o600), one.Make(path)); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// TestAnInstallTakesNoCopyThatIsWrongAboutAFreebie: what is wrong with each is in support.Freebies.
func TestAnInstallTakesNoCopyThatIsWrongAboutAFreebie(t *testing.T) { // ACT-AC39, F1
	t.Parallel()
	copied := aCopyWithBoth(t)
	r, s := testRouter(t)
	aForm(t, s, "f1", "Of before")
	givesFile(t, s, "f1", "theirs.pdf", []byte("theirs"))
	owner, was := admin(t, r), everything(t, s)
	all := support.Freebies()
	slices.SortStableFunc(all, func(a, b support.AFreebie) int { // those that are put back last
		switch {
		case a.Sound == b.Sound:
			return 0
		case b.Sound:
			return -1
		}
		return 1
	})
	for _, one := range all {
		kind, body := uploadOf(t, madeSo(t, copied, one))
		a := owner.saves(putBackAt, kind, body)
		if one.Sound {
			if a.status != http.StatusFound || !strings.Contains(a.to, "/admin/login") {
				t.Fatalf("ACT-AC39 F1 %s: %d to %q, want it to be put back", one.What, a.status, a.to)
			}
			owner = admin(t, r) // everybody is signed out
			continue
		}
		if a.status != http.StatusFound || a.to != "/admin/backups" {
			t.Fatalf("ACT-AC39 F1 %s: %d to %q, want the page of the backups", one.What, a.status, a.to)
		}
		if says := notices(owner.get("/admin/backups")); !strings.Contains(says, "That file was rejected. Your database is unchanged.") {
			t.Errorf("ACT-AC39 F1 %s: the page says %q", one.What, says)
		}
		if now := everything(t, s); now != was {
			t.Fatalf("ACT-AC39 F1 %s: it is refused, and changed %.2000s to %.2000s", one.What, was, now)
		}
	}
}

// TestAProgramInACopyIsGivenToNobody: the copy is sound, as the list of programs grows; whether it
// is one is asked when it is given.
func TestAProgramInACopyIsGivenToNobody(t *testing.T) { // ACT-AC39, ACT-AC32, F1
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Quote")
	givesFile(t, s, "f1", "list.pdf", someBytes(9))
	givesLink(t, s, "f2", "https://boxworks.example/guide", "The box guide")
	v, path, _ := isGiven(t, r, 1, "f1", elif)
	copied := []byte(must(t, admin(t, r).get("/admin/backups/export"), http.StatusOK).body)
	kind, body := uploadOf(t, madeSo(t, copied, support.AFreebie{What: "a program", Do: "UPDATE freebies SET name = 'setup.exe' WHERE link = ''"}))
	if a := admin(t, r).saves(putBackAt, kind, body); a.status != http.StatusFound || !strings.Contains(a.to, "/admin/login") {
		t.Fatalf("ACT-AC39 F1 a copy with the name of a program: %d to %q, want it to be put back", a.status, a.to)
	}
	if a := v.get(path); !strings.Contains(a.words, notGiven) || strings.Contains(a.words, "setup.exe") {
		t.Errorf("ACT-AC32 F1 whoever has a key sees %q, want that it is no longer given", a.words)
	}
	if a := v.get(path + "/file"); a.status == http.StatusOK || strings.Contains(a.body, string(someBytes(9))) {
		t.Errorf("ACT-AC32 F1 whoever has a key gets the program: %d", a.status)
	}
	next, a := fillsIn(t, r, 2, "f1", chrome, elif)
	if page := next.get(a.to); page.status != http.StatusOK || strings.Contains(page.words, "setup.exe") || !strings.Contains(page.words, came) {
		t.Errorf("ACT-AC32 F1 whoever comes next: %d %q, want thanks and no program", page.status, page.words)
	}
	// One that is called a document is known by its first bytes.
	const program = "MZ\x90\x00zz-ab" // as long as the file was
	kind, body = uploadOf(t, madeSo(t, copied, support.AFreebie{What: "a program called list.pdf", Do: fmt.Sprintf("UPDATE freebie_files SET bytes = x'%x'", program)}))
	if a := admin(t, r).saves(putBackAt, kind, body); a.status != http.StatusFound || !strings.Contains(a.to, "/admin/login") {
		t.Fatalf("ACT-AC39 F1 a copy with a program called list.pdf: %d to %q, want it to be put back", a.status, a.to)
	}
	if a := v.get(path + "/file"); a.status == http.StatusOK || strings.Contains(a.body, "zz-ab") {
		t.Errorf("ACT-AC32 F1 whoever has a key gets the program that is called list.pdf: %d", a.status)
	}
}

// TestAStartRemovesAFileThatWasPutAside: a program that was killed while it read a freebie leaves it
// beside the database, of an install or of an organization. What a person put there stays.
func TestAStartRemovesAFileThatWasPutAside(t *testing.T) { // ACT-AC32, F6
	t.Parallel()
	built := forAnyFolder(t)
	for where, tc := range map[string]struct {
		folder string
		begins func(p *program)
	}{
		"an install": {".", func(p *program) { dataFile(t, p.data(newData), "shop") }},
		"the hosted service": {"orgs", func(p *program) {
			aFolderOfTwo(t, p.data())
			p.last = p.hosting()
		}},
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			tc.begins(p)
			folder := p.data(tc.folder)
			stay := []string{filepath.Join(folder, strings.Replace(store.PutAside, "*", "notes.txt", 1)), filepath.Join(folder, "my "+strings.Replace(store.PutAside, "*", "1", 1)), filepath.Join(folder, "freebie.pdf")}
			for _, name := range stay {
				if err := os.WriteFile(name, []byte("mine"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			left, err := os.CreateTemp(folder, store.PutAside)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := left.WriteString("half of a list"); errors.Join(err, left.Close()) != nil {
				t.Fatal(err)
			}
			p.start(t)
			// The service answers before all that a start does in the background is done.
			if err := support.Until("the file that was put aside to be removed", func() (bool, string, error) {
				_, err := os.Stat(left.Name())
				return errors.Is(err, os.ErrNotExist), left.Name() + " is there", nil
			}); err != nil {
				t.Errorf("ACT-AC32 F6 %s: %v", where, err)
			}
			for _, name := range stay {
				if contentOf(t, name) != "mine" {
					t.Errorf("ACT-AC32 F6 %s: %s is changed", where, name)
				}
			}
		})
	}
}

// fillsTheCopy has the disk be full while a copy of this database is made, and only then: a copy is stripped of who is
// signed in, and what that sets off has no number left, which SQLite says as it says a full disk (SQLITE_FULL).
func fillsTheCopy(t *testing.T, s *store.Store) {
	t.Helper()
	for _, does := range []string{
		"CREATE TABLE zz_full (id INTEGER PRIMARY KEY AUTOINCREMENT)", "INSERT INTO zz_full VALUES (9223372036854775807)",
		"CREATE TRIGGER zz_fills BEFORE DELETE ON sessions BEGIN INSERT INTO zz_full (id) VALUES (NULL); END",
	} {
		if _, err := s.DB().Exec(does); err != nil {
			t.Fatal(err)
		}
	}
}

// copiesWith are the snapshots in the temporary folder, which every test here shares, that have these words.
func copiesWith(t *testing.T, words string) (all []string) {
	t.Helper()
	made, err := filepath.Glob(filepath.Join(os.TempDir(), "formward-backup-*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range made {
		if content, err := os.ReadFile(path); err == nil && bytes.Contains(content, []byte(words)) { // another test may have removed its own
			all = append(all, path)
		}
	}
	return all
}

// TestACopyIsNotBegunWithoutRoom: to make one takes three times the data in the temporary folder, and what stays free for
// the messages is what stays when one is put back. The page says how much is missing, and where.
func TestACopyIsNotBegunWithoutRoom(t *testing.T) { // ACT-AC39, planning/progress/phase-4/T41-copies.md
	t.Parallel()
	const mega = 1 << 20
	var free uint64
	var trouble error
	var asked []string
	r, s := testRouterWith(t, func(d *serverDeps) {
		d.room = func(dir string) (uint64, error) {
			asked = append(asked, dir)
			return free, trouble
		}
	})
	const ours = "zz-the-form-of-this-copy"
	aForm(t, s, "f1", ours)
	givesFile(t, s, "f1", "list.pdf", someBytes(tenMegabytes))
	owner := admin(t, r)
	if _, err := s.DB().Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil { // all of the data is in the one file
		t.Fatal(err)
	}
	var size int64
	if err := s.DB().QueryRow("SELECT page_count * page_size FROM pragma_page_count, pragma_page_size").Scan(&size); err != nil {
		t.Fatal(err)
	}
	needs := uint64(3*size + 100*mega)
	refused := func(where string) (says string) {
		t.Helper()
		a := owner.get("/admin/backups/export")
		if a.status != http.StatusFound || a.to != "/admin/backups" || a.header.Get("Content-Disposition") != "" {
			t.Errorf("ACT-AC39 %s: %d to %q, as the file %q; want the page of the backups", where, a.status, a.to, a.header.Get("Content-Disposition"))
		}
		page := must(t, owner.get("/admin/backups"), http.StatusOK)
		says = notices(page)
		if !strings.Contains(page.body, "notice-error") || !regexp.MustCompile(`(?i)\b(room|space)\b`).MatchString(says) || !strings.Contains(says, "temporary folder") ||
			regexp.MustCompile(`(?i)something went wrong|\bfull\b|restore`).MatchString(says) {
			t.Errorf("ACT-AC39 %s: the page says %q, want that there is not enough room for a copy in the temporary folder", where, says)
		}
		if left := copiesWith(t, ours); len(left) > 0 {
			t.Errorf("ACT-AC39 %s: it left %q", where, left)
		}
		return says
	}
	for what, room := range map[string]uint64{"no room at all": 0, "room for the copy alone": uint64(size) + mega, "room for three times it": uint64(3*size) + mega, "nearly enough": needs - mega} {
		free = room
		says := refused(what)
		var is float64
		if m := regexp.MustCompile(`Free at least (\d+(?:\.\d+)?) MB\b`).FindStringSubmatch(says); m != nil {
			is, _ = strconv.ParseFloat(m[1], 64)
		}
		if missing := float64(needs-room) / mega; is < missing || is > missing+1 {
			t.Errorf("ACT-AC39 %s: %.1f MB are missing, and the page says %q", what, missing, says)
		}
	}
	real := func(dir string) string { // on a Mac that folder has two names
		is, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		return is
	}
	for _, dir := range asked {
		// Of a folder in it that was made for the copy too, which is gone by now.
		if dir != os.TempDir() && filepath.Dir(dir) != filepath.Clean(os.TempDir()) && real(dir) != real(os.TempDir()) {
			t.Errorf("ACT-AC39 the room is asked of %q, want of the temporary folder", dir)
		}
	}
	if len(asked) == 0 {
		t.Error("ACT-AC39 nobody asked how much room there is")
	}

	isMade := func(where string) {
		t.Helper()
		a := owner.get("/admin/backups/export")
		if a.status != http.StatusOK || !strings.Contains(a.header.Get("Content-Disposition"), ".db") || !strings.Contains(a.body, ours) {
			t.Errorf("ACT-AC39 %s: %d to %q with %d bytes, want the copy", where, a.status, a.to, len(a.body))
		}
	}
	free = needs + mega
	isMade("with room enough")
	free, trouble = 0, errors.New("zz-disk")
	isMade("where nobody can say how much there is")

	// The disk fills while the copy is made.
	free, trouble = needs+mega, nil
	fillsTheCopy(t, s)
	refused("full meanwhile")
	trouble = errors.New("zz-disk")
	refused("full meanwhile, and nobody could say it before")
}
