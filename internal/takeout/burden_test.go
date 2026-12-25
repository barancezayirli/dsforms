package takeout_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/takeout"
)

// What the making of a file asks of the computer (E20): the service makes it beside the visitors
// of every organization, of whatever they have sent. Each is in a process of its own, where
// nothing else takes memory or has files open.

// fillsWith puts so many rows into a table, each made by the same words of SQL from its number n.
func (o *office) fillsWith(many int, query string) {
	o.t.Helper()
	_, err := o.own.DB().Exec("WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?) "+query, many)
	o.must(err)
}

// inNoFolder is how many bytes there are in files that this program has open and that no folder
// names any more: where SQLite sorts what is too much for its memory.
func inNoFolder(t *testing.T) (bytes int64) {
	t.Helper()
	for fd := range 128 {
		var s syscall.Stat_t
		if syscall.Fstat(fd, &s) == nil && s.Mode&syscall.S_IFMT == syscall.S_IFREG && s.Nlink == 0 {
			bytes += s.Size
		}
	}
	return bytes
}

// TestTheMessagesAreNotWrittenOnceMoreToSortThem: a sort that carries their text puts all of it
// into a file of the system, and so asks for as much room again as the messages have, on a disk
// that nobody looked at. Neither the look for the names of the fields nor the rows need it.
func TestTheMessagesAreNotWrittenOnceMoreToSortThem(t *testing.T) { // E20, review 4
	if !ownprocess.Is(t) {
		return
	}
	const many, each = 40, 64 << 10 // of each kind: more than SQLite sorts in its memory
	o := newOffice(t)
	o.form(o.own, "f1", "Contact")
	o.must(o.own.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}))
	for _, fill := range []string{
		`INSERT INTO submissions (id, form_id, data, created_at) SELECT 'm' || n, 'f1', json_object('message', hex(randomblob(32768))), datetime('2031-03-01', '+' || (n * 7919 % 1000) || ' seconds') FROM i`,
		`INSERT INTO submissions (id, form_id, data, created_at, is_held, held_at) SELECT 'h' || n, 'f1', json_object('message', hex(randomblob(32768))), datetime('2031-03-01', '+' || (n * 7919 % 1000) || ' seconds'), 1, '2031-03-02 00:00:00' FROM i`,
		`INSERT INTO waitlist_entries (id, waitlist_id, email, data, created_at) SELECT 'e' || n, 'w1', n || '@visitors.example', json_object('message', hex(randomblob(32768))), '2031-03-01 00:00:00' FROM i`,
	} {
		o.fillsWith(many, fill)
	}
	// Each reading of a table has its sort until its last row.
	var there []int64
	ctx := &asked{Context: t.Context(), do: func() { there = append(there, inNoFolder(t)) }}
	o.must(takeout.Write(ctx, io.Discard, o.Main, o.acme, o.own))
	if len(there) < 6*many {
		t.Fatalf("it was looked at %d times, so this tests little", len(there))
	}
	for i, bytes := range there {
		if bytes > many*each/10 {
			t.Fatalf("E20 at row %d of %d that are read, %d bytes stand once more in files of the system: more than a tenth of what the messages, the held ones or the sign-ups have", i, len(there), bytes)
		}
	}
}

// asked is a context that does something whenever it is asked whether it ended, which the making
// of a file asks at each row: nothing else goes on in it meanwhile.
type asked struct {
	context.Context
	mu sync.Mutex // whoever waits for its end may ask too
	do func()
}

func (a *asked) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.do()
	return a.Context.Err()
}

// TestNamesWithoutEndAreNotHeld: visitors pick the names of fields. While the file is made no
// more than a part of them is in memory, and every field stands in its row all the same.
func TestNamesWithoutEndAreNotHeld(t *testing.T) { // PAY-AC34, E20, review 1
	if !ownprocess.Is(t) {
		return
	}
	const many, each = 100, 1000 // messages, and names in each that nobody else has
	o := newOffice(t)
	o.form(o.own, "f1", "Contact")
	o.fillsWith(each, `INSERT INTO submissions (id, form_id, data, created_at) SELECT 'm' || m.n, 'f1',
		(SELECT json_group_object('field-' || m.n || '-' || i.n, 'value-' || i.n) FROM i), '2031-03-01 00:00:00' FROM i m WHERE m.n <= `+strconv.Itoa(many))
	held := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before, most := held(), uint64(0)
	times, looks := 0, 0
	ctx := &asked{Context: t.Context(), do: func() {
		if times++; times%10 == 0 {
			looks++
			most = max(most, held())
		}
	}}
	path := filepath.Join(t.TempDir(), "all.zip") // on the disk, so that it is not counted
	made, err := os.Create(path)
	o.must(err)
	o.must(errors.Join(takeout.Write(ctx, made, o.Main, o.acme, o.own), made.Close()))
	if looks < many/10+5 { // more than one of the two readings has
		t.Fatalf("it was looked at %d times, so this tests little", looks)
	}
	if most > before+many*each*40 { // a name, its number and its place in a table are more
		t.Errorf("E20 while the file is made %d bytes more are held than before, with %d names in all", most-before, many*each)
	}

	content, err := os.ReadFile(path)
	o.must(err)
	s := opened(t, content).messages("f1")
	if len(s.header) != s.fixed+201 || s.header[len(s.header)-1] != "Other fields" || len(s.rows) != many {
		t.Fatalf("PAY-AC34 the file has %d columns and %d rows, want 200 for the fields, the last one, and %d", len(s.header), len(s.rows), many)
	}
	for _, row := range s.rows {
		// Each value once, in the column of its field or in the last one.
		if got := strings.Count(strings.Join(row[s.fixed:], "\n"), "value-"); got != each {
			t.Fatalf("PAY-AC34 message %s has %d of its %d fields", s.cell(row, "id"), got, each)
		}
	}
}
