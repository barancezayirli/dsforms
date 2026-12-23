package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// F6: what a restore promises, seen from outside: a store, its file, and other
// programs. Nothing here knows how it is done.

// made is a database made of one word: a form with that id, and messages that each
// hold the word. Two of them can be told apart, and one that is not whole is seen.
type made struct {
	word     string
	messages int
	setup    string // run on the empty file, before anything is in it
	reserved byte   // bytes at the end of each page that are left free
}

const old, restored = "original", "restored"

// utf16 makes a database of texts of another kind than ours.
const utf16 = "PRAGMA encoding = 'UTF-16'; CREATE TABLE t (a); DROP TABLE t"

// at makes the database at path, and leaves it closed. Every test has a copy: to make
// one waits for the disk many times.
func (m made) at(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, m.once(t), 0o600); err != nil {
		t.Fatal(err)
	}
}

// madeFolder names the folder with those that were made. A test that has a process of
// its own finds there what was made before it was started.
const madeFolder = "BACKUP_TEST_MADE"

var copies sync.Map // made → its content

// once is the content of m, which is made the first time that somebody asks.
func (m made) once(t *testing.T) []byte {
	t.Helper()
	first, _ := copies.LoadOrStore(m, sync.OnceValues(func() ([]byte, error) {
		file := filepath.Join(os.Getenv(madeFolder), fmt.Sprintf("made-%x", sha256.Sum256([]byte(fmt.Sprint(m)))))
		content, err := os.ReadFile(file)
		if !errors.Is(err, fs.ErrNotExist) {
			return content, err
		}
		if content, err = m.content(); err != nil {
			return nil, err
		}
		unfinished := fmt.Sprint(file, "-", os.Getpid()) // another process may read it
		return content, errors.Join(os.WriteFile(unfinished, content, 0o600), os.Rename(unfinished, file))
	}))
	content, err := first.(func() ([]byte, error))()
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func (m made) content() ([]byte, error) {
	dir, err := os.MkdirTemp("", "made-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "made.db")
	empty, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	_, err = empty.Exec(m.setup + "; PRAGMA user_version = 1")
	if err := errors.Join(err, empty.Close()); err != nil {
		return nil, err
	}
	if m.reserved > 0 { // SQLite has no words for it, only the 20th byte of a file
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		content[20] = m.reserved
		binary.BigEndian.PutUint16(content[105:], uint16(len(content)-int(m.reserved)))
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return nil, err
		}
	}
	s, err := store.Open(path)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(m.fill(s, 0), s.Close()); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// fill writes the form, and as many messages as m says after the first from. Some
// numbers of rows are left out, as in any database that something was removed from.
func (m made) fill(s *store.Store, from int) error {
	if err := s.CreateForm(store.Form{ID: m.word, Name: m.word}); from == 0 && err != nil {
		return err
	}
	_, err := s.DB().Exec(`WITH RECURSIVE n(i) AS (SELECT ?2 + 1 WHERE ?2 < ?3 UNION ALL SELECT i + 1 FROM n WHERE i < ?3)
		INSERT INTO submissions (rowid, id, form_id, data)
		SELECT 3 * i, ?1 || i, ?1, '{"message":"' || ?1 || ' ' || hex(randomblob(400)) || '"}' FROM n`, m.word, from, m.messages)
	return err
}

// data makes both databases and opens the first. The upload lies beside it, where the
// Backups page puts it.
func data(t *testing.T, before, upload made) (live *store.Store, path, uploaded string) {
	t.Helper()
	dir := t.TempDir()
	path, uploaded = filepath.Join(dir, "live.db"), filepath.Join(dir, "upload.db")
	before.at(t, path)
	upload.at(t, uploaded)
	live, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { live.Close() })
	return live, path, uploaded
}

// holds fails unless s has the data m, whole and with nothing of another, and is found
// to be in order. It returns the ids of the forms that were written since.
func (m made) holds(t *testing.T, when string, s *store.Store) (since map[string]bool) {
	t.Helper()
	since = map[string]bool{}
	forms, err := s.ListForms(access.AllForms())
	if err != nil {
		t.Fatalf("F6 %s: %v", when, err)
	}
	for _, f := range forms {
		since[f.ID] = true
	}
	var all, mine int
	var state string
	if err := errors.Join(
		s.DB().QueryRow("SELECT count(*), count(*) FILTER (WHERE id LIKE ? || '%') FROM submissions", m.word).Scan(&all, &mine),
		s.DB().QueryRow("PRAGMA integrity_check").Scan(&state),
	); err != nil {
		t.Fatalf("F6 %s: %v", when, err)
	}
	if !since[m.word] || all != m.messages || mine != m.messages || state != "ok" {
		t.Errorf("F6 %s it has %d messages, %d of them with %q, want %d; its form is there: %v; it is %.300q", when, all, mine, m.word, m.messages, since[m.word], state)
	}
	for _, other := range []string{old, restored} {
		if other != m.word && since[other] {
			t.Errorf("F6 %s there is something of %q in it", when, other)
		}
	}
	found, err := s.SearchSubmissions(m.word, access.AllForms(), m.messages+1)
	if err != nil || len(found) != m.messages {
		t.Errorf("F6 %s the search finds %d of %d messages, %v", when, len(found), m.messages, err)
	}
	for _, f := range found {
		if !strings.Contains(f.RawData, m.word) {
			t.Errorf("F6 %s the search for %q finds %.60q", when, m.word, f.RawData)
			break
		}
	}
	delete(since, m.word)
	return since
}

// serves is holds for the store in use, another program that is started now, and the
// next start, and a write to each. Nothing else is beside the data file.
func (m made) serves(t *testing.T, live *store.Store, path string, beside ...string) {
	t.Helper()
	m.holds(t, "in service", live)
	other, err := store.Open(path)
	if err != nil {
		t.Fatalf("F6 another program cannot open it: %v", err)
	}
	for i, s := range []*store.Store{live, other} {
		id := fmt.Sprint("write", i)
		if _, err := s.TakeSubmission(store.Submission{ID: id, FormID: m.word, RawData: `{"message":"later"}`}, store.NoLimit()); err != nil {
			t.Errorf("F6 store %d cannot write: %v", i, err)
		}
		if found, err := s.SearchSubmissions("later", access.AllForms(), 9); err != nil || len(found) != 1 {
			t.Errorf("F6 store %d finds its new message %d times, %v", i, len(found), err)
		}
		if err := s.DeleteSubmission(id); err != nil {
			t.Errorf("F6 store %d cannot remove a message: %v", i, err)
		}
	}
	if err := errors.Join(other.Close(), live.Close()); err != nil {
		t.Error(err)
	}
	again, err := store.Open(path)
	if err != nil {
		t.Fatalf("F6 the next start: %v", err)
	}
	m.holds(t, "after the next start", again)
	if err := again.Close(); err != nil {
		t.Error(err)
	}
	only(t, path, beside...)
}

// only fails if the folder of path has more in it than the data file, what SQLite keeps
// beside one, and what was beside it before.
func only(t *testing.T, path string, beside ...string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if part, ok := strings.CutPrefix(name, filepath.Base(path)); ok && slices.Contains([]string{"", sqlfile.Log, sqlfile.Shared}, part) {
			continue
		}
		if !slices.Contains(beside, name) {
			t.Errorf("F6 %s is beside the data file", name)
		}
	}
}

