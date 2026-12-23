package dbconn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"
)

// Who writes waits for the turn before taking a connection. A pool can have few of them,
// and with two writers on two connections nobody reads until both are done.

// TestWritersWhoWaitLeaveTheConnectionsToReaders, however the write is made.
func TestWritersWhoWaitLeaveTheConnectionsToReaders(t *testing.T) { // ORG-AC30, F3
	t.Parallel()
	q := newWriters(t, 0)
	q.db.SetMaxOpenConns(2)
	const many = 10
	ways := q.theWays()
	var ended []<-chan error
	for i := range many {
		ended = append(ended, q.now(func() error { return ways[i%len(ways)](fmt.Sprint("write-", i)) }))
	}
	// Each is in the queue, or waits for a connection, which none should.
	for deadline := time.Now().Add(patience); q.pool.inLine() < many; time.Sleep(time.Millisecond) {
		if s := q.db.Stats(); s.WaitCount > 0 {
			t.Fatalf("ORG-AC30 with %d writes in the queue all %d connections are taken, and %d more wait for one", q.pool.inLine(), s.InUse, s.WaitCount)
		}
		if time.Now().After(deadline) {
			t.Fatalf("ORG-AC30 after %s %d writes are in the queue, want %d", patience, q.pool.inLine(), many)
		}
	}
	if n := q.db.Stats().InUse; n > 1 {
		t.Errorf("ORG-AC30 of %d writes that wait %d have a connection, want one at most", many, n)
	}
	for range 3 {
		var n int
		if err := q.ends("whoever reads", q.now(func() error { return q.db.QueryRow("SELECT count(*) FROM notes").Scan(&n) })); err != nil {
			t.Errorf("ORG-AC30 while %d wait to write, whoever reads is told %v", many, err)
		}
	}
	q.waits(many)
	q.letGo()
	for _, e := range ended {
		if err := q.ends("a write that waited", e); err != nil {
			t.Errorf("F3 a write that waited was refused: %v", err)
		}
	}
	if got := q.turns(); len(got) != many {
		t.Errorf("F3 %d of %d were written: %q", len(got), many, got)
	}
}

// TestAWriteThatGetsNoConnectionGivesItsPlaceOn: it can have its turn, and end before it
// has a connection. The next one is not kept waiting by it.
func TestAWriteThatGetsNoConnectionGivesItsPlaceOn(t *testing.T) { // ORG-AC30, F3
	t.Parallel()
	for i := range 3 {
		t.Run(fmt.Sprint("way ", i+1), func(t *testing.T) {
			t.Parallel()
			path := aFile(t)
			db, pool := opened(t, path)
			q := &writers{t: t, db: Queued(db), pool: pool}
			ways := []func(ctx context.Context, id string) error{
				func(ctx context.Context, id string) error { _, err := q.db.ExecContext(ctx, insert, id); return err },
				q.inserted, q.noted,
			}
			q.db.SetMaxOpenConns(1)
			reader, err := db.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			gone := q.now(func() error { return ways[i](ctx, "gone") })
			for deadline := time.Now().Add(patience); db.Stats().WaitCount == 0; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("after %s the write does not wait for a connection", patience)
				}
			}
			cancel()
			if err := q.ends("a write that was cancelled", gone); !errors.Is(err, context.Canceled) {
				t.Errorf("F3 a write that was cancelled before it had a connection says %v", err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			if err := q.ends("the next write", q.now(func() error { return ways[i](t.Context(), "next") })); err != nil {
				t.Errorf("F3 the next write was refused: %v", err)
			}
			over, stop := context.WithCancel(t.Context())
			stop()
			if err := q.ends("a write that was over before it began", q.now(func() error { return ways[i](over, "over") })); !errors.Is(err, context.Canceled) {
				t.Errorf("F3 a write that was over before it began says %v", err)
			}
			q.waits(0)
			if got := notesIn(t, db); len(got) != 2 {
				t.Errorf("F3 it holds %q, want the one there was and the next", got)
			}

			// A closed pool has no connection for anybody.
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := q.ends("a write to a closed pool", q.now(func() error { return ways[i](t.Context(), "late") })); err == nil {
					t.Error("F3 a closed pool says that it has written")
				}
			}
			q.waits(0)
		})
	}
}

// TestAPoolWithNoQueueIsUsedAsItIs, such as that of a database with no file.
func TestAPoolWithNoQueueIsUsedAsItIs(t *testing.T) { // ORG-AC29
	t.Parallel()
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE notes (id TEXT, text TEXT)"); err != nil {
		t.Fatal(err)
	}
	w := &writers{t: t, db: Queued(db)}
	for i, way := range w.theWays() {
		if err := w.ends("a write to it", w.now(func() error { return way(fmt.Sprint("write-", i)) })); err != nil {
			t.Error(err)
		}
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM notes").Scan(&n); err != nil || n != 3 {
		t.Errorf("it holds %d of 3, %v", n, err)
	}
}
