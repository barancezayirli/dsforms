package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// A website may send its form as multipart/form-data (T17), as one with a file field
// or with a script does. T17-1 to T17-7 are what the lead decided for this task, in its
// brief.

// entry is one field of a form as a visitor leaves it: a text, or a file they chose.
type entry struct {
	name, value string
	file        bool   // value is its name
	holds       string // what is in the file
}

func text(name, value string) entry         { return entry{name: name, value: value} }
func chosen(name, file, holds string) entry { return entry{name, file, true, holds} }

// boundary is one of Chrome's.
const boundary = "----WebKitFormBoundary7MA4YWxkTrZu0gW"

const inPartsType = "multipart/form-data; boundary=" + boundary

// asAlways is how a browser sends a form that says nothing else, in its order.
func asAlways(fields ...entry) (kind, body string) {
	var all []string
	for _, f := range fields {
		all = append(all, url.QueryEscape(f.name)+"="+url.QueryEscape(f.value))
	}
	return urlencoded, strings.Join(all, "&")
}

// inParts is how a browser sends it as multipart/form-data. The names are written as
// the HTML standard says (4.10.21.8): only a quote and the two line ends are encoded,
// not the "%" itself.
func inParts(fields ...entry) (kind, body string) {
	name := strings.NewReplacer("\"", "%22", "\r", "%0D", "\n", "%0A").Replace
	var b strings.Builder
	for _, f := range fields {
		fmt.Fprintf(&b, "--%s\r\nContent-Disposition: form-data; name=\"%s\"", boundary, name(f.name))
		if f.file {
			fmt.Fprintf(&b, "; filename=\"%s\"\r\nContent-Type: application/octet-stream", name(f.value))
			b.WriteString("\r\n\r\n" + f.holds + "\r\n")
			continue
		}
		b.WriteString("\r\n\r\n" + f.value + "\r\n")
	}
	return inPartsType, b.String() + "--" + boundary + "--\r\n"
}

// lineBreaksInNames writes them as a newer Go does by itself. The writer of Go 1.25
// puts them into the head of the part as they are, and that is no form any more.
var lineBreaksInNames = strings.NewReplacer("\r", "%0D", "\n", "%0A")

