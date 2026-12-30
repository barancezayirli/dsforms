package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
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

// byAProgram is how Go's own writer sends it, which puts a "\" before a quote and before a "\", and
// writes a line break in a name as a browser does.
func byAProgram(fields ...entry) (kind, body string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, f := range fields {
		var part io.Writer
		var err error
		if f.file {
			if part, err = w.CreateFormFile(f.name, f.value); err == nil {
				_, err = io.WriteString(part, f.holds)
			}
		} else {
			err = w.WriteField(f.name, f.value)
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
	asked    int // how often an agent asked, each time from a computer of its own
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
	in.asked++
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8:a::%x", in.asked))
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
		// A confirmation ("Hi", and the name where there is one) has the one link of whoever signed up, to leave this waitlist by, and its key is of this install.
		if strings.HasPrefix(e.Subject, "Hi") {
			link := leaveLink(in.t, in.s, "w2", e.To.Address)
			if is := wayOut(in.t, "GRD-AC50, ACT-R20", e); is != link {
				in.t.Errorf("GRD-AC50, ACT-R20 the confirmation to %s leads to %q, want %q", e.To.Address, is, link)
			}
			e.Text, e.HTML = strings.ReplaceAll(e.Text, link, "/w/w2/leave/…"), strings.ReplaceAll(e.HTML, link, "/w/w2/leave/…")
		}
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
// it, is sent in each way, by a browser and by a program. Whoever sends JSON is answered in
// it, whatever else they say they take (TAG-R10, E18 of phase 5).
func TestAPostMeansTheSameHoweverItIsSent(t *testing.T) { // GRD-AC50, GRD-R22, T17-1, TAG-R10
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
		{"a message", "/f/f2", []entry{text("name", "Ada"), text("email", "ada@example.org"), hello}, "/f/f2/thanks", "",
			&row{fields: fields{"name": "Ada", "email": "ada@example.org", "message": "hello"}}},
		{"names and text in any script", "/f/f2", []entry{text("Имя", "Zoë Ünal"), text("名前", "你好,世界"), text("👩‍👩‍👧", "مرحبا 🙂"), text("e\u0301", "e\u0301")}, "/f/f2/thanks", "",
			&row{fields: fields{"Имя": "Zoë Ünal", "名前": "你好,世界", "👩‍👩‍👧": "مرحبا 🙂", "e\u0301": "e\u0301"}}},
		{"line ends", "/f/f2", []entry{text("a", "one\r\n\r\ntwo\r\n"), text("b", "one\ntwo\n"), text("c", "\r\n"), text("d", "--\r\n--here--")}, "/f/f2/thanks", "",
			&row{fields: fields{"a": "one\r\n\r\ntwo\r\n", "b": "one\ntwo\n", "c": "\r\n", "d": "--\r\n--here--"}}},
		{"what each way writes in its own way", "/f/f2", []entry{text(`say "hi"`, `a&b=c+d %41 %zz ;"x"\`), text("100%41 & more=1+1; x", "="), text("two\r\nlines", " spaces ")}, "/f/f2/thanks", "",
			&row{fields: fields{`say "hi"`: `a&b=c+d %41 %zz ;"x"\`, "100%41 & more=1+1; x": "=", "two\r\nlines": " spaces "}}},
		{"fields named as what a file has", "/f/f2", []entry{text("filename", "a"), text("x; filename=y", "b")}, "/f/f2/thanks", "", &row{fields: fields{"filename": "a", "x; filename=y": "b"}}},
		{"what is no text", "/f/f2", []entry{text("message", "caf\xe9 \x00 end")}, "/f/f2/thanks", "", &row{fields: fields{"message": "caf\ufffd \x00 end"}}},
		{"code", "/f/f2", []entry{text(`<b onclick="x">`, `<script>alert("1")</script>{{.}}`)}, "/f/f2/thanks", "", &row{fields: fields{`<b onclick="x">`: `<script>alert("1")</script>{{.}}`}}},
		{"an empty field", "/f/f2", []entry{text("name", ""), hello}, "/f/f2/thanks", "", &row{fields: fields{"name": "", "message": "hello"}}},
		{"nothing but an empty field", "/f/f2", []entry{text("message", "")}, "/f/f2/thanks", "", &row{fields: fields{"message": ""}}},
		{"a field sent twice", "/f/f2", []entry{text("message", "first"), text("x", "y"), text("message", "second")}, "/f/f2/thanks", "", &row{fields: fields{"message": "first, second", "x": "y"}}},
		{"a field sent twice, empty first", "/f/f2", []entry{text("message", ""), text("message", "second")}, "/f/f2/thanks", "", &row{fields: fields{"message": "second"}}},
		{"three boxes of one name", "/f/f2", []entry{text("tools", "Design"), text("name", "Ada"), text("tools", "Hosting"), text("tools", "Support")}, "/f/f2/thanks", "", &row{fields: fields{"tools": "Design, Hosting, Support", "name": "Ada"}}},
		{"boxes, some empty and some the same", "/f/f2", []entry{text("tools", ""), text("tools", "Hosting"), text("tools", " \t"), text("tools", "Design"), text("tools", "Hosting"), text("tools", "")}, "/f/f2/thanks", "", &row{fields: fields{"tools": "Hosting, Design"}}},
		{"one box, with blanks around it", "/f/f2", []entry{text("tools", " Design "), hello}, "/f/f2/thanks", "", &row{fields: fields{"tools": " Design ", "message": "hello"}}},
		{"boxes with commas", "/f/f2", []entry{text("tools", "Design, print"), text("tools", "Design"), text("tools", ",")}, "/f/f2/thanks", "", &row{fields: fields{"tools": "Design, print, Design, ,"}}},
		{"a hidden field before its box", "/f/f2", []entry{text("news", "0"), text("news", "1")}, "/f/f2/thanks", "", &row{fields: fields{"news": "0, 1"}}},
		{"boxes with nothing in them", "/f/f2", []entry{text("tools", ""), text("tools", ""), hello}, "/f/f2/thanks", "", &row{fields: fields{"tools": "", "message": "hello"}}},
		{"boxes whose names only look alike", "/f/f2", []entry{text("tools", "a"), text("Tools", "b"), text("tools[]", "c"), text("tools", "d"), text("tools[]", "e")}, "/f/f2/thanks", "", &row{fields: fields{"tools": "a, d", "Tools": "b", "tools[]": "c, e"}}},
		{"boxes with lines, and in any script", "/f/f2", []entry{text("名前", "one\r\ntwo"), text("名前", "你好")}, "/f/f2/thanks", "", &row{fields: fields{"名前": "one\r\ntwo, 你好"}}},
		{"a field without a name, twice", "/f/f2", []entry{text("", "a"), text("", "b")}, "/f/f2/thanks", "", &row{fields: fields{"": "a, b"}}},
		{"a field without a name", "/f/f2", []entry{text("", "nameless"), hello}, "/f/f2/thanks", "", &row{fields: fields{"": "nameless", "message": "hello"}}},

		{"a page to go to", "/f/f2", []entry{text("_redirect", "/other"), hello, text("_subject", "x")}, "/other", "", &row{fields: fields{"message": "hello"}}},
		{"a page the form allows", "/f/f3", []entry{hello, text("_redirect", "https://shop.example/other?a=b")}, "https://shop.example/other?a=b", "", &row{fields: fields{"message": "hello"}}},
		{"a page it does not allow", "/f/f3", []entry{hello, text("_redirect", "https://else.example/")}, "https://shop.example/thanks", "", &row{fields: fields{"message": "hello"}}},
		{"a page to go to in the address", "/f/f2?_redirect=/other", []entry{hello}, "/other", "", &row{fields: fields{"message": "hello"}}},
		{"a page in both places", "/f/f2?_redirect=/other", []entry{hello, text("_redirect", "/mine")}, "/mine", "", &row{fields: fields{"message": "hello"}}},
		{"two pages to go to", "/f/f2", []entry{text("_redirect", "/other"), hello, text("_redirect", "/second")}, "/other", "", &row{fields: fields{"message": "hello"}}},
		{"two pages, the first not allowed", "/f/f3", []entry{text("_redirect", "https://else.example/"), text("_redirect", "https://shop.example/other"), hello}, "https://shop.example/thanks", "", &row{fields: fields{"message": "hello"}}},
		{"two pages, the second not allowed", "/f/f3", []entry{text("_redirect", "https://shop.example/other"), text("_redirect", "https://else.example/"), hello}, "https://shop.example/other", "", &row{fields: fields{"message": "hello"}}},
		{"a field in the address", "/f/f2?message=hello", []entry{text("name", "Ada")}, "/f/f2/thanks", "", &row{fields: fields{"name": "Ada"}}},

		{"nothing", "/f/f2", nil, nothing, "no form data\n", nil},
		{"only what is for us", "/f/f2", []entry{text("_redirect", "/other"), text("_subject", "x"), text("_honeypot", "")}, nothing, "no form data\n", nil},
		{"only a field in the address", "/f/f2?message=hello", nil, nothing, "no form data\n", nil},
		{"an address that is none", "/f/f2", []entry{text("email", "ada"), hello}, address, "invalid email\n", nil},
		// A server by its number: one of IPv6 is written with that word before it (RFC 5321, 4.1.3).
		{"an address at a number without its word", "/f/f2", []entry{text("email", "ada@[2001:db8::5]"), hello}, address, "invalid email\n", nil},
		{"an address at a number with it", "/f/f2", []entry{text("email", "ada@[IPv6:2001:db8::5]"), hello}, "/f/f2/thanks", "", &row{fields: fields{"email": "ada@[IPv6:2001:db8::5]", "message": "hello"}}},
		{"two addresses", "/f/f2", []entry{text("email", "ada@example.org"), text("Email", "eve@example.org")}, address, "invalid email\n", nil},
		{"an address twice", "/f/f2", []entry{text("email", "ada@example.org"), hello, text("email", "ada@example.org")}, "/f/f2/thanks", "", &row{fields: fields{"email": "ada@example.org", "message": "hello"}}},
		{"an address behind an empty one", "/f/f2", []entry{text("email", ""), text("email", "ada@example.org"), text("email", " "), hello}, "/f/f2/thanks", "", &row{fields: fields{"email": "ada@example.org", "message": "hello"}}},
		{"an empty address twice", "/f/f2", []entry{text("email", ""), text("email", " "), hello}, "/f/f2/thanks", "", &row{fields: fields{"message": "hello"}}},
		{"nothing but an empty address twice", "/f/f2", []entry{text("email", ""), text("email", "")}, nothing, "no form data\n", nil},
		{"two addresses under one name", "/f/f2", []entry{text("email", "ada@example.org"), text("email", "eve@example.org"), hello}, "/f/f2/thanks", "", &row{fields: fields{"email": "ada@example.org", "message": "hello"}}},
		{"an address, and then what is none", "/f/f2", []entry{text("EMail", ""), text("EMail", "ada@example.org"), text("EMail", "call me"), hello}, "/f/f2/thanks", "", &row{fields: fields{"EMail": "ada@example.org", "message": "hello"}}},
		{"an empty one, and then what is none", "/f/f2", []entry{text("email", ""), text("email", "call me"), text("email", "ada@example.org"), hello}, address, "invalid email\n", nil},
		{"two addresses in another field", "/f/f2", []entry{text("contact", "ada@example.org"), text("contact", "eve@example.org")}, "/f/f2/thanks", "", &row{fields: fields{"contact": "ada@example.org, eve@example.org"}}},
		{"what is no address, and then one", "/f/f2", []entry{text("Email", "call me"), text("Email", "ada@example.org"), hello}, address, "invalid email\n", nil},
		{"the hidden field filled in", "/f/f2", []entry{hello, text("_honeypot", "x")}, "/f/f2/thanks", "", nil},
		{"the hidden field with a blank, and a page", "/f/f3", []entry{text("_honeypot", " "), hello}, "https://shop.example/thanks", "", nil},
		{"the hidden field left empty", "/f/f2", []entry{text("_honeypot", ""), hello}, "/f/f2/thanks", "", &row{fields: fields{"message": "hello"}}},
		{"the hidden field empty, and then filled in", "/f/f2", []entry{text("_honeypot", ""), hello, text("_honeypot", "x")}, "/f/f2/thanks", "", nil},
		{"the hidden field filled in the third time, and a page", "/f/f3", []entry{text("_honeypot", ""), text("_honeypot", ""), text("_honeypot", " "), text("_honeypot", ""), hello}, "https://shop.example/thanks", "", nil},
		{"the hidden field filled in, and then empty", "/f/f2", []entry{text("_honeypot", "x"), text("_honeypot", ""), hello}, "/f/f2/thanks", "", nil},
		{"the hidden field left empty twice", "/f/f2", []entry{text("_honeypot", ""), hello, text("_honeypot", "")}, "/f/f2/thanks", "", &row{fields: fields{"message": "hello"}}},
		{"the hidden field in the address", "/f/f2?_honeypot=x", []entry{hello}, "/f/f2/thanks", "", nil},
		{"the hidden field empty, and filled in in the address", "/f/f2?_honeypot=x", []entry{text("_honeypot", ""), hello}, "/f/f2/thanks", "", &row{fields: fields{"message": "hello"}}},
		{"the hidden field filled in, and empty in the address", "/f/f2?_honeypot=", []entry{text("_honeypot", "x"), hello}, "/f/f2/thanks", "", nil},

		{"a link in code", "/f/f2", []entry{link}, "/f/f2/thanks", "", &row{fields: fields{"message": link.value}, held: true, score: 6}},
		{"words of the filter", "/f/f2", []entry{text("message", "Casino in a ZEPPELIN")}, "/f/f2/thanks", "", &row{fields: fields{"message": "Casino in a ZEPPELIN"}, held: true, score: 10}},
		{"one word of it", "/f/f2", []entry{text("message", "a zeppelin")}, "/f/f2/thanks", "", &row{fields: fields{"message": "a zeppelin"}, score: 5}},
		{"letters that are no word", "/f/f2", []entry{text("message", "XKQWRTPL")}, "/f/f2/thanks", "", &row{fields: fields{"message": "XKQWRTPL"}, score: 3}},
		{"somebody blocked", "/f/f2", []entry{text("email", "Blocked@Example.org"), hello}, "/f/f2/thanks", "", &row{fields: fields{"email": "Blocked@Example.org", "message": "hello"}, held: true, score: 6}},
		{"somebody let in", "/f/f3", []entry{link, text("email", "friend@example.org")}, "https://shop.example/thanks", "", &row{fields: fields{"email": "friend@example.org", "message": link.value}}},
		{"words of the filter in the third box", "/f/f2", []entry{text("tools", "Design"), text("tools", "Hosting"), text("tools", "Casino in a ZEPPELIN")}, "/f/f2/thanks", "", &row{fields: fields{"tools": "Design, Hosting, Casino in a ZEPPELIN"}, held: true, score: 10}},
		{"one word of it in each box", "/f/f2", []entry{text("tools", "a casino"), text("tools", "a zeppelin")}, "/f/f2/thanks", "", &row{fields: fields{"tools": "a casino, a zeppelin"}, held: true, score: 10}},
		{"a link in code behind an empty box", "/f/f2", []entry{text("message", ""), text("message", "hello"), link}, "/f/f2/thanks", "", &row{fields: fields{"message": "hello, " + link.value}, held: true, score: 6}},
		{"letters that are no word in the second box", "/f/f2", []entry{text("message", "hello"), text("message", "XKQWRTPL")}, "/f/f2/thanks", "", &row{fields: fields{"message": "hello, XKQWRTPL"}, score: 3}},
		{"somebody blocked, behind an empty address", "/f/f2", []entry{text("email", ""), text("email", "blocked@example.org"), hello}, "/f/f2/thanks", "", &row{fields: fields{"email": "blocked@example.org", "message": "hello"}, held: true, score: 6}},
		{"somebody let in, twice", "/f/f3", []entry{text("email", "friend@example.org"), link, text("email", "friend@example.org")}, "https://shop.example/thanks", "", &row{fields: fields{"email": "friend@example.org", "message": link.value}}},
		{"somebody let in, and then another", "/f/f3", []entry{link, text("email", "friend@example.org"), text("email", "eve@example.org")}, "https://shop.example/thanks", "", &row{fields: fields{"email": "friend@example.org", "message": link.value}}},
		{"another, and then somebody let in", "/f/f3", []entry{link, text("email", "eve@example.org"), text("email", "friend@example.org")}, "https://shop.example/thanks", "", &row{fields: fields{"email": "eve@example.org", "message": link.value}, held: true, score: 6}},
		{"somebody blocked, and then another", "/f/f2", []entry{text("email", "blocked@example.org"), text("email", "ada@example.org"), hello}, "/f/f2/thanks", "", &row{fields: fields{"email": "blocked@example.org", "message": "hello"}, held: true, score: 6}},
		{"somebody let in, in a box of another field", "/f/f3", []entry{text("contact", "ada@example.org"), text("contact", "friend@example.org"), link}, "https://shop.example/thanks", "", &row{fields: fields{"contact": "ada@example.org, friend@example.org", "message": link.value}, held: true, score: 6}},
		{"one computer, once", "/f/f2", []entry{text("again", "1")}, "/f/f2/thanks", "", &row{fields: fields{"again": "1"}}},
		{"one computer, twice", "/f/f2", []entry{text("again", "2")}, "/f/f2/thanks", "", &row{fields: fields{"again": "2"}}},
		{"one computer, too often", "/f/f2", []entry{text("again", "3")}, "/f/f2/thanks", "", &row{fields: fields{"again": "3"}, held: true, score: 6}},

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
		{"a sign-up with the address twice, and boxes", "/w/w2", []entry{text("email", "mia@example.org"), text("tools", "Design"), text("email", "mia@example.org"), text("tools", ""), text("tools", "Hosting")}, "https://shop.example/in?position=5", `{"already_joined":false,"position":5,"success":true}` + "\n",
			&row{email: "mia@example.org", place: 5, fields: fields{"tools": "Design, Hosting"}}},
		{"a sign-up with an empty address first", "/w/w2", []entry{text("email", " "), text("email", "lena@example.org"), text("email", "")}, "https://shop.example/in?position=6", `{"already_joined":false,"position":6,"success":true}` + "\n",
			&row{email: "lena@example.org", place: 6, fields: fields{}}},
		{"a sign-up with one address in the form and one in the address", "/w/w2?email=eve@example.org", []entry{text("email", "noor@example.org")}, "https://shop.example/in?position=7", `{"already_joined":false,"position":7,"success":true}` + "\n",
			&row{email: "noor@example.org", place: 7, fields: fields{}}},
		{"a sign-up with two addresses", "/w/w2", []entry{text("email", ""), text("email", "one@example.org"), text("email", "two@example.org"), text("contact", "a@example.org"), text("contact", "b@example.org")}, "https://shop.example/in?position=8", `{"already_joined":false,"position":8,"success":true}` + "\n",
			&row{email: "one@example.org", place: 8, fields: fields{"contact": "a@example.org, b@example.org"}}},
		{"a sign-up with what is none, and then an address", "/w/w2", []entry{text("email", "x"), text("email", "last@example.org")}, address, "invalid email\n", nil},
		{"a sign-up with an empty address twice", "/w/w2", []entry{text("email", ""), text("email", " "), text("name", "Ada")}, needed, "email is required\n", nil},
		{"a sign-up with the hidden field empty, and then filled in", "/w/w2", []entry{text("_honeypot", ""), text("email", "last@example.org"), text("_honeypot", "x")}, "https://shop.example/in?position=9", `{"already_joined":false,"position":9,"success":true}` + "\n", nil},
		{"a sign-up with an empty address, and one in the address", "/w/w2?email=eve@example.org", []entry{text("email", ""), text("name", "Ada")}, needed, "email is required\n", nil},
		{"a sign-up with two empty addresses, and one in the address", "/w/w2?email=eve@example.org", []entry{text("email", ""), text("email", " ")}, needed, "email is required\n", nil},
		{"a sign-up with the hidden field in the address", "/w/w2?_honeypot=x", []entry{text("email", "last@example.org")}, "https://shop.example/in?position=9", `{"already_joined":false,"position":9,"success":true}` + "\n", nil},
		{"a sign-up with the hidden field empty, and filled in in the address", "/w/w2?_honeypot=x", []entry{text("_honeypot", ""), text("email", "last@example.org")}, "https://shop.example/in?position=9", `{"already_joined":false,"position":9,"success":true}` + "\n",
			&row{email: "last@example.org", place: 9, fields: fields{}}},

		{"a form that is gone", "/f/gone", []entry{hello}, "This form is no longer here", `{"error":"form not found"}` + "\n", nil},
		{"a list that is gone", "/w/gone", []entry{text("email", "ada@example.org")}, "This list is no longer here", `{"error":"waitlist not found"}` + "\n", nil},
	}
	emails, chats := 0, 0
	for _, p := range posts {
		if p.left != nil && !p.left.held {
			emails++ // of a sign-up the confirmation
			if strings.HasPrefix(p.path, "/f/") {
				chats++
			}
		}
	}

	for who, accept := range map[string]string{"a browser": chrome, "a program": asJSON} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) {
				return
			}
			ways := []struct {
				how string
				put func(...entry) (kind, body string)
			}{{"as always", asAlways}, {"in parts", inParts}, {"in parts, by a program", byAProgram}, {"as JSON", asAnObject}}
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
					case kind == asJSON && !taken: // the same is wrong with it, and said in JSON
						status := http.StatusBadRequest
						if strings.HasSuffix(p.path, "/gone") {
							status = http.StatusNotFound
						}
						saysInJSON(t, where, a, status, "")
					case accept == chrome && kind != asJSON && taken:
						if a.status != http.StatusFound || a.to != p.to {
							t.Errorf("%s: %d, to %q, want %q: %.200q", where, a.status, a.to, p.to, a.words)
						}
					case accept == chrome && kind != asJSON:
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
					for i := range led[n] { // the sign for what is no text, which is the same written out
						led[n][i] = strings.ReplaceAll(led[n][i], `\\ufffd`, "\ufffd")
					}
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

func TestTheGuidesSayHowAFormMayBeSent(t *testing.T) { // GRD-R22, GRD-D26, TAG-R10
	t.Parallel()
	for _, file := range []string{"README.md", "docs/waitlists.md"} {
		text := contentOf(t, file)
		matches(t, text, "GRD-R22 "+file+":", "that a form may be sent in parts, and that its files are not kept", "`multipart/form-data`", `(?i)\bfiles?\b[^.]*\bnot kept\b`)
		if file == "README.md" {
			matches(t, text, "TAG-R10 "+file+":", "that a post in JSON may have text, numbers, true and false, and lists of them, and that nothing nested is taken",
				`(?i)\bnumbers?\b`, `\btrue\b`, `(?i)\blists?\b`, `(?i)\bnested\b`)
		}
		matches(t, text, "TAG-R10 "+file+":", "that a script on another website may send JSON, and reads the answer", `(?i)\bscript\b`, `application/json`, `(?i)\breads? the answer\b`)
		if old := regexp.MustCompile(`(?i)(can't|cannot|can\s+not)\s+(read\s+the\s+answer|tell\s+whether)|no-cors`).FindString(text); old != "" {
			t.Errorf("TAG-R10 %s: the guide still says %q: a script reads the answer now", file, old)
		}
		matches(t, text, "TAG-R10 "+file+":", "where it says what comes back when something is not taken, that a post in JSON gets JSON for 400 and 413 too",
			`(?i)\bis not taken\b`, `(?i)\bposts? in JSON\b`, `\b400\b`, `\b413\b`)
		matches(t, text, "GRD-D26 "+file+":", "how large a post may be", `\b64 ?KB\b`, `\b10 ?MB\b`)
	}
}
