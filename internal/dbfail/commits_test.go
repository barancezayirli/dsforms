package dbfail_test

import (
	"database/sql"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// TestEachWriteIsCountedOnce, one statement or many, and a question is none. One that is refused is undone.
func TestEachWriteIsCountedOnce(t *testing.T) { // T32
	t.Parallel()
	path := t.TempDir() + "/own.db"
	c := dbfail.CommitsOf(t, path)
	db, err := sql.Open("sqlite", sqlfile.Address(path, "_pragma=busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	does := func(statement string) error { _, err := db.Exec(statement); return err }
	for statement, want := range map[string]int{
		"CREATE TABLE a (n INTEGER)": 1,
		"BEGIN; CREATE TABLE b (n INTEGER); INSERT INTO b VALUES (1); INSERT INTO b VALUES (2); COMMIT": 1,
		"SELECT 1": 0,
	} {
		if n := c.During(func() { err = does(statement) }); n != want || err != nil {
			t.Errorf("%s is counted as %d writes, want %d, and answers %v", statement, n, want, err)
		}
	}
	c.Refuse(func() bool { return true })
	if err := does("INSERT INTO a VALUES (1)"); err == nil {
		t.Error("a write that is refused answers nothing")
	}
	c.Refuse(nil)
	var n int
	if err := db.QueryRow("SELECT count(*) FROM a").Scan(&n); err != nil || n != 0 {
		t.Errorf("after a write that was refused there are %d rows, %v", n, err)
	}
	over := make(chan error, 1)
	letGo := c.HoldWith(func() { go func() { over <- does("INSERT INTO a VALUES (1)") }() })
	if len(over) != 0 {
		t.Error("a write that is held is over")
	}
	letGo()
	if err := <-over; err != nil {
		t.Error(err)
	}
}