// byAProgram is how Go's own writer sends it, which puts a "\" before a quote.
func byAProgram(fields ...entry) (kind, body string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, f := range fields {
		name := lineBreaksInNames.Replace(f.name)
		var part io.Writer
		var err error
		if f.file {
			if part, err = w.CreateFormFile(name, lineBreaksInNames.Replace(f.value)); err == nil {
				_, err = io.WriteString(part, f.holds)
			}
		} else {
			err = w.WriteField(name, f.value)
		}
		if err != nil {
			panic(err) // a buffer takes everything
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return w.FormDataContentType(), b.String()
}

// feed is a body that is made while it is read: head, then n bytes of filling over and
// over, then tail. Nobody but the program can be the one who keeps it.
type feed struct {
	t                *testing.T
	head, tail, fill string
	n                int64
	length           int64 // what the request says it is, or -1 for a body without an end that is known

	read int64
	each func() // called after each megabyte, if there is one
}

// everyByte is a feed that says how long it is.
func everyByte(t *testing.T, head string, n int64, tail string) *feed {
	return &feed{t: t, head: head, fill: content, n: n, tail: tail, length: int64(len(head)) + n + int64(len(tail))}
}

// content is what is in a file, with lines that nearly end the part.
const content = "zz-content of the file \x00\xff\r\n--\r\n------WebKitFormBoundary7MA4YWxkTrZu0g\r\n"

func (f *feed) Read(p []byte) (n int, err error) {
	const mega = 1 << 20
	if f.read > 40*mega {
		f.t.Errorf("40 MB of a post are read, and it is still not refused")
		return 0, io.ErrUnexpectedEOF
	}
	if units := 32 << 10 / max(len(f.fill), 1); f.n > 0 && units > 1 {
		f.fill = strings.Repeat(f.fill, units) // or a short one is read in tiny bits
	}
	at, head := f.read, int64(len(f.head))
	switch {
	case at < head:
		n = copy(p, f.head[at:])
	case at < head+f.n:
		p = p[:min(int64(len(p)), head+f.n-at)]
		n = copy(p, f.fill[(at-head)%int64(len(f.fill)):])
	case at < head+f.n+int64(len(f.tail)):
		n = copy(p, f.tail[at-head-f.n:])
	default:
		return 0, io.EOF
	}
	f.read += int64(n)
	if f.each != nil && at/mega != f.read/mega {
		f.each()
	}
	return n, nil
}

// around is a post by a browser with one more field, last, whose content is left out:
// what comes before it, and what after.
func around(last entry, fields ...entry) (head, tail string) {
	const here = "zz-here"
	if last.file {
		last.holds = here
	} else {
		last.value = here
	}
	_, body := inParts(append(slices.Clone(fields), last)...)
	head, tail, _ = strings.Cut(body, here)
	return head, tail
}

// row is what a post left in the database. A sign-up is one with an address.
type row struct {
	fields map[string]string
	held   bool
	score  int
	email  string
	place  int
}

// lastOf is the newest message or sign-up at an address, and how many there are.
func lastOf(t *testing.T, s *store.Store, path string) (r row, n int) {
	t.Helper()
	path, _, _ = strings.Cut(path, "?")
	kind, id := path[:3], path[3:]
	query := `SELECT data, is_held, spam_score, '', 0, (SELECT count(*) FROM submissions WHERE form_id = $1) FROM submissions WHERE form_id = $1 ORDER BY rowid DESC LIMIT 1`
	if kind == "/w/" {
		query = `SELECT data, 0, 0, email, (SELECT count(*) FROM waitlist_entries WHERE waitlist_id = $1), (SELECT count(*) FROM waitlist_entries WHERE waitlist_id = $1)
			FROM waitlist_entries WHERE waitlist_id = $1 ORDER BY rowid DESC LIMIT 1`
	}
	rows, err := s.DB().Query(query, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		var data string
		if err := rows.Scan(&data, &r.held, &r.score, &r.email, &r.place, &n); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(data), &r.fields); err != nil {
			t.Fatalf("%q: %v", data, err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return r, n
}

// anInstall is the program with what a post can lead to: emails, a chat service, an
// agent, rules, and forms and waitlists with and without a page to go to.
type anInstall struct {
	t        *testing.T
	r        http.Handler
	s        *store.Store
	owner    *visitor
	token    string
	box      *postbox.Box
	passedOn noted
}

func newInstall(t *testing.T) *anInstall {
	t.Helper()
	in := &anInstall{t: t, box: postbox.Open(t), passedOn: make(noted, 1000)}
	in.r, in.s, _ = public(t, func(d *serverDeps) {
		m := &mail.Mailer{Host: in.box.Host, Port: in.box.Port, From: "hello@boxworks.example", BaseURL: site}
		d.mailer, d.sendMailer, d.webhook, d.cfg.MCPEnabled = m, m, in.passedOn, true
	})
	for _, f := range []store.Form{{ID: "f2", Name: "Shop"}, {ID: "f3", Name: "Offers", Redirect: "https://shop.example/thanks"}} {
		f.EmailTo, f.WebhookURL = "owner@example.org", "https://chat.example/x"
		if err := in.s.CreateForm(f); err != nil {
			t.Fatal(err)
		}
	}
	if err := in.s.CreateWaitlist(store.Waitlist{ID: "w2", Name: "Beta", Redirect: "https://shop.example/in", ConfirmSubject: "Hi {{name}}", ConfirmBody: "You are {{position}}, {{email}}"}); err != nil {
		t.Fatal(err)
	}
	in.owner = admin(t, in.r)
	for _, rule := range [][3]string{{"block", "email", "blocked@example.org"}, {"allow", "email", "friend@example.org"}, {"block", "keyword", "zeppelin"}} {
		must(t, in.owner.post("/admin/rules", url.Values{"kind": {rule[0]}, "type": {rule[1]}, "value": {rule[2]}}), http.StatusSeeOther)
	}
	person, err := in.s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if in.token, _, err = in.s.CreateAPIToken(person.ID, "test", []string{"read"}, nil, 0); err != nil {
		t.Fatal(err)
	}
	return in
}

// ofOneInstall is what differs between two installs that were sent the same.
var ofOneInstall = regexp.MustCompile(`[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}|\d{1,2} [A-Z][a-z]{2,8} \d{4}|\d{4}-\d\d-\d\d(T|, | )?|\d\d:\d\d(:\d\d)?Z?`)

// agentSees is what an agent is given for a message.
func (in *anInstall) agentSees(id string) string {
	in.t.Helper()
	req := mcpRequest(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_submission","arguments":{"submission_id":"`+id+`"}}}`, in.token)
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	a := must(in.t, newVisitor(in.t, in.r).send(req), 200)
	_, text, _ := strings.Cut(a.body, "{")
	var said struct {
		Result struct {
			Content []struct{ Text string }
		}
	}
	if err := json.NewDecoder(strings.NewReader("{" + text)).Decode(&said); err != nil || len(said.Result.Content) != 1 {
		in.t.Fatalf("an agent is given %.300q: %v", a.body, err)
	}
	return said.Result.Content[0].Text
}

// export is what the owner downloads: a row for each message, a value by its column.
func (in *anInstall) export(form string) (out []map[string]string) {
	in.t.Helper()
	a := must(in.t, in.owner.get("/admin/forms/"+form+"/export"), 200)
	all, err := csv.NewReader(strings.NewReader(a.body)).ReadAll()
	if err != nil {
		in.t.Fatal(err)
	}
	for _, line := range all[1:] {
		one := map[string]string{}
		for i, name := range all[0] {
			one[name] = line[i]
		}
		out = append(out, one)
	}
	return out
}

// messages are the ids of the messages, the oldest first.
func (in *anInstall) messages() (ids []string) {
	in.t.Helper()
	rows, err := in.s.DB().Query("SELECT id FROM submissions ORDER BY rowid")
	if err != nil {
		in.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			in.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		in.t.Fatal(err)
	}
	return ids
}

// deliveries waits for so many emails and messages to the chat service.
func (in *anInstall) deliveries(emails, chats int) (mails []postbox.Email, passed []store.Submission) {
	in.t.Helper()
	for _, m := range in.box.Wait(in.t, emails) {
		mails = append(mails, m.Open(in.t))
	}
	for n := range chats {
		select {
		case sub := <-in.passedOn:
			passed = append(passed, sub)
		case <-time.After(30 * time.Second):
			in.t.Fatalf("waited 30 seconds for %d messages to the chat service, and %d came", chats, n)
		}
	}
	return mails, passed
}

// ledTo is everything the posts led to, in words, without what is of this install alone.
func (in *anInstall) ledTo(emails, chats int) []string {
	in.t.Helper()
	var out []string
	note := func(what string, thing any) {
		text, err := json.Marshal(thing)
		if err != nil {
			in.t.Fatal(err)
		}
		out = append(out, what+": "+ofOneInstall.ReplaceAllString(string(text), "…"))
	}
	mails, passed := in.deliveries(emails, chats)
	for _, e := range mails {
		note("an email", []string{e.To.Address, e.Header.Get("Reply-To"), e.Subject, e.Text, e.HTML})
	}
	for _, sub := range passed {
		sub.ID, sub.CreatedAt = "", time.Time{}
		note("the chat service", sub)
	}
	for _, form := range []string{"f1", "f2", "f3"} {
		for _, line := range in.export(form) {
			delete(line, "id")
			delete(line, "submitted_at")
			note("the export of "+form, line)
		}
	}
	for _, id := range in.messages() {
		note("an agent", in.agentSees(id))
	}
	rows, err := in.s.DB().Query("SELECT value, hits FROM filter_rules")
	if err != nil {
		in.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var value string
		var hits int
		if err := rows.Scan(&value, &hits); err != nil {
			in.t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("the rule for %s: %d", value, hits))
	}
	if err := rows.Err(); err != nil {
		in.t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// TestAPostMeansTheSameHoweverItIsSent: one list of posts, each with what must come of
// it, is sent in three ways, by a browser and by a program.
func TestAPostMeansTheSameHoweverItIsSent(t *testing.T) { // GRD-AC50, GRD-R22, T17-1
	t.Parallel()
	type fields = map[string]string
	const (
		nothing = "Nothing could be read"
		address = "Check the email address"
		needed  = "An email address is needed"
	)
	hello := text("message", "hello")
	link := text("message", `<a href="http://example.org/offer">look</a>`)
	posts := []struct {
		what, path string
		sent       []entry
		to         string // where a browser is sent, or the title of the page it gets
		json       string // what a program is told
		left       *row   // what is stored
	}{
		{"a message", "/f/f2", []entry{text("name", "Ada"), text("email", "ada@example.org"), hello}, "/success", "",
			&row{fields: fields{"name": "Ada", "email": "ada@example.org", "message": "hello"}}},
		{"names and text in any script", "/f/f2", []entry{text("Имя", "Zoë Ünal"), text("名前", "你好,世界"), text("👩‍👩‍👧", "مرحبا 🙂"), text("e\u0301", "e\u0301")}, "/success", "",
			&row{fields: fields{"Имя": "Zoë Ünal", "名前": "你好,世界", "👩‍👩‍👧": "مرحبا 🙂", "e\u0301": "e\u0301"}}},
		{"line ends", "/f/f2", []entry{text("a", "one\r\n\r\ntwo\r\n"), text("b", "one\ntwo\n"), text("c", "\r\n"), text("d", "--\r\n--here--")}, "/success", "",
			&row{fields: fields{"a": "one\r\n\r\ntwo\r\n", "b": "one\ntwo\n", "c": "\r\n", "d": "--\r\n--here--"}}},
		{"what each way writes in its own way", "/f/f2", []entry{text(`say "hi"`, `a&b=c+d %41 %zz ;"x"\`), text("100%41 & more=1+1; x", "="), text("two\r\nlines", " spaces ")}, "/success", "",
			&row{fields: fields{`say "hi"`: `a&b=c+d %41 %zz ;"x"\`, "100%41 & more=1+1; x": "=", "two\r\nlines": " spaces "}}},
		{"fields named as what a file has", "/f/f2", []entry{text("filename", "a"), text("x; filename=y", "b")}, "/success", "", &row{fields: fields{"filename": "a", "x; filename=y": "b"}}},
		{"what is no text", "/f/f2", []entry{text("message", "caf\xe9 \x00 end")}, "/success", "", &row{fields: fields{"message": "caf\ufffd \x00 end"}}},
		{"code", "/f/f2", []entry{text(`<b onclick="x">`, `<script>alert("1")</script>{{.}}`)}, "/success", "", &row{fields: fields{`<b onclick="x">`: `<script>alert("1")</script>{{.}}`}}},
		{"an empty field", "/f/f2", []entry{text("name", ""), hello}, "/success", "", &row{fields: fields{"name": "", "message": "hello"}}},
		{"nothing but an empty field", "/f/f2", []entry{text("message", "")}, "/success", "", &row{fields: fields{"message": ""}}},
		{"a field sent twice", "/f/f2", []entry{text("message", "first"), text("x", "y"), text("message", "second")}, "/success", "", &row{fields: fields{"message": "first", "x": "y"}}},
		{"a field sent twice, empty first", "/f/f2", []entry{text("message", ""), text("message", "second")}, "/success", "", &row{fields: fields{"message": ""}}},
		{"a field without a name", "/f/f2", []entry{text("", "nameless"), hello}, "/success", "", &row{fields: fields{"": "nameless", "message": "hello"}}},

		{"a page to go to", "/f/f2", []entry{text("_redirect", "/other"), hello, text("_subject", "x")}, "/other", "", &row{fields: fields{"message": "hello"}}},
		{"a page the form allows", "/f/f3", []entry{hello, text("_redirect", "https://shop.example/other?a=b")}, "https://shop.example/other?a=b", "", &row{fields: fields{"message": "hello"}}},
		{"a page it does not allow", "/f/f3", []entry{hello, text("_redirect", "https://else.example/")}, "https://shop.example/thanks", "", &row{fields: fields{"message": "hello"}}},
		{"a page to go to in the address", "/f/f2?_redirect=/other", []entry{hello}, "/other", "", &row{fields: fields{"message": "hello"}}},
		{"a page in both places", "/f/f2?_redirect=/other", []entry{hello, text("_redirect", "/mine")}, "/mine", "", &row{fields: fields{"message": "hello"}}},
		{"a field in the address", "/f/f2?message=hello", []entry{text("name", "Ada")}, "/success", "", &row{fields: fields{"name": "Ada"}}},

		{"nothing", "/f/f2", nil, nothing, "no form data\n", nil},
		{"only what is for us", "/f/f2", []entry{text("_redirect", "/other"), text("_subject", "x"), text("_honeypot", "")}, nothing, "no form data\n", nil},
		{"only a field in the address", "/f/f2?message=hello", nil, nothing, "no form data\n", nil},
		{"an address that is none", "/f/f2", []entry{text("email", "ada"), hello}, address, "invalid email\n", nil},
		{"two addresses", "/f/f2", []entry{text("email", "ada@example.org"), text("Email", "eve@example.org")}, address, "invalid email\n", nil},
		{"the hidden field filled in", "/f/f2", []entry{hello, text("_honeypot", "x")}, "/success", "", nil},
		{"the hidden field with a blank, and a page", "/f/f3", []entry{text("_honeypot", " "), hello}, "https://shop.example/thanks", "", nil},
		{"the hidden field left empty", "/f/f2", []entry{text("_honeypot", ""), hello}, "/success", "", &row{fields: fields{"message": "hello"}}},
		{"the hidden field in the address", "/f/f2?_honeypot=x", []entry{hello}, "/success", "", nil},

		{"a link in code", "/f/f2", []entry{link}, "/success", "", &row{fields: fields{"message": link.value}, held: true, score: 6}},
		{"words of the filter", "/f/f2", []entry{text("message", "Casino in a ZEPPELIN")}, "/success", "", &row{fields: fields{"message": "Casino in a ZEPPELIN"}, held: true, score: 10}},
		{"one word of it", "/f/f2", []entry{text("message", "a zeppelin")}, "/success", "", &row{fields: fields{"message": "a zeppelin"}, score: 5}},
		{"letters that are no word", "/f/f2", []entry{text("message", "XKQWRTPL")}, "/success", "", &row{fields: fields{"message": "XKQWRTPL"}, score: 3}},
		{"somebody blocked", "/f/f2", []entry{text("email", "Blocked@Example.org"), hello}, "/success", "", &row{fields: fields{"email": "Blocked@Example.org", "message": "hello"}, held: true, score: 6}},
		{"somebody let in", "/f/f3", []entry{link, text("email", "friend@example.org")}, "https://shop.example/thanks", "", &row{fields: fields{"email": "friend@example.org", "message": link.value}}},
		{"one computer, once", "/f/f2", []entry{text("again", "1")}, "/success", "", &row{fields: fields{"again": "1"}}},
		{"one computer, twice", "/f/f2", []entry{text("again", "2")}, "/success", "", &row{fields: fields{"again": "2"}}},
		{"one computer, too often", "/f/f2", []entry{text("again", "3")}, "/success", "", &row{fields: fields{"again": "3"}, held: true, score: 6}},

		{"a sign-up", "/w/w2", []entry{text("email", "ada@example.org"), text("name", "Ada"), text("city", "Köln")}, "https://shop.example/in?position=1", `{"already_joined":false,"position":1,"success":true}` + "\n",
			&row{email: "ada@example.org", place: 1, fields: fields{"name": "Ada", "city": "Köln"}}},
		{"another, with a page to go to", "/w/w2", []entry{text("_redirect", "/in"), text("email", " Eve <Eve@example.org> "), text("email", "x")}, "/in?position=2", `{"already_joined":false,"position":2,"success":true}` + "\n",
			&row{email: "Eve@example.org", place: 2, fields: fields{}}},
		{"somebody who is on the list", "/w/w2", []entry{text("email", "ada@example.org"), text("city", "Bonn")}, "https://shop.example/in?position=1", `{"already_joined":true,"position":1,"success":true}` + "\n", nil},
		{"the address in the address", "/w/w2?email=kenji@example.org", []entry{text("name", "Kenji")}, "https://shop.example/in?position=3", `{"already_joined":false,"position":3,"success":true}` + "\n",
			&row{email: "kenji@example.org", place: 3, fields: fields{"name": "Kenji"}}},
		{"a sign-up with the hidden field filled in", "/w/w2", []entry{text("_honeypot", "x"), text("email", "ada@example.org")}, "https://shop.example/in?position=4", `{"already_joined":false,"position":4,"success":true}` + "\n", nil},
		{"a sign-up without an address", "/w/w2", []entry{text("name", "Ada")}, needed, "email is required\n", nil},
		{"a sign-up with an empty address", "/w/w2", []entry{text("email", "")}, needed, "email is required\n", nil},
		{"no sign-up at all", "/w/w2", nil, nothing, "email is required\n", nil},
		{"a sign-up with an address that is none", "/w/w2", []entry{text("email", "ada")}, address, "invalid email\n", nil},
		{"a sign-up with a field of two lines", "/w/w2", []entry{text("email", "omar@example.org"), text("a\r\nb", "1\r\n2")}, "https://shop.example/in?position=4", `{"already_joined":false,"position":4,"success":true}` + "\n",
			&row{email: "omar@example.org", place: 4, fields: fields{"a\r\nb": "1\r\n2"}}},

		{"a form that is gone", "/f/gone", []entry{hello}, "This form is no longer here", `{"error":"form not found"}` + "\n", nil},
		{"a list that is gone", "/w/gone", []entry{text("email", "ada@example.org")}, "This list is no longer here", `{"error":"waitlist not found"}` + "\n", nil},
	}
	emails, chats := 4, 0 // a confirmation for each address that joined
	for _, p := range posts {
		if p.left != nil && !p.left.held && strings.HasPrefix(p.path, "/f/") {
			emails, chats = emails+1, chats+1
		}
	}

	for who, accept := range map[string]string{"a browser": chrome, "a program": asJSON} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			ways := []struct {
				how string
				put func(...entry) (kind, body string)
			}{{"as always", asAlways}, {"in parts", inParts}, {"in parts, by a program", byAProgram}}
			led := make([][]string, len(ways)) // what the posts led to
			send := func(t *testing.T, n int) {
				t.Parallel()
				way, in := ways[n], newInstall(t)
				for i, p := range posts {
					where := fmt.Sprintf("GRD-AC50 %s, sent %s: %s", who, way.how, p.what)
					ip := fmt.Sprintf("2001:db8::%x", i+1)
					if strings.HasPrefix(p.what, "one computer") {
						ip = "2001:db8:1::1"
					}
					kind, body := way.put(p.sent...)
					_, had := lastOf(t, in.s, p.path)
					a := newVisitor(t, in.r).sendsFrom(ip, p.path, accept, kind, strings.NewReader(body))
					left, has := lastOf(t, in.s, p.path)

					taken := strings.Contains(p.to, "/")
					switch wantJSON := p.json; {
					case accept == chrome && taken:
						if a.status != http.StatusFound || a.to != p.to {
							t.Errorf("%s: %d, to %q, want %q: %.200q", where, a.status, a.to, p.to, a.words)
						}
					case accept == chrome:
						if a.status < 400 || a.status > 499 || !strings.Contains(a.words, p.to) {
							t.Errorf("%s: %d, to %q, %q, want the page %q", where, a.status, a.to, a.words, p.to)
						}
					default:
						if wantJSON == "" {
							wantJSON = `{"success":true}` + "\n"
						}
						if a.body != wantJSON || taken != (a.status == http.StatusOK) {
							t.Errorf("%s: %d %q, want %q", where, a.status, a.body, wantJSON)
						}
					}
					publicHeaders(t, where, a)
					switch {
					case p.left == nil && has != had:
						t.Errorf("%s: it is stored: %+v", where, left)
					case p.left != nil && (has != had+1 || !reflect.DeepEqual(left, *p.left)):
						t.Errorf("%s: %d more are stored, the last %q %+v, want one: %q %+v", where, has-had, left.fields, left, p.left.fields, *p.left)
					}
				}
				if !t.Failed() && accept == chrome { // or it can't lead to the right things
					led[n] = in.ledTo(emails, chats)
				}
			}
			t.Run("all", func(t *testing.T) { // ends when each has
				for n, way := range ways {
					t.Run(way.how, func(t *testing.T) { send(t, n) })
				}
			})
			if t.Failed() {
				return
			}
			first := led[0]
			for n, led := range led[1:] {
				for i := range max(len(led), len(first)) {
					if i >= len(led) || i >= len(first) || led[i] != first[i] {
						t.Fatalf("GRD-AC50 %s, sent %s: it leads to %d things, and as always to %d; from the %d. on they differ:\n%.900q\nas always:\n%.900q",
							who, ways[n+1].how, len(led), len(first), i+1, led[min(i, len(led)):min(i+1, len(led))], first[min(i, len(first)):min(i+1, len(first))])
					}
				}
			}
			if accept == chrome && len(first) < 60 {
				t.Errorf("GRD-AC50 the posts led to %d things only, so this tests nothing", len(first))
			}
		})
	}
}

// refused fails unless a post is refused as one that can't be read, or as too long, and
// nothing is stored.
func (p place) refused(t *testing.T, r http.Handler, s *store.Store, where, title, kind string, body func() io.Reader) {
	t.Helper()
	before := everything(t, s)
	ownPage(t, where, newVisitor(t, r).sendsFrom("", p.path, chrome, kind, body()), http.StatusBadRequest, notSent(p.noun), title)
	if a := newVisitor(t, r).sendsFrom("", p.path, asJSON, kind, body()); a.status != http.StatusBadRequest || a.body != "bad request\n" {
		t.Errorf("%s, by a program: %d %q, want 400 and \"bad request\"", where, a.status, a.body)
	}
	if after := everything(t, s); after != before {
		t.Errorf("%s: something is stored:\n%s\nbefore: %s", where, after, before)
	}
}

const (
	noForm      = `\bThe form could not be read\b`
	aLotTooLong = `\bThat was too long\b`
)

// brokenOff is a body that ends with an error, as one does when the connection is lost.
func brokenOff(body string) io.Reader {
	return io.MultiReader(strings.NewReader(body), readerOf(func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }))
}

type readerOf func([]byte) (int, error)

func (r readerOf) Read(p []byte) (int, error) { return r(p) }

func TestAPostThatBreaksOffIsNotTaken(t *testing.T) { // GRD-AC50, T17-5
	t.Parallel()
	r, s, places := public(t, nil)
	_, body := inParts(text("email", "a@b.co"), chosen("cv", "a", "%PDF"))
	const kind = "multipart/form-data; boundary=cut" // a short one, as every byte is a post
	body = strings.ReplaceAll(strings.ReplaceAll(body, boundary, "cut"), "application/octet-stream", "a/b")
	whole := len(body) - len("\r\n") // the end of the last line is no part of it
	for i, p := range places {
		if a := newVisitor(t, r).sends(p.path, chrome, kind, body[:whole]); a.status != http.StatusFound {
			t.Errorf("GRD-AC50 %s, whole: %d, want that it is taken: %q", p.what, a.status, a.words)
		}
		before := everything(t, s)
		for at := i; at < whole; at += 2 { // every place is cut once, at one address or the other
			var cut io.Reader = strings.NewReader(body[:at])
			if at/2%2 == 1 {
				cut = brokenOff(body[:at])
			}
			a := newVisitor(t, r).sendsFrom("", p.path, chrome, kind, cut)
			if a.status != http.StatusBadRequest || !strings.Contains(a.words, "The form could not be read") {
				t.Fatalf("GRD-AC50 %s, broken off after %d of %d bytes, %q: %d, to %q, %q; want the page that it can't be read", p.what, at, whole, body[max(at-30, 0):at], a.status, a.to, a.words)
			}
		}
		if after := everything(t, s); after != before {
			t.Errorf("GRD-AC50 %s, broken off: something is stored:\n%s\nbefore: %s", p.what, after, before)
		}
		p.refused(t, r, s, "GRD-AC50 "+p.what+", broken off", noForm, kind, func() io.Reader { return brokenOff(body[:whole-9]) })
	}
}

// manyParts is a post with an address and so many parts in all.
func manyParts(n int) string {
	fields := []entry{text("email", "ada@example.org")}
	for i := range n - 1 {
		fields = append(fields, text(fmt.Sprint("f", i), "x"))
	}
	_, body := inParts(fields...)
	return body
}

func TestWhatIsNoFormInPartsIsNotTaken(t *testing.T) { // GRD-AC50, T17-4, T17-5
	t.Parallel()
	r, s, places := public(t, nil)
	_, body := inParts(text("email", "ada@example.org"), text("message", "zz-typed"))
	// The headers of the last part, from its first line to the empty one.
	withHeaders := func(more string) string {
		return strings.Replace(body, "name=\"message\"\r\n", "name=\"message\"\r\n"+more, 1)
	}
	const disposition = "Content-Disposition: form-data; name=\"message\"\r\n"
	padded := func(size int) string {
		const start = "X-More: "
		return withHeaders(start + strings.Repeat("a", size-len(disposition)-len(start)-len("\r\n")) + "\r\n")
	}
	manyLines := func(size int) string {
		var more strings.Builder
		for i := 0; more.Len() < size; i++ {
			fmt.Fprintf(&more, "X-%d: a\r\n", i)
		}
		return withHeaders(more.String())
	}
	for _, p := range places {
		for what, sent := range map[string]struct{ kind, body string }{
			"that is empty":                       {inPartsType, ""},
			"with another boundary":               {"multipart/form-data; boundary=other", body},
			"that says no boundary":               {"multipart/form-data", body},
			"with an empty boundary":              {`multipart/form-data; boundary=""`, body},
			"with a boundary that is a bit of it": {"multipart/form-data; boundary=" + boundary[:9], body},
			"that is one of the usual kind":       {inPartsType, "email=ada%40example.org&message=hello"},
			"with a head that is none":            {inPartsType, withHeaders("zz-typed nothing\r\n")},
			"with a head of a file that is none":  {inPartsType, strings.Replace(body, "name=\"message\"\r\n", "name=\"cv\"; filename=\"a.pdf\"\r\nzz-typed nothing\r\n", 1)},
			"with 1,001 parts":                    {inPartsType, manyParts(1001)},
			"with 20,000 parts":                   {inPartsType, manyParts(20000)},
			"with a part with a header of 9 KB":   {inPartsType, padded(9 << 10)},
			"with a part with headers of 9 KB":    {inPartsType, manyLines(9 << 10)},
			"with a file's name of 9 KB":          {inPartsType, strings.Replace(body, "name=\"message\"\r\n", "name=\"cv\"; filename=\""+strings.Repeat("a", 9<<10)+"\"\r\n", 1)},
		} {
			p.refused(t, r, s, fmt.Sprintf("GRD-AC50 a post to %s %s", p.what, what), noForm, sent.kind, func() io.Reader { return strings.NewReader(sent.body) })
		}
		// The other side of each limit, and what the standard (RFC 2046, 5.1.1) allows.
		for what, sent := range map[string]struct{ kind, body string }{
			"with 1,000 parts":                      {inPartsType, manyParts(1000)},
			"with a part with a header of 8,000":    {inPartsType, padded(8000)},
			"with a part with headers of 7,900":     {inPartsType, manyLines(7800)},
			"with its kind in capitals":             {"Multipart/Form-Data; charset=utf-8; Boundary=\"" + boundary + "\"", body},
			"with words before the first part":      {inPartsType, "This is a form in parts.\r\n\r\n" + body},
			"with words after the last part":        {inPartsType, body + "And that was it.\r\n"},
			"that names the kind of a field's text": {inPartsType, withHeaders("Content-Type: text/plain; charset=utf-8\r\n")},
		} {
			_, had := lastOf(t, s, p.path)
			email := strings.NewReplacer("ada@example.org", fmt.Sprintf("p%d@example.org", len(what)*100+had)).Replace(sent.body)
			a := newVisitor(t, r).sends(p.path, chrome, sent.kind, email)
			left, has := lastOf(t, s, p.path)
			if a.status != http.StatusFound || has != had+1 || left.fields["message"] != "zz-typed" && left.fields["f998"] != "x" {
				t.Errorf("GRD-AC50 a post to %s %s: %d %q, %d more are stored, the last %.200q; want it taken", p.what, what, a.status, a.words, has-had, fmt.Sprint(left.fields))
			}
		}
		// Only this one kind is read in parts: the rest is as before.
		kind := strings.Replace(inPartsType, "form-data", "mixed", 1)
		if a := newVisitor(t, r).sends(p.path, chrome, kind, body); a.status != http.StatusBadRequest || !strings.Contains(a.words, "Nothing could be read") {
			t.Errorf("GRD-AC50 a post to %s as multipart/mixed: %d %q, want that nothing could be read", p.what, a.status, a.words)
		}
	}
}

// TestTextHasOneLimitHoweverItIsSent: 64 KB, of what is sent as always all of it, and
// in parts the names and the values. In a file's place that is the file's name.
func TestTextHasOneLimitHoweverItIsSent(t *testing.T) { // GRD-AC50, T17-2
	t.Parallel()
	const limit = 64 << 10
	r, s, places := public(t, nil)
	email := text("email", "ada@example.org")
	// filledUp is these fields and one more, so that together they are so long.
	filledUp := func(size int, fields ...entry) []entry {
		for _, f := range fields {
			size -= len(f.name) + len(f.value)
		}
		return append(slices.Clone(fields), text("message", strings.Repeat("a", size-len("message"))))
	}
	eight := []entry{email}
	for i := range 8 {
		eight = append(eight, text(strings.Repeat(string(rune('a'+i)), 100), strings.Repeat("é", 3000)))
	}
	small := []entry{email}
	for i := range 900 { // with what stands around each it is more than 64 KB
		small = append(small, text(fmt.Sprintf("field%d", i), "yes"))
	}
	photos := func(length int) (out []entry) {
		out = append(out, email)
		for i := range 100 {
			out = append(out, chosen(fmt.Sprint("photo", i), strings.Repeat("a", length)+".jpg", "x"))
		}
		return out
	}
	_, short := asAlways(email, text("message", ""))
	for _, p := range places {
		taken := func(what string, put func(...entry) (string, string), fields []entry) {
			t.Helper()
			where := fmt.Sprintf("GRD-AC50 to %s, %s", p.what, what)
			_, had := lastOf(t, s, p.path)
			kind, body := put(slices.Concat([]entry{text("email", fmt.Sprintf("p%02d@example.org", had+10))}, fields[1:])...)
			a := newVisitor(t, r).sends(p.path, chrome, kind, body)
			left, has := lastOf(t, s, p.path)
			if a.status != http.StatusFound || has != had+1 {
				t.Errorf("%s: %d %q, and %d more are stored; want it taken", where, a.status, a.words, has-had)
				return
			}
			for _, f := range fields[1:] {
				if !f.file && left.fields[f.name] != f.value {
					t.Errorf("%s: of the field %.20q %d bytes are stored, want %d", where, f.name, len(left.fields[f.name]), len(f.value))
				}
			}
		}
		tooLong := func(what string, put func(...entry) (string, string), fields []entry) {
			t.Helper()
			kind, body := put(fields...)
			p.refused(t, r, s, fmt.Sprintf("GRD-AC50 to %s, %s", p.what, what), aLotTooLong, kind, func() io.Reader { return strings.NewReader(body) })
		}
		always := func(size int) []entry { return []entry{email, text("message", strings.Repeat("a", size-len(short)))} }
		taken("as always, as long as it may be", asAlways, always(limit))
		tooLong("as always, one letter more", asAlways, always(limit+1))
		for how, put := range map[string]func(...entry) (string, string){"in parts": inParts, "in parts by a program": byAProgram} {
			taken(how+", as long as it may be", put, filledUp(limit, email))
			tooLong(how+", one letter more", put, filledUp(limit+1, email))
			taken(how+", as long as it may be, in ten fields", put, filledUp(limit, eight...))
			tooLong(how+", one letter more, in ten fields", put, filledUp(limit+1, eight...))
			tooLong(how+", a name that is too long, in many fields", put, append(photos(700), text("message", "hello")))
			taken(how+", with 100 files", put, photos(20))
			taken(how+", with a file larger than that", put, append(filledUp(60<<10, email), chosen("cv", "cv.pdf", strings.Repeat(content, 5000))))
			tooLong(how+", with a file too", put, append([]entry{email, chosen("cv", "cv.pdf", "%PDF")}, filledUp(limit+1)...))
			taken(how+", with 900 small fields", put, small)
		}
		taken("as always, with 900 small fields", asAlways, small)

		// What has no end is not read to the end.
		head, tail := around(text("message", ""), email)
		var last *feed
		p.refused(t, r, s, "GRD-AC50 to "+p.what+", in parts, text without an end", aLotTooLong, inPartsType, func() io.Reader {
			last = &feed{t: t, head: head, fill: content, n: 1 << 40, tail: tail, length: -1}
			return last
		})
		if last.read > 1<<20 {
			t.Errorf("GRD-AC50 to %s: %d bytes of a text without an end are read, and 64 KB may be sent", p.what, last.read)
		}
	}
}

func TestAChosenFileIsNamedAndNotKept(t *testing.T) { // GRD-AC51, GRD-D26, T17-3
	t.Parallel()
	in := newInstall(t)
	where := "GRD-D26 a message with a file"
	const kept, note = "zz-content", "cv.pdf (file not kept)"
	kind, body := inParts(text("name", "Ada"), text("email", "ada@example.org"), chosen("cv", "cv.pdf", "%PDF "+kept), text("message", "hello"))
	if a := newVisitor(t, in.r).sends("/f/f2", chrome, kind, body); a.status != http.StatusFound || a.to != "/success" {
		t.Fatalf("%s: %d, to %q, %q; want it taken", where, a.status, a.to, a.words)
	}
	left, _ := lastOf(t, in.s, "/f/f2")
	if want := map[string]string{"name": "Ada", "email": "ada@example.org", "cv": note, "message": "hello"}; !maps.Equal(left.fields, want) || left.held || left.score != 0 {
		t.Errorf("%s: stored is %+v, want %q", where, left, want)
	}
	id := in.messages()[0]
	shown := map[string]string{}
	page := must(t, in.owner.get("/admin/forms/f2/submissions/"+id), 200)
	shown["its page"] = mainOf(page).words
	mails, passed := in.deliveries(1, 1)
	shown["the email"], shown["the styled email"] = mails[0].Text, mails[0].Page.Text()
	shown["the chat service"] = passed[0].Data["cv"]
	shown["the export"] = in.export("f2")[0]["cv"]
	shown["what an agent sees"] = in.agentSees(id)
	for what, words := range shown {
		if !strings.Contains(words, note) {
			t.Errorf("%s: %s does not say %q: %.600q", where, what, note, words)
		}
		if strings.Contains(words, kept) {
			t.Errorf("%s: %s has what is in the file: %.600q", where, what, words)
		}
	}
	if strings.Contains(mails[0].Raw, kept) || strings.Contains(page.body, kept) {
		t.Errorf("%s: what is in the file is in the email or on the page", where)
	}

	kind, body = inParts(chosen("cv", "cv.pdf", "%PDF"), text("email", "ada@example.org"))
	if a := newVisitor(t, in.r).sends("/w/w1", chrome, kind, body); a.status != http.StatusFound || a.to != "/success?position=1" {
		t.Errorf("GRD-D26 a sign-up with a file: %d, to %q, %q", a.status, a.to, a.words)
	}
	if left, _ := lastOf(t, in.s, "/w/w1"); left.email != "ada@example.org" || !maps.Equal(left.fields, map[string]string{"cv": note}) {
		t.Errorf("GRD-D26 a sign-up with a file: stored is %+v", left)
	}
	if a := must(t, in.owner.get("/admin/waitlists/w1/export"), 200); !strings.Contains(a.body, note) {
		t.Errorf("GRD-D26 the export of a waitlist does not say %q: %q", note, a.body)
	}
}

// TestAFieldForAFile: what each combination of files and texts becomes.
func TestAFieldForAFile(t *testing.T) { // GRD-D25, GRD-AC51, T17-3, T17-7
	t.Parallel()
	in := newInstall(t)
	type fields = map[string]string
	const (
		address = "Check the email address"
		needed  = "An email address is needed"
		nothing = "Nothing could be read"
	)
	email, hello, none := text("email", "ada@example.org"), text("message", "hello"), chosen("cv", "", "")
	cv := chosen("cv", "cv.pdf", "%PDF")
	for _, tt := range []struct {
		what, path string
		sent       []entry
		to         string // or the title of the page
		left       fields // nil when nothing is stored
	}{
		{"only a file", "/f/f2", []entry{cv}, "/success", fields{"cv": "cv.pdf (file not kept)"}},
		{"a file with nothing in it", "/f/f2", []entry{chosen("cv", "cv.pdf", "")}, "/success", fields{"cv": "cv.pdf (file not kept)"}},
		{"nothing chosen", "/f/f2", []entry{hello, none}, "/success", fields{"message": "hello"}},
		{"nothing chosen, and nothing else", "/f/f2", []entry{none, chosen("photo", "", "")}, nothing, nil},
		{"several files of one field", "/f/f2", []entry{cv, chosen("cv", "second.pdf", "%PDF")}, "/success", fields{"cv": "cv.pdf (file not kept)"}},
		{"nothing chosen, and a text of the same name", "/f/f2", []entry{none, text("cv", "I have none")}, "/success", fields{"cv": "I have none"}},
		{"a text, and a file of the same name", "/f/f2", []entry{text("cv", "see the file"), cv}, "/success", fields{"cv": "see the file"}},
		{"a file, and a text of the same name", "/f/f2", []entry{cv, text("cv", "see the file")}, "/success", fields{"cv": "cv.pdf (file not kept)"}},
		{"a file without a field's name", "/f/f2", []entry{hello, chosen("", "cv.pdf", "%PDF")}, "/success", fields{"message": "hello", "": "cv.pdf (file not kept)"}},
		{"text that looks like a file", "/f/f2", []entry{text("cv", "paper.pdf (file not kept)")}, "/success", fields{"cv": "paper.pdf (file not kept)"}},

		// The words in brackets after an address are a comment (RFC 5322, 3.2.2), so a
		// reader of addresses takes this one.
		{"a file in the place of the address", "/f/f2", []entry{chosen("email", "cv.pdf", "%PDF"), hello}, address, nil},
		{"one named like an address", "/f/f2", []entry{chosen("email", "ada@example.org", "%PDF"), hello}, address, nil},
		{"one named like an address with a name", "/f/f2", []entry{chosen("Email", "Ada <ada@example.org>", "%PDF"), hello}, address, nil},
		{"a file and then an address", "/f/f2", []entry{chosen("email", "eve@example.org", "%PDF"), email}, address, nil},
		{"an address and then a file", "/f/f2", []entry{email, chosen("email", "eve@example.org", "%PDF")}, "/success", fields{"email": "ada@example.org"}},
		{"no file in the place of the address", "/f/f2", []entry{chosen("email", "", ""), hello}, "/success", fields{"message": "hello"}},
		{"a sign-up with a file in the place of the address", "/w/w2", []entry{chosen("email", "cv.pdf", "%PDF"), text("name", "Ada")}, address, nil},
		{"a sign-up with one named like an address", "/w/w2", []entry{chosen("email", "ada@example.org", "%PDF")}, address, nil},
		{"a sign-up with no file in the place of the address", "/w/w2", []entry{chosen("email", "", ""), text("name", "Ada")}, needed, nil},
		{"a sign-up with nothing chosen", "/w/w2", []entry{chosen("email", "", "")}, nothing, nil},

		// What is for us alone.
		{"a file as the page to go to", "/f/f3", []entry{hello, chosen("_redirect", "other", "x")}, "https://shop.example/thanks", fields{"message": "hello"}},
		{"a file as the hidden field", "/f/f2", []entry{hello, chosen("_honeypot", "x", "x")}, "/success", nil},
		{"no file as the hidden field", "/f/f2", []entry{hello, chosen("_honeypot", "", "")}, "/success", fields{"message": "hello"}},
		{"only a file that is for us", "/f/f2", []entry{chosen("_subject", "x", "x")}, nothing, nil},
	} {
		for how, put := range map[string]func(...entry) (string, string){"by a browser": inParts, "by a program": byAProgram} {
			where := fmt.Sprintf("GRD-AC51 %s, %s", tt.what, how)
			_, had := lastOf(t, in.s, tt.path)
			kind, body := put(tt.sent...)
			a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8:%x::%x", len(how), len(where)*1000+had), tt.path, chrome, kind, strings.NewReader(body))
			left, has := lastOf(t, in.s, tt.path)
			if strings.Contains(tt.to, "/") && (a.status != http.StatusFound || a.to != tt.to) ||
				!strings.Contains(tt.to, "/") && (a.status != http.StatusBadRequest || !strings.Contains(a.words, tt.to)) {
				t.Errorf("%s: %d, to %q, %q; want %q", where, a.status, a.to, a.words, tt.to)
			}
			switch {
			case tt.left == nil && has != had:
				t.Errorf("%s: it is stored: %+v", where, left)
			case tt.left != nil && (has != had+1 || !maps.Equal(left.fields, tt.left) || left.held || left.score != 0):
				t.Errorf("%s: %d more are stored, the last %+v, want one: %q", where, has-had, left, tt.left)
			}
		}
	}
}

// TestAFilesNameIsTextLikeAnyOther: of a name only what stands after the last folder is
// shown, as what it is.
func TestAFilesNameIsTextLikeAnyOther(t *testing.T) { // GRD-AC51, T17-3
	t.Parallel()
	in := newInstall(t)
	const notKept = " (file not kept)"
	long := strings.Repeat("long ", 500) + "name.pdf"
	n := 0
	for sent, want := range map[string]string{ // as it stands in the header
		`filename="cv.pdf"`:                        "cv.pdf",
		`filename=cv.pdf`:                          "cv.pdf",
		`filename="C:\fakepath\cv.pdf"`:            "cv.pdf",
		`filename="C:\new\test\report.pdf"`:        "report.pdf",
		`filename="\\\\server\\share\\report.pdf"`: "report.pdf",
		`filename="/home/ada/cv.pdf"`:              "cv.pdf",
		`filename="../../../etc/passwd"`:           "passwd",
		`filename="C:\a/b\c.txt"`:                  "c.txt",
		`filename=".htaccess"`:                     ".htaccess",
		`filename="Größe 你好 👩‍👩‍👧.pdf"`:            "Größe 你好 👩‍👩‍👧.pdf",
		`filename="my %22last%22 cv.pdf"`:          `my "last" cv.pdf`,
		`filename="my \"last\" cv.pdf"`:            `my "last" cv.pdf`,
		`filename="100% %41 %2F.pdf"`:              "100% %41 %2F.pdf",
		`filename="a; b=c & d.pdf"`:                "a; b=c & d.pdf",
		`filename="<img src=x onerror=alert(1)>"`:  "<img src=x onerror=alert(1)>",
		`filename="{{.}} =1+1.csv"`:                "{{.}} =1+1.csv",
		"filename=\"invoice\u202efdp.exe\"":        "invoice\u202efdp.exe",
		`filename*=UTF-8''na%C3%AFve.pdf`:          "naïve.pdf",
		`filename="blob"`:                          "blob",
		`filename="cv.pdf (file not kept)"`:        "cv.pdf (file not kept)",
		`filename="` + long + `"`:                  long,
	} {
		n++
		where := fmt.Sprintf("GRD-AC51 a file with %.60s", sent)
		_, body := inParts(chosen("cv", "zz-here", "%PDF zz-content"))
		body = strings.Replace(body, `filename="zz-here"`, sent, 1)
		a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8::%x", n), "/f/f2", chrome, inPartsType, strings.NewReader(body))
		left, has := lastOf(t, in.s, "/f/f2")
		if a.status != http.StatusFound || has != n || !maps.Equal(left.fields, map[string]string{"cv": want + notKept}) {
			t.Fatalf("%s: %d %q, stored is %.200q, want %.200q", where, a.status, a.words, fmt.Sprint(left.fields), want+notKept)
		}
		ids := in.messages()
		page := must(t, in.owner.get("/admin/forms/f2/submissions/"+ids[len(ids)-1]), 200)
		if want != "invoice\u202efdp.exe" && !strings.Contains(strings.Join(strings.Fields(page.words), " "), want+notKept) {
			t.Errorf("%s: its page does not say %.200q", where, want)
		}
		for _, el := range page.elements {
			if el.name == "img" || el.attr("onerror") != "" {
				t.Errorf("%s: the name became a part of the page: <%s>", where, el.name)
			}
		}
	}
	for _, line := range in.export("f2") {
		if strings.HasPrefix(line["cv"], "=") {
			t.Errorf("GRD-AC51 the export has a formula: %q", line["cv"])
		}
	}

	// A header that makes no sense: what is in the file is not taken for text, whatever
	// the answer is.
	for _, sent := range []string{`filename="a.pdf"; filename="b.pdf"`, `filename=`, `filename=""`, `filename="a.pdf`, `filename="/"`, `filename="C:\"`, `filename="a/"`, `filename=" "`, `filename*=UTF-9''a.pdf`, `filename*0="a"; filename*1=".pdf"`, "filename=\"\x00\"", "FILENAME=\"a.pdf\""} {
		for _, p := range []string{"/f/f2", "/w/w1"} {
			n++
			_, body := inParts(text("email", fmt.Sprintf("p%d@example.org", n)), chosen("cv", "zz-here", "%PDF zz-content"))
			body = strings.Replace(body, `filename="zz-here"`, sent, 1)
			a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8::%x", n), p, chrome, inPartsType, strings.NewReader(body))
			if a.status != http.StatusFound && a.status != http.StatusBadRequest {
				t.Errorf("GRD-AC51 a file with %s, to %s: %d", sent, p, a.status)
			}
			if left, _ := lastOf(t, in.s, p); strings.Contains(fmt.Sprint(left.fields), "zz-content") {
				t.Errorf("GRD-AC51 a file with %s, to %s: what is in it is stored: %q", sent, p, left.fields)
			}
		}
	}
}

// TestAFileMakesNoMessageLookLikeSpam: a camera's names are no words, and two of them
// were enough. All that is typed is judged as always.
func TestAFileMakesNoMessageLookLikeSpam(t *testing.T) { // GRD-AC51, T17-3
	t.Parallel()
	in := newInstall(t)
	if err := in.s.CreateForm(store.Form{ID: "f4", Name: "Strict", SpamThreshold: screen.MinThreshold}); err != nil {
		t.Fatal(err)
	}
	hello := text("message", "Hello, the photos are here.")
	photos := []entry{chosen("photo1", "IMG_4711.JPG", "x"), chosen("photo2", "IMG_4712.JPG", "x"), chosen("photo3", "DSC_0042.JPG", "x")}
	scans := []entry{chosen("a", "XKQWRTPL-2291.pdf", "x"), chosen("b", "aGVsbG8gV29ybGQ.png", "x"), chosen("name", "bcdfghjk.pdf", "x"), chosen("c", "WhatsApp Image 2026-12-22 at 10.14.03.jpeg", "x"), chosen("d", "mtlg_dwg_rvt.dwg", "x")}
	odd := text("message", "XKQWRTPL")
	for i, tt := range []struct {
		what  string
		sent  []entry
		score int
		held  bool // by a form with the usual limit
	}{
		{"photos", append([]entry{hello}, photos...), 0, false},
		{"only photos", photos, 0, false},
		{"scans", append([]entry{hello}, scans...), 0, false},
		{"photos and odd words", append([]entry{odd}, photos...), 3, false},
		{"a photo and a link in code", append([]entry{text("message", `<a href="http://example.org/offer">look</a>`)}, photos...), 6, true},
		{"a photo from somebody blocked", append([]entry{text("email", "blocked@example.org")}, photos...), 6, true},
		{"odd words that say they are a file", []entry{text("photo", "XKQWRTPL.JPG (file not kept)")}, 3, false},
	} {
		for _, form := range []string{"f2", "f4"} {
			held := tt.held || form == "f4" && tt.score > 0
			score := tt.score
			if form == "f4" && strings.Contains(tt.what, "blocked") {
				score = screen.MinThreshold // a rule counts as much as the limit
			}
			kind, body := inParts(tt.sent...)
			a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8::%x", i+1), "/f/"+form, chrome, kind, strings.NewReader(body))
			if left, _ := lastOf(t, in.s, "/f/"+form); a.status != http.StatusFound || left.held != held || left.score != score {
				t.Errorf("GRD-AC51 %s, to the form %s: %d, held %v with a score of %d, want %v with %d: %q", tt.what, form, a.status, left.held, left.score, held, score, left.fields)
			}
		}
	}
}

// way is one way to send a form.
type way struct {
	how string
	put func(...entry) (kind, body string)
}

// inPartsWays are the ways that a file can be sent, and allWays the ones for text.
var (
	inPartsWays = []way{{"in parts", inParts}, {"in parts, by a program", byAProgram}}
	allWays     = append([]way{{"as always", asAlways}}, inPartsWays...)
)

// judged sends a message and fails unless it is stored with this score, held or not. It
// returns what the filter noted of one that is held, and whether it went as it should.
func (in *anInstall) judged(where string, w way, ip, form string, score int, held bool, sent ...entry) ([]store.SpamSignal, bool) {
	in.t.Helper()
	kind, body := w.put(sent...)
	_, had := lastOf(in.t, in.s, "/f/"+form)
	a := newVisitor(in.t, in.r).sendsFrom(ip, "/f/"+form, chrome, kind, strings.NewReader(body))
	left, has := lastOf(in.t, in.s, "/f/"+form)
	if a.status != http.StatusFound || has != had+1 || left.score != score || left.held != held {
		in.t.Errorf("%s: %d, %d more are stored, the last held %v with a score of %d, want %v with %d: %q", where, a.status, has-had, left.held, left.score, held, score, left.fields)
		return nil, false
	}
	ids := in.messages()
	why, err := in.s.SubmissionSignals(ids[len(ids)-1])
	if err != nil {
		in.t.Fatal(err)
	}
	return why, true
}

// TestAnAdvertInAFilesNameIsJudgedAsTyped: the filter reads a file's name as it reads
// the same words in a text field, but for the check of letters that are no word. What is
// a file is known from how it was sent, never from the words behind the name.
func TestAnAdvertInAFilesNameIsJudgedAsTyped(t *testing.T) { // GRD-AC51, GRD-AC50, T17-3
	t.Parallel()
	in := newInstall(t)
	if err := in.s.CreateForm(store.Form{ID: "f5", Name: "Lower", SpamThreshold: 5}); err != nil {
		t.Fatal(err)
	}
	const notKept, letters = " (file not kept)", "xkqzvtr.jpg (file not kept)"
	hello := text("message", "Hello, here it is.")
	n := 0
	judged := func(what string, w way, form string, score int, held bool, check screen.Check, sent ...entry) {
		t.Helper()
		n++
		where := fmt.Sprintf("GRD-AC51 %s, sent %s, to the form %s", what, w.how, form)
		why, ok := in.judged(where, w, fmt.Sprintf("2001:db8::%x", n), form, score, held, sent...)
		if ok && held && !slices.ContainsFunc(why, func(s store.SpamSignal) bool { return s.Check == check && s.Field == "cv" }) {
			t.Errorf("%s: it is held for %+v, want %s in the field cv", where, why, check)
		}
	}

	for _, tt := range []struct {
		what, form, file string
		score            int
		held             bool
		check            screen.Check
		typedToo         int // what the check of letters adds when it is typed
	}{
		{"a link in code", "f2", `<a href="www.example.org">.jpg`, 6, true, screen.CheckMarkup, 0},
		{"a link in the code of a forum", "f2", "[url=example.org]offer.pdf", 6, true, screen.CheckMarkup, 0},
		{"two words of the filter", "f2", "casino viagra.pdf", 10, true, screen.CheckKeyword, 0},
		{"one word of it", "f2", "casino.pdf", 5, false, "", 0},
		{"a word the owner blocks and one of the filter", "f2", "Zeppelin casino.pdf", 10, true, screen.CheckKeyword, 0},
		{"a word the owner blocks", "f5", "ZEPPELIN.pdf", 5, true, screen.CheckKeyword, 0},
		{"two links", "f2", "www.example.org www.example.com.pdf", 2, false, "", 0},
		{"an advert and letters that are no word", "f2", "XKQWRTPL casino viagra.pdf", 10, true, screen.CheckKeyword, 3},
	} {
		for _, w := range inPartsWays {
			judged(tt.what+" as a file's name", w, tt.form, tt.score, tt.held, tt.check, hello, chosen("cv", tt.file, "x"))
		}
		for _, w := range allWays {
			judged(tt.what+" as typed", w, tt.form, tt.score+tt.typedToo, tt.held, tt.check, hello, text("cv", tt.file+notKept))
		}
	}

	for _, w := range allWays {
		judged("letters typed as if they were a file", w, "f2", 3, false, "", hello, text("cv", letters))
	}
	for _, w := range inPartsWays {
		file := chosen("cv", "xkqzvtr.jpg", "x")
		judged("letters as a file's name", w, "f2", 0, false, "", hello, file)
		judged("letters typed so, beside a file", w, "f2", 3, false, "", text("photo", letters), file)
		judged("letters typed so, and a file of the same field", w, "f2", 3, false, "", text("cv", letters), file)
		judged("a file, and letters typed so in the same field", w, "f2", 0, false, "", file, text("cv", letters))
		judged("letters typed so, and nothing chosen in the same field", w, "f2", 3, false, "", chosen("cv", "", ""), text("cv", letters))
	}
}

// TestTheFilterNeverSeesTheWordsBehindAFilesName: an owner may block "file" or "kept".
// Who types those words is judged by them, and so is a file with them in its own name.
func TestTheFilterNeverSeesTheWordsBehindAFilesName(t *testing.T) { // GRD-AC51, GRD-D26, T17-3
	t.Parallel()
	in := newInstall(t)
	// Each counts 5, and a form holds from 6 on. The last one begins in a name.
	for _, word := range []string{"file", "kept", "invoice", "png (file"} {
		must(t, in.owner.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"keyword"}, "value": {word}}), http.StatusSeeOther)
	}
	hello, photo := text("message", "Hello, here it is."), chosen("file", "photo.jpg", "x")
	// noName is a file whose name can't be read as one.
	noName := func(fields ...entry) (kind, body string) {
		kind, body = inParts(fields...)
		return kind, strings.Replace(body, `filename="zz-here"`, `filename="photos/"`, 1)
	}
	for i, tt := range []struct {
		what  string
		ways  []way
		sent  []entry
		score int
		held  bool
		left  map[string]string // beside the message: what everybody sees
	}{
		{"a file", inPartsWays, []entry{hello, photo}, 0, false, map[string]string{"file": "photo.jpg (file not kept)"}},
		{"only a file", inPartsWays, []entry{photo}, 0, false, map[string]string{"file": "photo.jpg (file not kept)"}},
		{"three files", inPartsWays, []entry{hello, photo, chosen("cv", "a.png", "x"), chosen("name", "me.jpg", "x")}, 0, false,
			map[string]string{"file": "photo.jpg (file not kept)", "cv": "a.png (file not kept)", "name": "me.jpg (file not kept)"}},
		{"several files in one field", inPartsWays, []entry{hello, photo, chosen("file", "second.jpg", "x")}, 0, false, map[string]string{"file": "photo.jpg (file not kept)"}},
		{"a file without a name", []way{{"in parts", noName}}, []entry{hello, chosen("file", "zz-here", "x")}, 0, false, nil},

		{"a blocked word in the name", inPartsWays, []entry{hello, chosen("cv", "Invoice.pdf", "x")}, 5, false, map[string]string{"cv": "Invoice.pdf (file not kept)"}},
		{"one that is also behind it", inPartsWays, []entry{hello, chosen("cv", "kept.pdf", "x")}, 5, false, map[string]string{"cv": "kept.pdf (file not kept)"}},
		{"two in the name", inPartsWays, []entry{hello, chosen("cv", "invoice file.pdf", "x")}, 10, true, map[string]string{"cv": "invoice file.pdf (file not kept)"}},
		{"all of the words in the name", inPartsWays, []entry{hello, chosen("cv", "photo.jpg (file not kept)", "x")}, 10, true, map[string]string{"cv": "photo.jpg (file not kept) (file not kept)"}},
		{"several files, a blocked word in the first", inPartsWays, []entry{hello, chosen("cv", "invoice.pdf", "x"), chosen("cv", "a.jpg", "x")}, 5, false, map[string]string{"cv": "invoice.pdf (file not kept)"}},
		{"a link as a name", inPartsWays, []entry{hello, chosen("name", "invoice www.example.org.pdf", "x")}, 9, true, map[string]string{"name": "invoice www.example.org.pdf (file not kept)"}},
		{"a file named as somebody blocked", inPartsWays, []entry{hello, chosen("cv", "blocked@example.org", "x")}, 6, true, map[string]string{"cv": "blocked@example.org (file not kept)"}},

		{"the words typed", allWays, []entry{hello, text("cv", "photo.jpg (file not kept)")}, 10, true, map[string]string{"cv": "photo.jpg (file not kept)"}},
		{"the words typed after another ending", allWays, []entry{hello, text("cv", "a.png (file not kept)")}, 15, true, map[string]string{"cv": "a.png (file not kept)"}},
		{"the words typed, beside a file", inPartsWays, []entry{photo, text("cv", "photo.jpg (file not kept)")}, 10, true, map[string]string{"file": "photo.jpg (file not kept)", "cv": "photo.jpg (file not kept)"}},
		{"the words typed, and a file of the same field", inPartsWays, []entry{hello, text("cv", "photo.jpg (file not kept)"), chosen("cv", "a.jpg", "x")}, 10, true, map[string]string{"cv": "photo.jpg (file not kept)"}},
		{"a file, and the words typed in the same field", inPartsWays, []entry{hello, chosen("cv", "a.jpg", "x"), text("cv", "photo.jpg (file not kept)")}, 0, false, map[string]string{"cv": "a.jpg (file not kept)"}},
		{"nothing chosen, and a word typed in the same field", inPartsWays, []entry{hello, chosen("cv", "", ""), text("cv", "it was not kept")}, 5, false, map[string]string{"cv": "it was not kept"}},
	} {
		for j, w := range tt.ways {
			where := fmt.Sprintf("GRD-AC51 %s, sent %s", tt.what, w.how)
			why, _ := in.judged(where, w, fmt.Sprintf("2001:db8:%x::%x", j+1, i+1), "f2", tt.score, tt.held, tt.sent...)
			left, _ := lastOf(t, in.s, "/f/f2")
			for field, want := range tt.left {
				if left.fields[field] != want {
					t.Errorf("GRD-D26 %s: the field %s is %q, want %q", where, field, left.fields[field], want)
				}
			}
			if strings.Contains(tt.what, "the words typed") {
				continue
			}
			for _, one := range why { // the owner reads these beside the message
				if tt.what != "all of the words in the name" && strings.Contains(one.Match, "not kept") {
					t.Errorf("%s: the filter noted %q in the field %s, which is ours", where, one.Match, one.Field)
				}
			}
		}
	}
	// It is only the filter that does not see them.
	kind, body := inParts(hello, photo)
	must(t, newVisitor(t, in.r).sendsFrom("2001:db8:9::1", "/f/f3", chrome, kind, strings.NewReader(body)), http.StatusFound)
	ids := in.messages()
	id := ids[len(ids)-1]
	for what, words := range map[string]string{
		"its page":           must(t, in.owner.get("/admin/forms/f3/submissions/"+id), 200).words,
		"the export":         fmt.Sprint(in.export("f3")),
		"what an agent sees": in.agentSees(id),
	} {
		if !strings.Contains(words, "photo.jpg (file not kept)") {
			t.Errorf("GRD-D26 %s does not say that the file is not kept: %.400q", what, words)
		}
	}
	for { // the emails and the chat service are the same for every message
		select {
		case sub := <-in.passedOn:
			if sub.ID != id {
				continue
			}
			if sub.Data["file"] != "photo.jpg (file not kept)" {
				t.Errorf("GRD-D26 the chat service is told %q", sub.Data)
			}
			return
		case <-time.After(30 * time.Second):
			t.Fatal("waited 30 seconds for the message to be passed on")
		}
	}
}

func TestAPostWithFilesMayBeTenMegabytes(t *testing.T) { // GRD-AC51, T17-2, T17-5
	t.Parallel()
	const limit = 10 << 20
	r, s, places := public(t, nil)
	head, tail := around(chosen("cv", "cv.pdf", ""), text("email", "ada@example.org"), text("message", "hello"))
	around := int64(len(head) + len(tail))
	_, two := inParts(chosen("a", "a.pdf", strings.Repeat("a", 6<<20)), chosen("b", "b.pdf", strings.Repeat("b", 6<<20)))
	for i, p := range places {
		a := newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, everyByte(t, head, limit-around, tail))
		left, n := lastOf(t, s, p.path)
		if a.status != http.StatusFound || n != 1 || left.fields["message"] != "hello" || left.fields["cv"] != "cv.pdf (file not kept)" {
			t.Errorf("GRD-AC51 10 MB to %s: %d %q, %d are stored, %q; want it taken", p.what, a.status, a.words, n, left.fields)
		}
		noEnd := func(f *feed) *feed { f.length = -1; return f } // it does not say how long it is
		for what, body := range [2]map[string]*feed{{
			"one byte more":         everyByte(t, head, limit-around+1, tail),
			"a file without an end": noEnd(everyByte(t, head, 1<<40, "")),
		}, {
			"one byte more, by one who does not say how long it is": noEnd(everyByte(t, head, limit-around+1, tail)),
			"a file of 200 MB":                      everyByte(t, head, 200<<20, tail),
			"two files that are too large together": everyByte(t, two, 0, ""),
		}}[i] {
			where := fmt.Sprintf("GRD-AC51 to %s, %s", p.what, what)
			ownPage(t, where, newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, body), http.StatusBadRequest, notSent(p.noun), aLotTooLong)
			if _, n := lastOf(t, s, p.path); n != 1 {
				t.Errorf("%s: it is stored", where)
			}
			if body.read > limit+limit/10 {
				t.Errorf("%s: %d bytes are read, and 10 MB may be sent", where, body.read)
			}
		}
		// Words before the first part belong to nothing, so either page will do.
		words := &feed{t: t, fill: "nothing\r\n", n: 1 << 40, length: -1}
		if a := newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, words); a.status != http.StatusBadRequest || words.read > limit+limit/10 {
			t.Errorf("GRD-AC51 to %s, words without an end before the first part: %d after %d bytes, want 400 after 10 MB at most", p.what, a.status, words.read)
		}
		// The room is for files: a form sent as always has what it had.
		f := &feed{t: t, head: "email=ada%40example.org&cv=", fill: "a", n: 9 << 20, length: -1}
		p.refused(t, r, s, "GRD-AC51 to "+p.what+", 9 MB as always", aLotTooLong, urlencoded, func() io.Reader { f.read = 0; return f })
		if f.read > 1<<20 {
			t.Errorf("GRD-AC51 to %s: %d bytes are read of a form sent as always", p.what, f.read)
		}
	}
}

// heap is how much of the memory is in use.
func heap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// under is every file and folder below one, and that one.
func under(t *testing.T, folder string) (out []string) {
	t.Helper()
	if err := filepath.WalkDir(folder, func(path string, _ os.DirEntry, err error) error {
		out = append(out, path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestNothingOfAPostStays looks at the memory and at the folders each time another
// megabyte was read. The memory is of the whole program, so nothing runs beside it.
func TestNothingOfAPostStays(t *testing.T) { // GRD-AC51, GRD-AC50, T17-2, T17-4
	apart := t.TempDir()
	temp := filepath.Join(apart, "temp")
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", temp)
	if os.TempDir() != temp {
		t.Fatal("the temporary folder is not named by TMPDIR here, so this tests nothing")
	}
	logged, before := &logBuffer{}, log.Writer()
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(before) })
	r, s, places := public(t, nil)
	var data string
	if err := s.DB().QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&data); err != nil {
		t.Fatal(err)
	}
	email := text("email", "ada@example.org")
	file, end := around(chosen("cv", "cv.pdf", ""), email, text("message", "hello"))
	typed, typedEnd := around(text("message", ""), email)
	header := strings.TrimSuffix(typed, "\r\n\r\n") + "\r\n"
	for _, p := range places { // what is made once is there before the first look
		kind, body := inParts(text("email", "first@example.org"), chosen("cv", "cv.pdf", "x"))
		must(t, newVisitor(t, r).sendsFrom("", p.path, chrome, kind, strings.NewReader(body)), http.StatusFound)
		must(t, newVisitor(t, r).sendsFrom("", p.path, chrome, kind, strings.NewReader("")), http.StatusBadRequest)
	}
	beside := under(t, filepath.Dir(data))
	for what, sent := range map[string]struct {
		head, fill, tail string
		status           int
	}{
		"a file":                       {file, content, end, http.StatusFound},
		"a file of lines":              {file, "\r\n", end, http.StatusFound},
		"a text":                       {typed, content, typedEnd, http.StatusBadRequest},
		"one header":                   {header + "X-More: ", "zz-typed ", "\r\n\r\nhello" + typedEnd, http.StatusBadRequest},
		"many headers":                 {header, "X-More: zz-typed\r\n", "\r\nhello" + typedEnd, http.StatusBadRequest},
		"a header in many lines":       {header + "X-More: a\r\n", " zz-typed\r\n", "\r\nhello" + typedEnd, http.StatusBadRequest},
		"a file's name":                {strings.TrimSuffix(file, "cv.pdf\"\r\nContent-Type: application/octet-stream\r\n\r\n"), "zz-typed ", "\"\r\n\r\nhello" + end, http.StatusBadRequest},
		"parts":                        {"", "--" + boundary + "\r\nContent-Disposition: form-data; name=\"zz-typed\"\r\n\r\nx\r\n", "--" + boundary + "--\r\n", http.StatusBadRequest},
		"files":                        {"", "--" + boundary + "\r\nContent-Disposition: form-data; name=\"zz-typed\"; filename=\"a\"\r\n\r\nx\r\n", "--" + boundary + "--\r\n", http.StatusBadRequest},
		"words before the first":       {"", "zz-typed\r\n", "\r\n" + file + end, 0},
		"one line before the first":    {"", "zz-typed ", "\r\n" + file + end, 0},
		"words after the last":         {file + end, "zz-typed\r\n", "", 0},
		"words where a part should be": {file + strings.TrimSuffix(end, "--\r\n") + "\r\n", "zz-typed\r\n", "", http.StatusBadRequest},
	} {
		for _, p := range places {
			where := fmt.Sprintf("GRD-AC51 9 MB of %s, to %s", what, p.what)
			body := &feed{t: t, head: sent.head, fill: sent.fill, n: 9 << 20, tail: sent.tail, length: -1}
			most, looked := int64(0), 0
			start := heap()
			body.each = func() {
				looked++
				most = max(most, heap()-start)
				if found := under(t, temp); len(found) != 1 {
					t.Errorf("%s: files appear in the temporary folder: %q", where, found[1:])
				}
				if now := under(t, filepath.Dir(data)); !slices.Equal(now, beside) {
					t.Errorf("%s: beside the database is %q, and before %q", where, now, beside)
				}
			}
			a := newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, body)
			body.each()
			if sent.status != 0 && a.status != sent.status {
				t.Errorf("%s: %d %q, want %d", where, a.status, a.words, sent.status)
			}
			if sent.status == http.StatusFound && looked < 9 {
				t.Errorf("%s: only looked %d times, so this tests nothing", where, looked)
			}
			if most > 1<<20 {
				t.Errorf("%s: the memory in use grows by %d bytes, want at most 1 MB", where, most)
			}
		}
	}
	for _, path := range beside[1:] {
		if holds, err := os.ReadFile(path); err != nil || bytes.Contains(holds, []byte("zz-")) {
			t.Errorf("GRD-AC51 %s has something of a file, or can't be read: %v", filepath.Base(path), err)
		}
	}
	if m := regexp.MustCompile(`.{0,80}zz-.{0,40}`).FindString(logged.String()); m != "" {
		t.Errorf("GRD-AC51 the log has something of what was sent: %q", m)
	}
}

// TestSlowUploadsHoldUpNobody: forty visitors have sent a megabyte of a file each, and
// their computers have stopped. All else goes on, and their messages arrive in the end.
func TestSlowUploadsHoldUpNobody(t *testing.T) { // GRD-AC51, T17-6
	const uploads, sent = 40, 1 << 20
	r, s, places := public(t, nil)
	owner := admin(t, r)
	start := heap()
	type upload struct {
		answer chan answer
		half   chan error
		more   *io.PipeWriter
		end    string
		email  string
	}
	var all []upload
	for i := range uploads {
		p := places[i%2]
		out, in := io.Pipe()
		up := upload{make(chan answer, 1), make(chan error, 1), in, "", fmt.Sprintf("slow%02d@example.org", i)}
		var head string
		head, up.end = around(chosen("cv", "cv.pdf", ""), text("email", up.email))
		v := newVisitor(t, r)
		go func() {
			a := v.sendsFrom(fmt.Sprintf("2001:db8::%x", i), p.path, chrome, inPartsType, out)
			out.CloseWithError(fmt.Errorf("it was answered with %d before it had arrived", a.status))
			up.answer <- a
		}()
		go func() {
			_, err := io.Copy(in, everyByte(t, head, sent, ""))
			up.half <- err // nil once all of it was read
		}()
		all = append(all, up)
	}
	t.Cleanup(func() {
		for _, up := range all {
			up.more.Close()
		}
	})
	const wait = 60 * time.Second
	deadline := time.After(wait)
	for i, up := range all {
		select {
		case err := <-up.half:
			if err != nil {
				t.Fatalf("GRD-AC51 upload %d: %v", i, err)
			}
		case <-deadline:
			t.Fatalf("GRD-AC51 upload %d: its first megabyte was not read in %v", i, wait)
		}
	}
	if more := heap() - start; more > 10<<20 {
		t.Errorf("GRD-AC51 with a megabyte of each of %d files read, %d bytes more of the memory are in use", uploads, more)
	}

	others := make(chan string, 1)
	go func() {
		said := ""
		for i, p := range places {
			for how, put := range map[string]func(...entry) (string, string){"as always": asAlways, "in parts": inParts} {
				kind, body := put(text("email", fmt.Sprintf("quick%d%d@example.org", i, len(how))))
				if a := newVisitor(t, r).sends(p.path, chrome, kind, body); a.status != http.StatusFound {
					said += fmt.Sprintf("a post to %s %s answers %d; ", p.what, how, a.status)
				}
			}
		}
		if a := owner.get("/admin/forms/f1"); a.status != 200 || !strings.Contains(a.words, "quick0") {
			said += fmt.Sprintf("the owner's page answers %d %.200q", a.status, a.words)
		}
		others <- said
	}()
	select {
	case said := <-others:
		if said != "" {
			t.Errorf("GRD-AC51 while %d uploads wait, %s", uploads, said)
		}
	case <-time.After(wait):
		t.Fatalf("GRD-AC51 while %d uploads wait, others are not answered in %v", uploads, wait)
	}

	for i, up := range all { // every fifth is lost
		go func() {
			if i%5 == 0 {
				up.more.CloseWithError(io.ErrUnexpectedEOF)
				return
			}
			_, err := io.WriteString(up.more, up.end)
			up.more.CloseWithError(err) // nil is the end
		}()
	}
	deadline = time.After(wait)
	for i, up := range all {
		want := http.StatusFound
		if i%5 == 0 {
			want = http.StatusBadRequest
		}
		select {
		case a := <-up.answer:
			if a.status != want {
				t.Errorf("GRD-AC51 upload %d, at its end: %d %q, want %d", i, a.status, a.words, want)
			}
		case <-deadline:
			t.Fatalf("GRD-AC51 upload %d has ended, and is not answered in %v", i, wait)
		}
	}
	var messages, signups int
	if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM submissions WHERE data LIKE '%slow%'), (SELECT count(*) FROM waitlist_entries WHERE email LIKE 'slow%')").Scan(&messages, &signups); err != nil {
		t.Fatal(err)
	}
	if messages != 16 || signups != 16 {
		t.Errorf("GRD-AC51 of 20 messages and 20 sign-ups with 4 lost of each, %d and %d are stored", messages, signups)
	}
}

func TestWhoMayNotPostUploadsNothing(t *testing.T) { // GRD-AC50, T17-6
	t.Parallel()
	head, tail := around(chosen("cv", "cv.pdf", ""), text("email", "ada@example.org"))
	busy, _, places := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 1, 1 })
	r, _, _ := public(t, nil)
	for _, p := range places {
		var last *feed
		v := newVisitor(t, busy)
		a := untilTooMany(v, func() answer {
			last = everyByte(t, head, 1<<20, tail)
			return v.sendsFrom("", p.path, chrome, inPartsType, last)
		})
		ownPage(t, "GRD-AC50 too many posts with a file to "+p.what, a, http.StatusTooManyRequests, notSent(p.noun), tryAgain)
		if last.read != 0 {
			t.Errorf("GRD-AC50 too many posts to %s: %d bytes of the last are read all the same", p.what, last.read)
		}
		gone := everyByte(t, head, 1<<20, tail)
		a = newVisitor(t, r).sendsFrom("", p.path+"-gone", chrome, inPartsType, gone)
		ownPage(t, "GRD-AC50 a file to "+p.what+" that is gone", a, http.StatusNotFound, notSent(p.noun), isGone)
		if gone.read != 0 {
			t.Errorf("GRD-AC50 to %s that is gone: %d bytes are read all the same", p.what, gone.read)
		}
	}
}

func TestTheGuidesSayHowAFormMayBeSent(t *testing.T) { // GRD-R22, GRD-D26
	t.Parallel()
	for _, file := range []string{"README.md", "docs/waitlists.md"} {
		text := contentOf(t, file)
		matches(t, text, "GRD-R22 "+file+":", "that a form may be sent in parts, and that its files are not kept", "`multipart/form-data`", `(?i)\bfiles?\b[^.]*\bnot kept\b`)
		if file == "README.md" {
			matches(t, text, "GRD-R22 "+file+":", "how a script on another website sends one, and that it can't know whether the message was taken",
				"`mode: ?[\"']no-cors[\"']`", `(?i)\b(can't|cannot|can not) read the answer\b`, `(?i)\b(can't|cannot|can not) (tell|know|see)\b[^.]*\btaken\b`)
		}
		matches(t, text, "GRD-D26 "+file+":", "how large a post may be", `\b64 ?KB\b`, `\b10 ?MB\b`)
	}
}
