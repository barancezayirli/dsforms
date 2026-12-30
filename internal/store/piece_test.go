package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What waits is let in a piece at a time, and a piece costs the same however many wait: the
// database of an organization has one turn to write, and visitors wait for it. Here a
// connection writes down what it is asked, and how many rows it gave, so that no test goes by
// seconds.

// labour is what a database was asked.
type labour struct {
	asked []question
	rows  int
}

type question struct {
	text string
	args []driver.NamedValue
}

// rawConn is what database/sql uses of the driver's connection.
type rawConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.SessionResetter
	driver.Validator
}

type workedConn struct {
	rawConn
	w *labour
}

func (c workedConn) ExecContext(ctx context.Context, text string, args []driver.NamedValue) (driver.Result, error) {
	c.w.asked = append(c.w.asked, question{text, args})
	return c.rawConn.ExecContext(ctx, text, args)
}

func (c workedConn) QueryContext(ctx context.Context, text string, args []driver.NamedValue) (driver.Rows, error) {
	c.w.asked = append(c.w.asked, question{text, args})
	rows, err := c.rawConn.QueryContext(ctx, text, args)
	return workedRows{rows, c.w}, err
}

func (c workedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if !opts.ReadOnly {
		c.w.asked = append(c.w.asked, question{text: "BEGIN"})
	}
	return c.rawConn.BeginTx(ctx, opts)
}

type workedRows struct {
	driver.Rows
	w *labour
}

func (r workedRows) Next(row []driver.Value) error {
	r.w.rows++
	return r.Rows.Next(row)
}

// worked opens them.
type worked struct {
	d    driver.Driver
	path string
	w    *labour
}

func (d worked) Driver() driver.Driver { return d.d }

func (d worked) Connect(context.Context) (driver.Conn, error) {
	conn, err := d.d.Open(sqlfile.Address(d.path, "mode=rw&_pragma=foreign_keys(1)&_txlock=immediate"))
	if err != nil {
		return nil, err
	}
	all, ok := conn.(rawConn)
	if !ok {
		return nil, fmt.Errorf("a connection of another kind: %T", conn)
	}
	return workedConn{all, d.w}, nil
}

// working is the same store, on one connection that writes down its work.
func (b *box) working(path string) (*box, *labour) {
	b.t.Helper()
	w := new(labour)
	raw, err := sql.Open("sqlite", path)
	b.must(err)
	db := sql.OpenDB(worked{raw.Driver(), path, w})
	b.must(raw.Close())
	db.SetMaxOpenConns(1)
	b.t.Cleanup(func() { db.Close() })
	same := *b.Store
	same.db = db
	return &box{Store: &same, t: b.t, now: b.now}, w
}

// steps is how SQLite goes about a question.
func (b *box) steps(q question) (all []string) {
	b.t.Helper()
	var args []any
	for _, a := range q.args {
		args = append(args, a.Value)
	}
	rows, err := b.DB().Query("EXPLAIN QUERY PLAN "+q.text, args...)
	b.must(err)
	defer rows.Close()
	for rows.Next() {
		var id, parent, unused int
		var step string
		b.must(rows.Scan(&id, &parent, &unused, &step))
		all = append(all, step)
	}
	b.must(rows.Err())
	return all
}

var writing = regexp.MustCompile(`(?i)^\s*(BEGIN|INSERT|UPDATE|DELETE|REPLACE|WITH\b.*\b(INSERT|UPDATE|DELETE))\b`)