// opened is a store whose writes wait this long for their turn.
func opened(t *testing.T, path string, wait time.Duration) *store.Store {
	t.Helper()
	// The driver sorts these: with "main." before it, it comes after the store's own.
	s, err := store.Open(sqlfile.Address(path, fmt.Sprintf("_pragma=main.busy_timeout(%d)", wait.Milliseconds())))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	var got int64
	if err := s.DB().QueryRow("PRAGMA busy_timeout").Scan(&got); err != nil || got != wait.Milliseconds() {
		t.Fatalf("it waits for %d ms, %v; want %s", got, err, wait)
	}
	return s
}

// writer writes one form after another, and notes what it is told of each.
type writer struct {
	who     string
	write   func(id string) error
	told    []string // is stored
	refused []string
	since   string // the first that it began after the last restore
}

func (w *writer) next() {
	id := fmt.Sprintf("%s-%d", w.who, len(w.told)+len(w.refused))
	if err := w.write(id); err != nil {
		w.refused = append(w.refused, id)
		return
	}
	w.told = append(w.told, id)
}

// TestWhoeverIsToldThatItIsStoredFindsIt is F6, for writers in the server, in a program
// that has the data open and in one that opens it for each write, before, during and
// after a restore. A restore that works replaces what was there before its turn, so of
// what one writer was told is stored the end is there, without a gap: from some write
// on every one, and each that was begun after it. After one that doesn't work,
// everything is there. What was refused is in neither.
func TestWhoeverIsToldThatItIsStoredFindsIt(t *testing.T) {
	const works, refused, noTurn = "it works", "the upload is refused", "it has no turn"
	for _, end := range []string{works, refused, noTurn} {
		t.Run("F6 "+end, func(t *testing.T) {
			t.Parallel()
			before, upload := made{word: old, messages: 50}, made{word: restored, messages: 200}
			if end == refused {
				upload.setup = utf16
			}
			live, path, uploaded := data(t, before, upload)
			by := live
			if end == noTurn { // it gives up soon, where it would take half a minute
				by = opened(t, path, 50*time.Millisecond)
			}
			content, err := os.ReadFile(uploaded)
			if err != nil {
				t.Fatal(err)
			}
			open, opens, holder := startProgram(t, path), startProgram(t, path), startProgram(t, path)
			inServer := func(id string) error { return writeForm(live, id) }
			writers := []*writer{
				{who: "server-a", write: inServer}, {who: "server-b", write: inServer},
				{who: "command", write: func(id string) error { return open.does("write " + id) }},
				{who: "new-command", write: func(id string) error { return opens.does("open-and-write " + id) }},
			}

			var ready, ended sync.WaitGroup
			over := make(chan struct{})
			for _, w := range writers {
				ready.Add(1)
				ended.Go(func() {
					for range 2 {
						w.next()
					}
					ready.Done()
					for {
						select {
						case <-over:
							w.since = fmt.Sprintf("%s-%d", w.who, len(w.told)+len(w.refused))
							w.next()
							w.next()
							return
						case <-time.After(5 * time.Millisecond): // or nobody else would have a turn
							w.next()
						}
					}
				})
			}
			var torn atomic.Value // what somebody saw who only looks
			ended.Go(func() {
				for {
					select {
					case <-over:
						return
					default:
					}
					var was, now int
					if err := live.DB().QueryRow("SELECT count(*) FILTER (WHERE id LIKE ? || '%'), count(*) FILTER (WHERE id LIKE ? || '%') FROM submissions", old, restored).Scan(&was, &now); err != nil {
						torn.Store(err.Error())
					} else if !(was == before.messages && now == 0) && !(was == 0 && now == upload.messages) {
						torn.Store(fmt.Sprintf("%d messages of the old data and %d of the new", was, now))
					}
				}
			})
			ready.Wait()
			if end == noTurn {
				if err := holder.does("begin holder-0"); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 { // the second at once after the first
				if err := os.WriteFile(uploaded, content, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := Restore(by, uploaded); (err == nil) != (end == works) || errors.Is(err, ErrNotAttempted) != (end == noTurn) {
					t.Errorf("F6 the restore ended with %v", err)
				}
			}
			if end == noTurn {
				if err := holder.does("commit"); err != nil {
					t.Errorf("F6 a write that was under way when a restore gave up: %v", err)
				}
				writers = append(writers, &writer{who: "holder", told: []string{"holder-0"}})
			}
			close(over)
			ended.Wait()

			if saw := torn.Load(); saw != nil {
				t.Errorf("F6 somebody who looks at the data meanwhile sees %v", saw)
			}
			want := before
			if end == works {
				want = upload
			}
			kept := want.holds(t, "after the restore", live)
			for _, w := range writers {
				first := 0
				if end == works {
					first = max(slices.IndexFunc(w.told, func(id string) bool { return kept[id] || id == w.since }), 0)
				}
				if w.since != "" && !slices.Contains(w.told, w.since) {
					t.Errorf("F6 %s is refused after the restore", w.who)
				}
				if lost := slices.DeleteFunc(slices.Clone(w.told[first:]), func(id string) bool { return kept[id] }); len(lost) > 0 {
					t.Errorf("F6 %s was told %d times that a write is stored which is nowhere, first of %s", w.who, len(lost), lost[0])
				}
				if both := slices.DeleteFunc(slices.Clone(w.refused), func(id string) bool { return !kept[id] }); len(both) > 0 {
					t.Errorf("F6 %s was told %d times that a write is not stored which is there, first of %s", w.who, len(both), both[0])
				}
			}
			want.serves(t, live, path, filepath.Base(uploaded))
		})
	}
}

// TestALongLookHoldsNobodyUp is F6: a backup of a big file reads for a long time. A
// restore meanwhile is done, everybody can write, and who began to read goes on in
// the data that was there then. The store here waits ten minutes for what it has to.
func TestALongLookHoldsNobodyUp(t *testing.T) {
	t.Parallel()
	before, upload := made{word: old, messages: 5}, made{word: restored, messages: 5}
	_, path, uploaded := data(t, before, upload)
	live := opened(t, path, 10*time.Minute)
	other, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := context.Background()
	looks, err := other.DB().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sees := func() (form string) {
		t.Helper()
		if err := looks.QueryRowContext(ctx, "SELECT min(id) FROM forms").Scan(&form); err != nil {
			t.Fatal(err)
		}
		return form
	}
	if _, err := looks.ExecContext(ctx, "BEGIN DEFERRED"); err != nil {
		t.Fatal(err)
	}
	sees()
	ended := make(chan error, 1)
	go func() { ended <- Restore(live, uploaded) }()
	if err := support.Within(t, time.Minute, ended, "a restore while somebody reads"); err != nil {
		t.Fatal(err)
	}
	go func() {
		ended <- errors.Join(writeForm(live, "z1"), writeForm(other, "z2"), live.DeleteForm("z1"), other.DeleteForm("z2"))
	}()
	if err := support.Within(t, time.Minute, ended, "a write after it"); err != nil {
		t.Error(err)
	}
	if got := sees(); got != old {
		t.Errorf("F6 who began to read before the restore sees %q now", got)
	}
	if _, err := looks.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if got := sees(); got != restored {
		t.Errorf("F6 who reads after the restore sees %q", got)
	}
	if err := errors.Join(looks.Close(), other.Close()); err != nil {
		t.Fatal(err)
	}
	upload.serves(t, live, path, filepath.Base(uploaded))
}

// TestARestoreWaitsForItsTurn is F6: while somebody writes, in the server or in another
// program, a restore waits as any other write does, and is done afterwards. What was
// written before its turn is replaced.
func TestARestoreWaitsForItsTurn(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"the server", "another program"} {
		t.Run("F6 "+who, func(t *testing.T) {
			t.Parallel()
			upload := made{word: restored, messages: 5}
			live, path, uploaded := data(t, made{word: old, messages: 5}, upload)
			var finish func() error
			if who == "the server" {
				tx, err := live.DB().Begin()
				if err != nil {
					t.Fatal(err)
				}
				_, err = tx.Exec("INSERT INTO forms (id, name) VALUES ('early', 'early')")
				if err != nil {
					t.Fatal(err)
				}
				finish = tx.Commit
			} else {
				p := startProgram(t, path)
				if err := p.does("begin early"); err != nil {
					t.Fatal(err)
				}
				finish = func() error { return p.does("commit") }
			}
			ended := make(chan error, 1)
			go func() { ended <- Restore(live, uploaded) }()
			select {
			case err := <-ended:
				t.Fatalf("F6 while %s writes, a restore ended with %v", who, err)
			case <-time.After(300 * time.Millisecond): // it can also begin later, and is right too
			}
			if err := finish(); err != nil {
				t.Errorf("F6 the write that was under way: %v", err)
			}
			if err := support.Within(t, time.Minute, ended, "the restore"); err != nil {
				t.Errorf("F6 a restore that had to wait: %v", err)
			}
			if since := upload.holds(t, "after it", live); len(since) != 0 {
				t.Errorf("F6 beside the restored data there is %v", since)
			}
		})
	}
}

// TestTwoRestoresAtOnce is F6: both are done, and one of the two is what there is.
func TestTwoRestoresAtOnce(t *testing.T) {
	t.Parallel()
	first, second := made{word: restored, messages: 30}, made{word: "another", messages: 50}
	live, path, uploaded := data(t, made{word: old, messages: 5}, first)
	beside := filepath.Join(filepath.Dir(path), "upload2.db")
	second.at(t, beside)
	ended := make(chan error, 2)
	for _, upload := range []string{uploaded, beside} {
		go func() { ended <- Restore(live, upload) }()
	}
	if err := errors.Join(support.Within(t, time.Minute, ended, "two restores at once"), support.Within(t, time.Minute, ended, "two restores at once")); err != nil {
		t.Fatal(err)
	}
	now := first
	if _, err := live.GetForm(second.word); err == nil {
		now = second
	}
	now.serves(t, live, path, filepath.Base(uploaded), filepath.Base(beside))
}

// TestWhatAnOlderVersionSetAsideStays is F6 and GRD-AC10: a restore of an older version
// that was interrupted can have left the only copy of messages beside the data file. A
// restore now goes through beside it and does not touch it, whether it works or not.
func TestWhatAnOlderVersionSetAsideStays(t *testing.T) {
	t.Parallel()
	for _, works := range []bool{true, false} {
		t.Run(fmt.Sprint("F6 it works: ", works), func(t *testing.T) {
			t.Parallel()
			now := made{word: restored, messages: 5}
			live, path, uploaded := data(t, made{word: old, messages: 5}, now)
			if !works {
				now = made{word: old, messages: 5}
				if err := os.WriteFile(uploaded, []byte("not a database"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var aside []string
			for _, part := range sqlfile.Files() {
				name := path + sqlfile.Aside + part
				if err := os.WriteFile(name, []byte("messages of the owner"+part), 0o640); err != nil {
					t.Fatal(err)
				}
				aside = append(aside, filepath.Base(name))
			}
			set := func() (lines []string) {
				for line := range strings.Lines(dirstate.Of(t, filepath.Dir(path))) {
					if strings.Contains(line, sqlfile.Aside) {
						lines = append(lines, line)
					}
				}
				return lines
			}
			before := set()
			if err := Restore(live, uploaded); (err == nil) != works {
				t.Errorf("F6 the restore ended with %v", err)
			}
			now.serves(t, live, path, append(aside, filepath.Base(uploaded))...)
			if after := set(); len(after) != len(aside) || !slices.Equal(after, before) {
				t.Errorf("F6 what was set aside was %q and is %q", before, after)
			}
		})
	}
}

// TestTheRoomOfARestoreIsGivenBack is F6: a restore writes everything once more, and
// the disk it needs for that is free again when it is over.
func TestTheRoomOfARestoreIsGivenBack(t *testing.T) {
	t.Parallel()
	upload := made{word: restored, messages: 200}
	live, path, uploaded := data(t, made{word: old, messages: 5}, upload)
	if err := Restore(live, uploaded); err != nil {
		t.Fatal(err)
	}
	file, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.Stat(path + sqlfile.Log)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err == nil && log.Size() > file.Size()/4 {
		t.Errorf("F6 beside a data file of %d bytes its log has %d", file.Size(), log.Size())
	}
	upload.serves(t, live, path, filepath.Base(uploaded))
}
