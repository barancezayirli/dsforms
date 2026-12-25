package dbconn_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestATransactionThatOnlyReadsHoldsNoWriter: a write begun while it is open is done at once,
// and it goes on reading what was there at its first read.
func TestATransactionThatOnlyReadsHoldsNoWriter(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	name := filepath.Join(t.TempDir(), "a.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(dbconn.Create(name))
	db, _, err := dbconn.OpenFile(name)
	must(err)
	defer db.Close()
	_, err = db.Exec("CREATE TABLE a (n INTEGER)")
	must(err)
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	must(err)
	defer tx.Rollback()
	count := func() (n int) {
		t.Helper()
		must(tx.QueryRow("SELECT COUNT(*) FROM a").Scan(&n))
		return n
	}
	count()
	ctx, cancel := context.WithTimeout(context.Background(), support.Hangs)
	defer cancel()
	_, err = dbconn.Queued(db).ExecContext(ctx, "INSERT INTO a VALUES (1)")
	must(err)
	if n := count(); n != 0 {
		t.Errorf("it reads %d rows, want what was there when it began", n)
	}
}
