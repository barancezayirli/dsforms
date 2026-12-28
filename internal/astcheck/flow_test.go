package astcheck

import "testing"

// inSmall is a program with an address, a way to write to it and a line, to which a sample adds zz.
const inSmall = `package a

import ("database/sql"; "encoding/json"; "errors"; "fmt"; "io"; "log"; "net/http"; "net/smtp"; "os"; "strings")

type user struct{ ID, Username string }
type mailer struct { c *smtp.Client; Contact string }
type sends interface{ letter(to string) error }
type way struct{ send func(to string) error }

func (m *mailer) letter(to string) error {
	if err := m.c.Rcpt(to); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	return nil
}
func (m *mailer) sent(to string) bool { return m.letter(to) == nil }
func (m *mailer) both(u user) { _, _ = m.letter(u.Username), m.letter(m.Contact) }
func broke(err error) { log.Print(err) }
func failed(err error) { if err != nil { broke(err) } }
func does(what string, do func()) { log.Print(what); do() }
type rower interface{ Scan(...any) error }
func text(r rower) (t string, err error) { return t, r.Scan(&t) }
func says(logf func(string, ...any), what string) { logf("%s", what) }
var _, _, _, _, _, _ = errors.New, strings.ToLower, http.Error, json.NewDecoder, io.EOF, sql.ErrNoRows
var _ = os.Args

`

