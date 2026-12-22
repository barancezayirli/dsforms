// Package support is what make.go, which fills the databases beside it, and the
// upgrade tests both need: the form of what is written down, a mail server, and
// the one helper that moves dates.
//
// It stands below testdata, so it is not part of the app or of `go build ./...`.
package support

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// MadeUp is made-up.json: what a person or a program of the old install knows and
// no database holds. All of it is test data.
type MadeUp struct {
	Note     string              `json:"note,omitempty"`
	Password map[string]string   `json:"passwords"`      // by user name
	Token    map[string]string   `json:"tokens"`         // by the token's name
	App      map[string]App      `json:"apps,omitempty"` // by the app's name
	ID       map[string]string   `json:"ids"`            // forms, waitlists and messages the tests name
	Mail     map[string][]string `json:"mail,omitempty"` // who got the waitlist email that was cut off, and who did not

	Image *MadeUp `json:"v1.1.0,omitempty"` // the same for v1.1.0.db
}

// App is a program that signed in through OAuth.
type App struct {
	ClientID string `json:"client_id"`
	Access   string `json:"access_token"`
	Refresh  string `json:"refresh_token"`
	Used     string `json:"used_refresh_token,omitempty"` // renewed with before the upgrade
}

// Record is what the old version itself answered on a copy of its database, after
// it was started once more on it.
type Record struct {
	MadeAt     time.Time                    `json:"made_at"` // the dates in it, and in the database, are as of this moment
	Version    string                       `json:"version"`
	Told       []Told                       `json:"told"`
	Settings   map[string]map[string]string `json:"settings"`   // an edit page, and the values in its fields
	Exports    map[string]string            `json:"exports"`    // the address of a CSV file, and the file
	Commands   map[string]string            `json:"commands"`   // a command, and what it printed
	Deliveries [][]string                   `json:"deliveries"` // email, status, attempts and error of each, once the mail had gone out
	Posts      []Post                       `json:"posts"`      // sent after everything above
}

// Told is one question an agent asks, and the answer.
type Told struct {
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args"`
	Answer map[string]any `json:"answer"`
}

// Post is what a visitor's browser or program sends, and what came of it.
type Post struct {
	What        string `json:"what"`
	To          string `json:"to"`
	IP          string `json:"ip"`
	Accept      string `json:"accept,omitempty"`
	ContentType string `json:"content_type"`
	Body        string `json:"body"`

	Status   int      `json:"status"`
	Location string   `json:"location,omitempty"`
	Type     string   `json:"type,omitempty"`
	Answer   string   `json:"answer,omitempty"`
	Stored   []Stored `json:"stored"`
}

