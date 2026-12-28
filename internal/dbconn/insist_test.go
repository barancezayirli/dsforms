package dbconn

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestWhoIsAskedAgain: busy before the limit is over by the clock, and nothing else.
func TestWhoIsAskedAgain(t *testing.T) { // F3
	t.Parallel()
	broken := errors.New("made up")
	for name, tc := range map[string]struct {
		limit   time.Duration
		answers []error // the last one is given from then on
		over    bool    // the context ends at the first answer
		want    error
		asked   int // 0 for more than once
	}{
		"busy, then done":     {time.Minute, []error{errBusy, errBusy, nil}, false, nil, 3},
		"another refusal":     {time.Minute, []error{broken}, false, broken, 1},
		"a context that ends": {time.Minute, []error{errBusy}, true, context.Canceled, 1},
		"busy all along":      {30 * time.Millisecond, []error{errBusy}, false, errBusy, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, _ := opened(t, aFile(t))
			conn, err := db.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			asked, from := 0, time.Now()
			err = conn.Raw(func(c any) error {
				g := c.(*Guarded)
				if err := g.waits(tc.limit); err != nil {
					return err
				}
				from = time.Now()
				return g.insists(ctx, func() error {
					asked++
					if tc.over {
						cancel()
					}
					return tc.answers[min(asked, len(tc.answers))-1]
				})
			})
			if !errors.Is(err, tc.want) || tc.want == nil && err != nil {
				t.Errorf("F3 it says %v, want %v", err, tc.want)
			}
			if tc.asked == 0 && (asked < 2 || time.Since(from) < tc.limit-time.Millisecond) {
				t.Errorf("F3 it was asked %d times in %s of %s", asked, time.Since(from), tc.limit)
			}
			if tc.asked != 0 && asked != tc.asked {
				t.Errorf("F3 it was asked %d times, want %d", asked, tc.asked)
			}
		})
	}
}

// TestOnlyOneStatementIsAskedAgain: of several, those that were done would be done again.
func TestOnlyOneStatementIsAskedAgain(t *testing.T) { // F3
	t.Parallel()
	for query, want := range map[string]bool{
		"INSERT INTO notes VALUES (1)":                               true,
		"INSERT INTO notes VALUES (1);\n":                            true,
		"INSERT INTO notes VALUES (1); INSERT INTO notes VALUES (2)": false,
	} {
		if alone(query) != want {
			t.Errorf("F3 %q is one statement: %v, want %v", query, !want, want)
		}
	}
}