var (
	seenAsALine = map[string]string{
		"by their name":                    `func zz(u user) { log.Printf("%s", u.Username) }`,
		"put together":                     `func zz(u user) { does("send to "+strings.ToLower(u.Username), func() {}) }`,
		"all of somebody":                  `func zz(u *user) { log.Printf("%v", u) }`,
		"among others":                     `func zz(all []user) { log.Print(all) }`,
		"in what is begun":                 `func zz(u user) { go func() { log.Print(u.Username) }() }`,
		"through another that logs":        `func zz(u user) { failed(errors.New(u.Username)) }`,
		"through one that a value holds":   `func zz(u user) { say := failed; say(errors.New(u.Username)) }`,
		"kept in between":                  `type kept struct{ why string }; func set(k *kept, u user) { k.why = u.Username }; func zz(k *kept) { log.Print(k.why) }`,
		"under another name":               `func of(u user) (whom string) { whom = u.Username; return }; func zz(u user) { one := of(u); log.Print(one) }`,
		"whoever runs it":                  `func zz(m *mailer) { log.Print(m.Contact) }`,
		"to whom it is written":            `func zz(m *mailer, whom string) { _ = m.letter(whom); log.Print(whom) }`,
		"what is typed":                    `func zz(r *http.Request) { log.Print(r.FormValue("q")) }`,
		"what is thrown":                   `func throws(u user) { panic(u.Username) }; func zz() { defer func() { log.Print(recover()) }() }`,
		"where a command says it":          `func zz(u user) { fmt.Fprintln(os.Stderr, u.Username) }`,
		"why it was not sent":              `func zz(m *mailer) { log.Print(m.letter("")) }`,
		"why, handed up":                   `func up(m *mailer) error { return m.letter("") }; func zz(m *mailer) { log.Print(up(m)) }`,
		"why, handed up without its words": `type bare struct{ error }; func (bare) Error() string { return "" }; func up(m *mailer) error { if err := m.letter(""); err != nil { return bare{err} }; return nil }; func zz(m *mailer) { if up(m) != nil { log.Print("no") } }`,
		"why, by an interface":             `func zz(s sends) { failed(s.letter("")) }`,
		"why, by a way":                    `func ways(s sends) []way { return []way{{s.letter}} }; func zz(s sends) { for _, w := range ways(s) { log.Print(w.send("")) } }`,
		"that it was not sent":             `func zz(m *mailer) { if !m.sent("") { log.Print("not sent") } }`,
		"a form":                           `func zz(r *http.Request) { log.Print(r.Form) }`,
		"a field of a form":                `func zz(r *http.Request) { log.Print(r.PostForm["email"]) }`,
		"what a form has, one by one":      `func zz(r *http.Request) { for k, v := range r.PostForm { log.Print(k, v) } }`,
		"a form with files":                `func zz(r *http.Request) { log.Print(r.MultipartForm.Value) }`,
		"what a visitor wrote, kept":       `type kept struct{ Data map[string]string }; func keep(r *http.Request) kept { all := map[string]string{}; for k, v := range r.PostForm { all[k] = v[0] }; return kept{Data: all} }; func zz(k kept) { log.Printf("%+v", k) }`,
		"the address of a page":            `func zz(r *http.Request) { log.Print(r.Method, r.URL) }`,
		"that address as text":             `func zz(r *http.Request) { log.Print(r.URL.String()) }`,
		"what is behind it":                `func zz(r *http.Request) { log.Print(r.URL.RawQuery) }`,
		"what was asked for":               `func zz(r *http.Request) { log.Print(r.RequestURI) }`,
		"the page before":                  `func zz(r *http.Request) { log.Print(r.Referer()) }`,
		"a body":                           `func zz(r *http.Request) { b, _ := io.ReadAll(r.Body); log.Printf("%s", b) }`,
		"a body that is decoded":           `func zz(r *http.Request) { var in struct{ Whom string }; _ = json.NewDecoder(r.Body).Decode(&in); log.Print(in.Whom) }`,
		"by a log in a variable":           `var say = log.Printf; func zz(u user) { say("%s", u.Username) }`,
		"by a log in one of its own":       `func zz(u user) { say := log.Printf; say("%s", u.Username) }`,
		"by a log that is handed on":       `func zz(u user) { says(log.Printf, u.Username) }`,
		"by a log in a field":              `type by struct{ logf func(string, ...any) }; func zz(u user) { by{log.Printf}.logf("%s", u.Username) }`,
		"to where the log goes":            `func zz(u user) { fmt.Fprintln(log.Writer(), u.Username) }`,
		"to stderr, in a variable":         `func zz(u user) { var w io.Writer = os.Stderr; fmt.Fprintln(w, u.Username) }`,
		"to stderr, without fmt":           `func zz(u user) { _, _ = os.Stderr.WriteString(u.Username) }`,
		"to stderr, by io":                 `func zz(u user) { _, _ = io.WriteString(os.Stderr, u.Username) }`,
		"a column of the database":         `func zz(db *sql.DB) { var whom string; _ = db.QueryRow("SELECT id, email FROM a").Scan(new(string), &whom); log.Print(whom) }`,
		"a column, row by row":             `func zz(db *sql.DB) { rows, _ := db.Query("SELECT username FROM a"); for rows.Next() { var whom string; _ = rows.Scan(&whom); log.Print(whom) } }`,
		"a column, by a helper":            `func zz(db *sql.DB) { whom, _ := text(db.QueryRow("SELECT email " + "FROM a")); log.Print(whom) }`,
		"that, through another that logs":  `func zz(m *mailer) { ok := m.sent(""); switch { case !ok: failed(errors.New("not sent")) } }`,
	}
	seenAsNone = map[string]string{
		"by their id":                   `func zz(u user) { log.Print(u.ID) }`,
		"in what is done":               `func zz(m *mailer, u user) { does("send", func() { _ = m.letter(u.Username) }) }`,
		"to somebody, and in no line":   `func zz(u user) { fmt.Println(u.Username) }`,
		"whether there is one":          `func zz(u user) { log.Print(u.Username == "") }`,
		"why, and in no line":           `func zz(m *mailer) error { return m.letter("") }`,
		"what a helper gives to others": `func low(s string) string { return strings.ToLower(s) }; func lows(u user) string { return low(u.Username) }; func zz() { log.Print(low("x")) }`,
		"what is ticked in a form":      `func zz(r *http.Request) { log.Print(r.PostForm["ids"]) }`,
		"which page it is":              `func zz(r *http.Request) { log.Print(r.Method, r.URL.Path) }`,
		"another column":                `func zz(db *sql.DB) { var id, whom string; _ = db.QueryRow("SELECT id, email FROM a").Scan(&id, &whom); log.Print(id) }`,
		"a question by an address":      `func zz(db *sql.DB) { var id string; _ = db.QueryRow("SELECT id FROM a WHERE email = ?", "x").Scan(&id); log.Print(id) }`,
		"to a file":                     `func zz(f *os.File, u user) { fmt.Fprintln(f, u.Username); log.Print("done") }`,
		"what a log does not have":      `func zz(u user) { say := log.Printf; say("%s", u.ID) }`,
		"a page":                        `func zz(w http.ResponseWriter, u user) { http.Error(w, u.Username, 200); log.Print("done") }`,
	}
)

// TestALineThatCanHoldAnAddressIsSeen, in each of these ways, and what is none is not taken for one. The guard of
// the program's own lines is TestEveryLineThatCanHoldAnAddressIsKnown.
func TestALineThatCanHoldAnAddressIsSeen(t *testing.T) { // ORG-AC34
	t.Parallel()
	program := Whole(t, "../..")
	for what, zz := range seenAsALine {
		if found, _ := program.Alone(t, inSmall+zz).Lines(); !found["fixture.go zz"] {
			t.Errorf("a line that has it is not seen: %s", what)
		}
	}
	for what, zz := range seenAsNone {
		if found, _ := program.Alone(t, inSmall+zz).Lines(); found["fixture.go zz"] {
			t.Errorf("this is taken for a line that has it: %s", what)
		}
	}
}