// Request is the post as it is sent.
func (p Post) Request(site string) (*http.Request, error) {
	req, err := http.NewRequest("POST", site+p.To, strings.NewReader(p.Body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", p.ContentType)
	req.Header.Set("X-Forwarded-For", p.IP)
	if p.Accept != "" {
		req.Header.Set("Accept", p.Accept)
	}
	return req, nil
}

// Stored is what a post left in the database, without its id and date.
type Stored struct {
	In        string            `json:"in"` // the form or the waitlist
	Email     string            `json:"email,omitempty"`
	Fields    map[string]string `json:"fields"`
	IP        string            `json:"ip"`
	Held      bool              `json:"held"`
	Score     int               `json:"score"`
	Threshold int               `json:"threshold"`
	Why       []string          `json:"why,omitempty"` // rule, field, text and weight of each reason
}

// Everything returns every message and signup of a database, by id.
func Everything(db *sql.DB) (map[string]Stored, error) {
	out := map[string]Stored{}
	why := map[string][]string{}
	if err := Each(db, "SELECT submission_id, rule || '|' || field || '|' || match_text || '|' || weight FROM spam_signals ORDER BY id", func(row []string) error {
		why[row[0]] = append(why[row[0]], row[1])
		return nil
	}); err != nil {
		return nil, err
	}
	err := Each(db, `SELECT id, form_id, '', data, ip, is_held, spam_score, held_threshold FROM submissions
		UNION ALL SELECT id, waitlist_id, email, data, ip, 0, 0, 0 FROM waitlist_entries`, func(row []string) error {
		s := Stored{In: row[1], Email: row[2], IP: row[4], Held: row[5] == "1", Why: why[row[0]]}
		if _, err := fmt.Sscan(row[6]+" "+row[7], &s.Score, &s.Threshold); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(row[3]), &s.Fields); err != nil {
			return err
		}
		out[row[0]] = s
		return nil
	})
	return out, err
}

// Each runs a query and hands over each row as text. The driver writes a date its
// own way; "column || ”" is the text the file has.
func Each(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, do func(row []string) error) error {
	rows, err := db.Query(query)
	if err != nil {
		return fmt.Errorf("%s: %w", query, err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		row := make([]string, len(columns))
		to := make([]any, len(columns))
		for i := range row {
			to[i] = &row[i]
		}
		if err := rows.Scan(to...); err != nil {
			return fmt.Errorf("%s: %w", query, err)
		}
		if err := do(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Open opens a database file as it is, with none of the app's changes.
func Open(path string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
}

// DateColumns lists every column of a database that holds a date, as table and
// column, from the database itself.
func DateColumns(db *sql.DB) ([][2]string, error) {
	var out [][2]string
	err := Each(db, `SELECT t.name, c.name FROM sqlite_master t, pragma_table_info(t.name) c
		WHERE t.type = 'table' AND c.type = 'DATETIME' ORDER BY 1, 2`, func(row []string) error {
		out = append(out, [2]string{row[0], row[1]})
		return nil
	})
	return out, err
}

// MoveDates makes every date in a database later by the same time, so that a
// message held for 29 days on the day it was made is held for 29 days today. Each
// date keeps the way it is written: the oldest sessions have one of their own.
func MoveDates(db *sql.DB, by time.Duration) error {
	columns, err := DateColumns(db)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range columns {
		dates := map[string]string{} // by row
		if err := Each(tx, fmt.Sprintf("SELECT rowid, %s || '' FROM %s", c[1], c[0]), func(row []string) error {
			dates[row[0]] = row[1]
			return nil
		}); err != nil {
			return err
		}
		for row, date := range dates {
			if date == "" {
				continue
			}
			if _, err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s = ? WHERE rowid = ?", c[0], c[1]), MoveText(date, by), row); err != nil {
				return fmt.Errorf("moving %s.%s: %w", c[0], c[1], err)
			}
		}
	}
	return tx.Commit()
}

var dateInText = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d`)

// MoveText does the same to the dates in something the old version wrote.
func MoveText(text string, by time.Duration) string {
	return dateInText.ReplaceAllStringFunc(text, func(date string) string {
		layout := "2006-01-02" + date[10:11] + "15:04:05"
		at, err := time.Parse(layout, date)
		if err != nil {
			return date
		}
		return at.Add(by.Truncate(time.Second)).Format(layout)
	})
}

// Load reads a JSON file that stands beside the databases.
func Load(path string, into any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(content, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Settings reads an .env file as Compose does: one setting a line, without the
// comments.
func Settings(path string) ([]string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(content), "\n") {
		line, _, _ = strings.Cut(line, " #") // a comment behind a value
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out, nil
}

// Through is the proxy in front of an install: a request to any address goes to
// the program that listens on addr.
type Through string

// RoundTrip sends the request on.
func (addr Through) RoundTrip(req *http.Request) (*http.Response, error) {
	sent := req.Clone(req.Context())
	sent.URL.Scheme, sent.URL.Host = "http", string(addr)
	sent.Host = "" // the program's own address, as a proxy sends it when it is told nothing else
	resp, err := http.DefaultTransport.RoundTrip(sent)
	if err != nil {
		return nil, err
	}
	resp.Request = req
	return resp, nil
}

// Ask has an agent call one tool of the MCP endpoint, and returns the HTTP status
// and, when that is 200, the answer. An answer that says the tool failed has the
// one key "refused".
func Ask(do func(*http.Request) (*http.Response, error), site, token, tool string, args map[string]any) (int, map[string]any, error) {
	if args == nil {
		args = map[string]any{}
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest("POST", site+"/mcp", strings.NewReader(string(body)))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	said, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil, err
	}
	text := string(said)
	if i := strings.Index(text, "data: "); strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") && i >= 0 {
		text, _, _ = strings.Cut(text[i+len("data: "):], "\n")
	}
	var answer struct {
		Error  any `json:"error"`
		Result struct {
			IsError bool             `json:"isError"`
			Content []map[string]any `json:"content"`
			Data    map[string]any   `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		return 0, nil, fmt.Errorf("%s answered %.300q: %w", tool, said, err)
	}
	switch {
	case answer.Error != nil:
		return resp.StatusCode, map[string]any{"refused": fmt.Sprint(answer.Error)}, nil
	case answer.Result.IsError:
		return resp.StatusCode, map[string]any{"refused": fmt.Sprint(answer.Result.Content)}, nil
	case answer.Result.Data == nil:
		return 0, nil, fmt.Errorf("%s answered nothing that can be read: %.300q", tool, said)
	}
	return resp.StatusCode, answer.Result.Data, nil
}

// Mail is one email that arrived.
type Mail struct {
	To, Login string
	Text      string // head and body, as sent
}

// Postbox is a mail server on this computer. It sends nothing on.
type Postbox struct {
	Port string

	// Answer decides what the server says to an email: "" takes it, "hold" never
	// answers, and anything else is the server's answer.
	Answer func(Mail) string

	mu    sync.Mutex
	mails []Mail
	held  []Mail
	from  net.Listener
}

// OpenPostbox starts the server; Close ends it.
func OpenPostbox(answer func(Mail) string) (*Postbox, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		return nil, err
	}
	box := &Postbox{Port: port, Answer: answer, from: l}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return // closed
			}
			go box.serve(conn)
		}
	}()
	return box, nil
}