// TestAPieceCostsTheSameHoweverManyWait: it reads no more rows with a thousand that wait than
// with two hundred, reads through none of the tables and sorts nothing. With no room it writes
// nothing, and doesn't ask for the turn to.
func TestAPieceCostsTheSameHoweverManyWait(t *testing.T) { // ORG-AC20, ORG-AC30, E9
	t.Parallel()
	const few, many = 240, 1000
	// All began to wait in March, and these in April, when that has room.
	type cost struct{ rows, asked int }
	for name, tc := range map[string]struct {
		messages int // of a month, of which March has used one
		april    int
		in       int
	}{
		"room for all":                {5000, 4, Piece},
		"room for a few":              {8, 0, 7},
		"no room":                     {1, 0, 0},
		"no room but for the newest":  {1, 1, 1},
		"none at all, and two months": {0, 4, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			costs := map[int]cost{}
			for _, waits := range []int{few, many} {
				b, path := inFile(t)
				b.must(second(b.TakeSubmission(b.typed("first", "f1"), b.limits(1, 0))))
				b.later()
				b.must(second(b.TakeSubmission(b.typed("m", "f1"), b.limits(0, 0))))
				b.must(second(b.TakeEntry(b.person("s", "w1"), b.limits(0, 0))))
				b.clones("submissions", "m", waits/2-1, "")
				b.clones("waitlist_entries", "s", waits/2-1, ", email = 'p' || n || '@example.com'")
				b.now = at(t, "2027-04-02 12:00:00")
				for i := range tc.april {
					b.later()
					b.must(second(b.TakeSubmission(b.typed(fmt.Sprint("a", i), "f1"), b.limits(0, 0))))
				}
				w, asks := b.working(path)
				in, err := w.ReleaseWaiting(b.limits(tc.messages, 0))
				b.must(err)
				if got := len(in.Messages) + len(in.Entries); got != tc.in {
					t.Fatalf("ORG-AC20 with %d that wait %d are let in, want %d", waits, got, tc.in)
				}
				asked := asks.asked
				costs[waits] = cost{asks.rows, len(asked)}
				seen := map[string]bool{}
				for _, q := range asked {
					if tc.in == 0 && writing.MatchString(q.text) {
						t.Errorf("ORG-AC30 with no room it writes, or asks for the turn to: %.60q", q.text)
					}
					if waits == few || q.text == "BEGIN" || seen[q.text] {
						continue
					}
					seen[q.text] = true
					for _, step := range b.steps(q) {
						all := strings.HasPrefix(step, "SCAN submissions") || strings.HasPrefix(step, "SCAN waitlist_entries")
						if all && !strings.Contains(step, "INDEX") || strings.HasPrefix(step, "USE TEMP B-TREE") {
							t.Errorf("ORG-AC30 a piece goes through all that wait, or sorts them (%s): %.60q", step, q.text)
						}
					}
				}
			}
			if a, b := costs[few], costs[many]; a != b {
				t.Errorf("ORG-AC30 with %d that wait a piece reads %d rows in %d questions, and with %d it reads %d in %d; want the same", few, a.rows, a.asked, many, b.rows, b.asked)
			}
		})
	}
}

