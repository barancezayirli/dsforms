package dbfail

import (
	"database/sql"
	"testing"
	"time"
)

// Together has things done at the same moment by these programs in turn, such as a command
// beside the server. They all begin while holder, one more program with the same database,
// has the turn to write, so all are under way before the first of them can change anything.
// What they answer comes in the order of the things.
func Together[W interface{ DB() *sql.DB }](t testing.TB, holder W, programs []W, things ...func(W) error) []error {
	t.Helper()
	turn, err := holder.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer turn.Rollback() //nolint:errcheck // it wrote nothing
	type answer struct {
		n   int
		err error
	}
	answers := make(chan answer, len(things))
	for n, do := range things {
		go func() { answers <- answer{n, do(programs[n%len(programs)])} }()
	}
	// Each has a connection when it has begun, or has answered already.
	const patience = 20 * time.Second // a write waits for longer
	begun := func() int {
		n := len(answers)
		for _, p := range programs {
			n += p.DB().Stats().InUse
		}
		return n
	}
	for deadline := time.Now().Add(patience); begun() < len(things); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after %s only %d of %d have begun", patience, begun(), len(things))
		}
	}
	if err := turn.Rollback(); err != nil {
		t.Fatal(err)
	}
	out := make([]error, len(things))
	for range things {
		one := <-answers
		out[one.n] = one.err
	}
	return out
}