// Close ends the server.
func (b *Postbox) Close() error { return b.from.Close() }

// Got returns every email that was taken, the oldest first.
func (b *Postbox) Got() []Mail {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.mails)
}

// Held returns the emails the server has never answered.
func (b *Postbox) Held() []Mail {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.held)
}

func (b *Postbox) serve(conn net.Conn) {
	defer conn.Close()
	in := textproto.NewReader(bufio.NewReader(conn))
	say := func(line string) { fmt.Fprintf(conn, "%s\r\n", line) }
	say("220 postbox")
	var mail Mail
	for {
		line, err := in.ReadLine()
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO":
			say("250-postbox\r\n250-8BITMIME\r\n250 AUTH PLAIN")
		case "AUTH":
			mail.Login = strings.TrimPrefix(rest, "PLAIN ")
			say("235 welcome")
		case "RCPT":
			mail.To = strings.Trim(strings.TrimPrefix(rest, "TO:"), "<>")
			say("250 ok")
		case "DATA":
			say("354 go on")
			text, err := in.ReadDotBytes()
			if err != nil {
				return
			}
			mail.Text = string(text)
			answer := ""
			if b.Answer != nil {
				answer = b.Answer(mail)
			}
			b.mu.Lock()
			switch answer {
			case "":
				b.mails = append(b.mails, mail)
				answer = "250 taken"
			case "hold":
				b.held = append(b.held, mail)
			}
			b.mu.Unlock()
			if answer != "hold" {
				say(answer)
			}
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// Until asks again and again until it holds, for a minute at most, and fails with
// what it waited for and what it saw last.
func Until(what string, holds func() (ok bool, last string, err error)) error {
	const limit = time.Minute
	deadline := time.After(limit)
	again := time.NewTicker(20 * time.Millisecond)
	defer again.Stop()
	last := "nothing yet"
	for {
		select {
		case <-deadline:
			return fmt.Errorf("waited %s for %s, last: %s", limit, what, last)
		case <-again.C:
			ok, saw, err := holds()
			if err != nil {
				return fmt.Errorf("waiting for %s: %w", what, err)
			}
			if ok {
				return nil
			}
			last = saw
		}
	}
}