// TestHowManyWaitIsReadByAnIndex: each page that says it asks, so what that costs depends on
// how many wait, and not on how many are in the inbox or on a list. For one form it is not that
// of the others either. An install, where nothing waits, has no index for it that is new.
func TestHowManyWaitIsReadByAnIndex(t *testing.T) { // ORG-AC20, ORG-AC29, ORG-AC30
	t.Parallel()
	b, path := inFile(t)
	b.must(second(b.TakeSubmission(b.typed("m", "f1"), b.limits(0, 0))))
	b.must(second(b.TakeEntry(b.person("s", "w1"), b.limits(0, 0))))
	for what, tc := range map[string]struct {
		of   access.FormScope
		want map[string]string // how each table is read
	}{
		"all of them": {access.AllForms(), map[string]string{"submissions": `^SEARCH submissions .*is_held=\?|^(?:SCAN|SEARCH) submissions .*idx_submissions_waiting`,
			"waitlist_entries": `^(?:SCAN|SEARCH) waitlist_entries .*idx_waitlist_entries_waiting`}},
		"one form": {access.OnlyForms([]string{"f1"}), map[string]string{"submissions": `^SEARCH submissions .*form_id=\? AND is_held=\?`}},
	} {
		w, asks := b.working(path)
		if days, err := w.Waiting(tc.of); err != nil || len(days) != len(tc.want) {
			t.Fatalf("%s: %d days, %v; want %d", what, len(days), err, len(tc.want))
		}
		read := map[string]bool{}
		for _, q := range asks.asked {
			for _, step := range b.steps(q) {
				m := regexp.MustCompile(`^(?:SCAN|SEARCH) (submissions|waitlist_entries)\b`).FindStringSubmatch(step)
				if m == nil {
					continue
				}
				read[m[1]] = true
				if tc.want[m[1]] == "" || !regexp.MustCompile(tc.want[m[1]]).MatchString(step) {
					t.Errorf("ORG-AC30 how many wait of %s: %q goes through more than those that wait", what, step)
				}
			}
		}
		if len(read) != len(tc.want) {
			t.Errorf("of %s the tables %v were read, so this looks at little", what, read)
		}
	}
	b.want("ORG-AC29 the indexes of the two tables", value(t, b.Store, `SELECT group_concat(name, ' ') FROM (SELECT name FROM sqlite_master
		WHERE type = 'index' AND tbl_name IN ('submissions', 'waitlist_entries') AND name NOT LIKE 'sqlite_%' ORDER BY name)`),
		"idx_submissions_created_at idx_submissions_form_held idx_submissions_form_id idx_submissions_held idx_submissions_read idx_submissions_waiting "+
			"idx_waitlist_entries_email idx_waitlist_entries_leave_key idx_waitlist_entries_owed idx_waitlist_entries_waiting idx_waitlist_entries_waitlist_id")
}

// TestWhatIsOwedToSignUpsIsReadByAnIndex: when the next is due is asked again and again, so that costs
// what the owed ones do, however many are on the lists.
func TestWhatIsOwedToSignUpsIsReadByAnIndex(t *testing.T) { // E58, ORG-AC30
	t.Parallel()
	b, path := inFile(t)
	b.must(second(b.TakeEntry(b.person("s", "w1"), b.limits(5, 0))))
	for what, ask := range map[string]func(*box) error{
		"when the next is due": func(w *box) error { _, _, err := w.NextRun(); return err },
		"which are owed":       func(w *box) error { _, _, err := w.OwedEntries(0); return err },
		"is one claimed":       func(w *box) error { return second(w.Claimed(b.now)) },
	} {
		w, asks := b.working(path)
		b.must(ask(w))
		read := 0
		for _, q := range asks.asked {
			for _, step := range b.steps(q) {
				if strings.Contains(step, " waitlist_entries") {
					read++
					if !strings.Contains(step, " INDEX idx_waitlist_entries_owed") {
						t.Errorf("E58 %s: %q goes through more than what is owed", what, step)
					}
				}
				if strings.HasPrefix(step, "USE TEMP B-TREE") {
					t.Errorf("E58 %s: it sorts them (%s)", what, step)
				}
			}
		}
		if read == 0 {
			t.Errorf("%s: no sign-up was read, so this looks at nothing", what)
		}
	}
}

// clones makes so many more of one row, a second later each.
func (b *box) clones(table, id string, more int, change string) {
	b.t.Helper()
	b.must(func() error {
		tx, err := b.DB().Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, one := range []string{
			"CREATE TEMP TABLE one AS SELECT * FROM " + table + " WHERE id = '" + id + "'",
			"CREATE TEMP TABLE more AS WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM c WHERE n < " + fmt.Sprint(more) + ") SELECT n, one.* FROM c, one",
			"UPDATE more SET id = printf('%s-%05d', id, n), created_at = strftime('%Y-%m-%d %H:%M:%S', created_at, '+' || n || ' seconds')" + change,
			"ALTER TABLE more DROP COLUMN n",
			"INSERT INTO " + table + " SELECT * FROM more",
			"DROP TABLE one", "DROP TABLE more",
		} {
			if _, err := tx.Exec(one); err != nil {
				return fmt.Errorf("%s: %w", one, err)
			}
		}
		return tx.Commit()
	}())
}
