package dbfail

// Held is SQLite's own error for a database whose log somebody else kept it from for
// ten seconds (SQLITE_PROTOCOL, https://www.sqlite.org/rescode.html#protocol). Nobody
// should ever be shown its words.
var Held error = held{}

type held struct{}

func (held) Error() string { return "locking protocol (15)" }
func (held) Code() int     { return 15 }

// With has a refused query answer err from now on, in the place of one with Word.
func (q *Queries) With(err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.with = err
}
