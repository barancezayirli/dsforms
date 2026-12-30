// Package twentytest is a Twenty for tests, in two versions: today's and the oldest that we
// support. It answers what a real one answered when it was tried (planning/progress/phase-4/
// T33-source.md, "the note" below), and fails the test for whatever nobody has tried, instead
// of guessing. It exists only for tests, like internal/ownnet, in whose network it stands.
package twentytest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/reach"
)

// Version is a version of Twenty.
type Version string

const (
	Today Version = "v2.75.3"
	Old   Version = "v1.17.0"
)

// Versions are both, for a test to go through.
var Versions = map[string]Version{"today's": Today, "1.17": Old}

// Address is where the Twenty stands, and At the same as a number.
const (
	Address = "http://crm.example.com"
	At      = "93.184.215.14:80"
)

// Unsaid is a Wait that names no time.
const Unsaid = " "

// The kinds of records, as the addresses of Twenty name them.
const (
	People      = "people"
	Companies   = "companies"
	Notes       = "notes"
	NoteTargets = "noteTargets"
)

var kinds = map[string]struct{ one, label string }{
	People: {"person", "People"}, Companies: {"company", "Companies"}, Notes: {"note", "Notes"}, NoteTargets: {"noteTarget", "Note Targets"},
}

// Record is a record as Twenty answers it.
type Record map[string]any

// Text is a text in it by its path, "name.firstName", and "" when there is none.
func (r Record) Text(path string) string {
	var at any = map[string]any(r)
	for _, step := range strings.Split(path, ".") {
		in, _ := at.(map[string]any)
		at = in[step]
	}
	text, _ := at.(string)
	return text
}

// ID is its id.
func (r Record) ID() string { return r.Text("id") }

// Request is one request that came. Nothing of it is judged yet.
type Request struct {
	N            int // from 1, since the last Forget
	Method, Path string
	Query        url.Values
	Key          string // what stood behind "Bearer"
	Body         string
}

// Writes says whether it asks for a change.
func (r Request) Writes() bool { return r.Method != http.MethodGet && r.Path != "/metadata" }

// Twenty is one, with one workspace.
type Twenty struct {
	// Key is one with the smallest role that is enough.
	Key string

	// Before is called with each request before anything is done with it, and After when it is
	// done and before the answer goes out, so a test can do there what somebody else would do
	// at that moment. What they give answers in place of Twenty; nil is Twenty's own answer.
	Before, After func(Request) http.HandlerFunc

	// Wait is what a refusal for being too fast names as the time to wait. "" is what the version
	// itself says: "1" today, and nothing on the old one. Unsaid is nothing on both.
	Wait string

	Net *ownnet.Net
	t   testing.TB
	is  Version

	mu       sync.Mutex
	records  map[string][]Record // in the order they were made
	fields   []Field
	keys     map[string]*key
	refused  map[string]bool
	left     int // requests that are still let through; below zero there is no end
	made     int // for the time and the ids of records
	requests []Request
}

type key struct {
	may              map[string]bool // "edit people"
	ended, withdrawn bool
}

// Field is a field of a person that somebody added, or one of Twenty's own.
type Field struct {
	Name, Label, Type string
	Off               bool // switched off
	own               bool
}

// New is a Twenty without records: today's, or the version that is asked for.
func New(t testing.TB, version ...Version) *Twenty {
	tw := &Twenty{Net: ownnet.New(t), t: t, is: Today, records: map[string][]Record{}, keys: map[string]*key{}, refused: map[string]bool{}, left: -1}
	if len(version) > 0 {
		tw.is = version[0]
	}
	tw.fields = []Field{
		{Name: "id", Label: "Id", Type: "UUID"}, {Name: "createdAt", Label: "Creation date", Type: "DATE_TIME"},
		{Name: "name", Label: "Name", Type: "FULL_NAME"}, {Name: "emails", Label: "Emails", Type: "EMAILS"},
		{Name: "phones", Label: "Phones", Type: "PHONES"}, {Name: "jobTitle", Label: "Job Title", Type: "TEXT"},
		{Name: "linkedinLink", Label: "Linkedin", Type: "LINKS"}, {Name: "company", Label: "Company", Type: "RELATION"},
	}
	if tw.is == Old {
		tw.fields = append(tw.fields, Field{Name: "city", Label: "City", Type: "TEXT"})
	}
	tw.Key = tw.KeyWithout()
	tw.Net.Name("crm.example.com", strings.TrimSuffix(At, ":80"))
	tw.Net.Serve(At, tw.answer)
	return tw
}

// Version is which one it is.
func (tw *Twenty) Version() Version { return tw.is }

// Guard leads a client into the network where this Twenty stands. It is the guard of the hosted
// service, so an address inside is refused.
func (tw *Twenty) Guard() reach.Guard {
	return reach.Guard{Lookup: tw.Net.Lookup, Connect: tw.Net.Connect, Here: func() ([]net.Addr, error) { return nil, nil }}
}

// KeyWithout is a new key with the smallest role that is enough, but for the rights that are
// named: "edit people", "see notes". Whoever may not see may not edit, as in Twenty.
func (tw *Twenty) KeyWithout(rights ...string) string {
	tw.t.Helper()
	may := map[string]bool{}
	for kind := range kinds {
		may["see "+kind], may["edit "+kind] = true, true
	}
	for _, right := range rights {
		does, kind, _ := strings.Cut(right, " ")
		if !may["see "+kind] || does != "see" && does != "edit" {
			tw.t.Fatalf("twentytest: %q is no right that a key has", right)
		}
		if kind == NoteTargets && tw.is == Old {
			tw.t.Fatal("twentytest: a role of 1.17 can't leave Note Targets out")
		}
		may["edit "+kind] = false
		if does == "see" {
			may["see "+kind] = false
		}
	}
	tw.mu.Lock()
	defer tw.mu.Unlock()
	name := fmt.Sprintf("zz-made-up.key-%d.of-a-test", len(tw.keys)+1) // three parts, as a real one has
	tw.keys[name] = &key{may: may}
	return name
}

// AddKey is a key that somebody made elsewhere, with the smallest role that is enough: a test that
// goes by what stands in a key writes it itself.
func (tw *Twenty) AddKey(name string) {
	like := tw.KeyWithout()
	tw.locked(func() { tw.keys[name] = tw.keys[like]; delete(tw.keys, like) })
}

// EndKey has the time of a key run out, and WithdrawKey is somebody taking it back.
func (tw *Twenty) EndKey(name string)      { tw.locked(func() { tw.keys[name].ended = true }) }
func (tw *Twenty) WithdrawKey(name string) { tw.locked(func() { tw.keys[name].withdrawn = true }) }

// AddField is somebody adding a field to people.
func (tw *Twenty) AddField(f Field) {
	f.own = true
	tw.locked(func() { tw.fields = append(tw.fields, f) })
}

// RemoveField is somebody removing a field of people for good, and SwitchField somebody switching
// one off or on again.
func (tw *Twenty) RemoveField(name string) {
	tw.locked(func() { tw.fields = slices.DeleteFunc(tw.fields, func(f Field) bool { return f.Name == name }) })
}

func (tw *Twenty) SwitchField(name string, on bool) {
	tw.t.Helper()
	tw.locked(func() {
		i := slices.IndexFunc(tw.fields, func(f Field) bool { return f.Name == name })
		if i < 0 {
			tw.t.Fatalf("twentytest: people have no field %q", name)
		}
		tw.fields[i].Off = !on
	})
}

// Refuse has Twenty refuse one phone number, as it does those that no country gives out.
func (tw *Twenty) Refuse(phone string) { tw.locked(func() { tw.refused[phone] = true }) }

// Left is how many requests are still let through before we are too fast. Below zero there is
// no end.
func (tw *Twenty) Left(n int) { tw.locked(func() { tw.left = n }) }

func (tw *Twenty) locked(do func()) {
	tw.mu.Lock()
	defer tw.mu.Unlock()
	do()
}

// Requests are those that came since the last Forget, which forgets them.
func (tw *Twenty) Requests() (all []Request) {
	tw.locked(func() { all = slices.Clone(tw.requests) })
	return all
}

func (tw *Twenty) Forget() { tw.locked(func() { tw.requests = nil }) }

// Add is a colleague adding a record, and gives its id: "" when Twenty has it already.
func (tw *Twenty) Add(kind string, r Record) (id string) {
	tw.t.Helper()
	tw.locked(func() {
		made, no := tw.create(kind, plain(r), nil)
		if no != nil && !no.duplicate {
			tw.t.Errorf("twentytest: a colleague can't add %v: %s", r, no.body)
		} else if no == nil {
			id = made.ID()
		}
	})
	return id
}

// Change is a colleague changing a record.
func (tw *Twenty) Change(kind, id string, to Record) {
	tw.t.Helper()
	tw.locked(func() {
		if no := tw.write(kind, tw.find(kind, id), plain(to), nil); no != nil {
			tw.t.Errorf("twentytest: a colleague can't change %s: %s", id, no.body)
		}
	})
}

// Delete is a colleague deleting a record: it is gone from every page, and Twenty keeps it. The
// links of a note go with it, those of a person stay.
func (tw *Twenty) Delete(kind, id string) {
	tw.t.Helper()
	tw.locked(func() {
		r := tw.find(kind, id)
		if r == nil {
			tw.t.Errorf("twentytest: there is no %s in %s to delete", id, kind)
			return
		}
		r["deletedAt"] = tw.now()
		for _, link := range tw.records[NoteTargets] {
			if kind == Notes && link["noteId"] == id && link["deletedAt"] == nil {
				link["deletedAt"] = r["deletedAt"]
			}
		}
	})
}

// Destroy is a colleague destroying a record: nothing of it is left.
func (tw *Twenty) Destroy(kind, id string) {
	tw.locked(func() {
		tw.records[kind] = slices.DeleteFunc(tw.records[kind], func(r Record) bool { return r.ID() == id })
	})
}

// Live are the records of a kind that are not deleted, the oldest first, and Gone the deleted.
func (tw *Twenty) Live(kind string) []Record { return tw.all(kind, false) }
func (tw *Twenty) Gone(kind string) []Record { return tw.all(kind, true) }

func (tw *Twenty) all(kind string, gone bool) (all []Record) {
	tw.locked(func() {
		for _, r := range tw.records[kind] {
			if (r["deletedAt"] != nil) == gone {
				all = append(all, plain(r))
			}
		}
	})
	return all
}

// NoteText is the text of a note as Twenty shows it, a line for each paragraph.
func (tw *Twenty) NoteText(note Record) string {
	tw.t.Helper()
	lines, err := paragraphs(note.Text("bodyV2.blocknote"))
	if err != nil {
		tw.t.Errorf("twentytest: a note that is not made of paragraphs of plain text: %v", err)
	}
	return strings.Join(lines, "\n")
}

type block struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Props    map[string]any `json:"props"`
	Children []block        `json:"children"`
	Content  []piece        `json:"content"`
}

type piece struct {
	Type   string         `json:"type"`
	Text   string         `json:"text"`
	Styles map[string]any `json:"styles"`
}

// paragraphs reads the one shape of a note that was tried and shows a text as it was typed.
func paragraphs(blocknote string) (lines []string, err error) {
	if blocknote == "" {
		return nil, nil
	}
	var blocks []block
	read := json.NewDecoder(strings.NewReader(blocknote))
	read.DisallowUnknownFields()
	if err := read.Decode(&blocks); err != nil {
		return nil, err
	}
	for _, b := range blocks {
		if b.Type != "paragraph" || len(b.Children) > 0 || len(b.Content) > 1 {
			return nil, fmt.Errorf("a block of the kind %q with %d pieces and %d children", b.Type, len(b.Content), len(b.Children))
		}
		line := ""
		for _, p := range b.Content {
			if p.Type != "text" || len(p.Styles) > 0 {
				return nil, fmt.Errorf("a piece of the kind %q with the styles %v", p.Type, p.Styles)
			}
			line += p.Text
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// plain is a copy of r as it comes out of JSON.
func plain(r Record) (out Record) {
	text, err := json.Marshal(r)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(text, &out); err != nil {
		panic(err)
	}
	return out
}

// now is a time that is later at each call, on no real clock.
func (tw *Twenty) now() string {
	tw.made++
	return time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC).Add(time.Duration(tw.made) * time.Second).Format("2006-01-02T15:04:05.000Z")
}

// find is a record by its id, deleted or not.
func (tw *Twenty) find(kind, id string) Record {
	for _, r := range tw.records[kind] {
		if r.ID() == id {
			return r
		}
	}
	return nil
}

// untried fails the test for what nobody tried on a real one.
func (tw *Twenty) untried(format string, about ...any) *refusal {
	tw.t.Errorf("twentytest: nobody tried this on a real Twenty, so there is no answer: "+format, about...)
	return &refusal{status: http.StatusNotImplemented, body: `{"twentytest":"nobody tried this"}`}
}

// Answers that stand in for Twenty's own, for Before and After.

// Lost is an answer that never arrives: the connection ends.
func Lost(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

// Never is no answer, for as long as the caller waits.
func Never(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

// Page is an answer in the words of whoever stands between us and Twenty.
func Page(status int, kind, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", kind)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body) // whoever leaves has read enough
	}
}

// ItsPage is the page that Twenty's own server has at every address that is none of its
// programs'.
var ItsPage = Page(http.StatusOK, "text/html; charset=utf-8", "<!doctype html>\n<html lang=\"en\" translate=\"no\"><head><title>Twenty</title></head><body></body></html>")

// refusal is a no of Twenty's.
type refusal struct {
	status    int
	body      string
	wait      string // what it says in its head of how long to wait
	duplicate bool
}

func said(status int, body map[string]any) *refusal {
	body["statusCode"] = status
	text, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return &refusal{status: status, body: string(text)}
}

func bad(format string, about ...any) *refusal {
	return said(http.StatusBadRequest, map[string]any{"error": "BadRequestException", "messages": []string{fmt.Sprintf(format, about...)}})
}

func coded(status int, code, message string) *refusal {
	return said(status, map[string]any{"error": "Error", "messages": []string{message}, "code": code})
}

func invalidData() *refusal {
	return said(http.StatusInternalServerError, map[string]any{"error": "InternalServerErrorException", "messages": []string{"Data validation error."}})
}

func notFound() *refusal {
	return said(http.StatusNotFound, map[string]any{"error": "NotFoundException", "messages": []string{"Record not found"}})
}

func (tw *Twenty) duplicate(constraint string) *refusal {
	no := bad("A duplicate entry was detected")
	if tw.is == Today {
		no = bad("A duplicate entry was detected: unique constraint %s was violated", constraint)
	}
	no.duplicate = true
	return no
}

func (tw *Twenty) mayNot() *refusal {
	status := http.StatusForbidden
	if tw.is == Old {
		status = http.StatusBadRequest
	}
	return coded(status, "PERMISSION_DENIED", "Entity performing the request does not have permission")
}

// Handler is this Twenty for a server of the test's own, beside the one in Net.
func (tw *Twenty) Handler() http.Handler { return http.HandlerFunc(tw.answer) }

// answer is the server.
func (tw *Twenty) answer(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return // whoever asked is gone
	}
	asked := Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Body: string(body)}
	asked.Key = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer"))
	tw.mu.Lock()
	asked.N = len(tw.requests) + 1
	tw.requests = append(tw.requests, asked)
	before, after := tw.Before, tw.After
	tw.mu.Unlock()

	if before != nil {
		if instead := before(asked); instead != nil {
			instead(w, r)
			return
		}
	}
	tw.mu.Lock()
	out, no := tw.does(asked)
	tw.mu.Unlock()
	if after != nil {
		if instead := after(asked); instead != nil {
			instead(w, r)
			return
		}
	}
	status := http.StatusOK
	switch {
	case no != nil:
		if status, out = no.status, []byte(no.body); no.wait != "" {
			w.Header().Set("Retry-After", no.wait)
		}
	case out == nil:
		ItsPage(w, r)
		return
	case r.Method == http.MethodPost && r.URL.Path != "/metadata":
		status = http.StatusCreated
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(out) // whoever leaves does not want it
}

// does what one request asks for. No answer and no refusal is the page of Twenty's own server.
func (tw *Twenty) does(r Request) ([]byte, *refusal) {
	path, isREST := strings.CutPrefix(r.Path, "/rest/")
	switch {
	case r.Path == "/client-config" && r.Method == http.MethodGet:
		return []byte(`{"appVersion":"` + string(tw.is) + `","billing":{"isBillingEnabled":false}}`), nil
	case r.Path == "/metadata" && r.Method == http.MethodPost:
		return tw.metadata(r)
	case r.Path == "/graphql":
		return nil, tw.untried("%s /graphql", r.Method)
	case !isREST:
		return nil, nil
	}
	by, no := tw.judge(r)
	if no != nil {
		return nil, no
	}
	if no := tw.tooFast(); no != nil {
		return nil, no
	}
	kind, id, one := strings.Cut(path, "/")
	if _, known := kinds[kind]; !known || kind == "metadata" {
		if kind == "metadata" || kind == "batch" || kind == "restore" {
			return nil, tw.untried("%s %s; fields are read through /metadata", r.Method, r.Path)
		}
		return nil, bad("object '%s' not found. eg: companies", kind)
	}
	switch depth := r.Query.Get("depth"); depth {
	case "", "0":
	default:
		return nil, tw.untried("depth=%s: the old one refuses it to a key with few rights", depth)
	}
	may := by.may["edit "+kind]
	if r.Method == http.MethodGet {
		may = by.may["see "+kind]
	}
	if !may {
		return nil, tw.mayNot()
	}
	var got any
	switch {
	case r.Method == http.MethodGet && one:
		if _, err := uuid.Parse(id); err != nil {
			return nil, bad("'%s' is not a valid UUID", id)
		}
		found := tw.find(kind, id)
		if found == nil || found["deletedAt"] != nil {
			return nil, notFound()
		}
		got = map[string]any{"data": map[string]any{kinds[kind].one: tw.shown(kind, found)}}
	case r.Method == http.MethodGet:
		if got, no = tw.list(kind, r); no != nil {
			return nil, no
		}
	case r.Method == http.MethodPost && !one, r.Method == http.MethodPatch && one:
		sent, no := tw.body(r)
		if no != nil {
			return nil, no
		}
		name, wrote := "create", Record(nil)
		switch {
		case r.Method == http.MethodPatch:
			name, wrote = "update", tw.find(kind, id)
			if wrote == nil {
				return nil, notFound()
			}
			no = tw.write(kind, wrote, sent, by) // a deleted one too, and it stays deleted
		case r.Query.Has("upsert"):
			wrote, no = tw.upsert(kind, sent, by)
		default:
			wrote, no = tw.create(kind, sent, by)
		}
		if no != nil {
			return nil, no
		}
		one := kinds[kind].one
		got = map[string]any{"data": map[string]any{name + strings.ToUpper(one[:1]) + one[1:]: tw.shown(kind, wrote)}}
	default:
		return nil, tw.untried("%s %s", r.Method, r.Path)
	}
	out, err := json.Marshal(got)
	if err != nil {
		panic(err)
	}
	return out, nil
}

// shown is a record as this version shows it.
func (tw *Twenty) shown(kind string, r Record) Record {
	out := maps.Clone(r)
	if kind == NoteTargets && tw.is == Old {
		delete(out, "targetPersonId")
	}
	for _, f := range tw.fields {
		if _, there := r[f.Name]; kind != People || there || !f.own || f.Off {
			continue
		}
		if out[f.Name] = ""; f.Type == "PHONES" {
			out[f.Name] = noPhone(tw.is)
		}
	}
	return out
}

// judge reads the key of a request.
func (tw *Twenty) judge(r Request) (*key, *refusal) {
	const forbidden = "FORBIDDEN_EXCEPTION"
	no := func(status int, code, message string) (*key, *refusal) {
		return nil, said(status, map[string]any{"error": code, "messages": []string{message}})
	}
	name, k := r.Key, tw.keys[r.Key]
	switch {
	case name == "":
		return no(http.StatusForbidden, forbidden, "Missing authentication token")
	case k == nil && tw.is == Old && strings.Count(name, ".") != 2:
		return no(http.StatusUnauthorized, "UNAUTHENTICATED", "No payload")
	case k == nil && tw.is == Today && tw.spoiled(name):
		return no(http.StatusBadRequest, "INVALID_INPUT", "Unknown token error.")
	case k == nil, k.ended && tw.is == Old:
		return no(http.StatusUnauthorized, "UNAUTHENTICATED", "Token invalid.")
	case k.ended:
		return no(http.StatusUnauthorized, "UNAUTHENTICATED", "Token has expired.")
	case k.withdrawn:
		return no(http.StatusForbidden, forbidden, "This API Key is revoked")
	}
	return k, nil
}

// spoiled says whether a key is one of ours whose last part, the signature, is longer or shorter
// than it was. One of the same length, or none at all, is like any other wrong key.
func (tw *Twenty) spoiled(name string) bool {
	at := strings.LastIndex(name, ".") + 1
	for ours := range tw.keys {
		if strings.LastIndex(ours, ".")+1 == at && ours[:at] == name[:at] {
			return len(name) > at && len(name) != len(ours)
		}
	}
	return false
}

// tooFast counts a request. One that is refused costs nothing.
func (tw *Twenty) tooFast() *refusal {
	if tw.left != 0 {
		tw.left--
		return nil
	}
	if tw.is == Old {
		no := said(http.StatusTooManyRequests, map[string]any{"error": "HttpException", "messages": []string{"Limit reached (100 tokens per 60000 ms)"}})
		no.wait = strings.TrimSpace(tw.Wait)
		return no
	}
	wait := cmp.Or(tw.Wait, "1")
	about := map[string]any{"error": "RATE_LIMITED", "messages": []string{"Rate limit exceeded for apiKey: 100 requests per 60s."},
		"limitKind": "speed", "limit": 100, "remaining": 0, "periodCount": 60, "periodUnit": "second"}
	if json.Valid([]byte(wait)) {
		about["retryAfterSeconds"] = json.RawMessage(wait)
	}
	no := said(http.StatusTooManyRequests, about)
	no.wait = strings.TrimSpace(wait)
	return no
}

// body is what a request brings.
func (tw *Twenty) body(r Request) (Record, *refusal) {
	var sent Record
	if err := json.Unmarshal([]byte(r.Body), &sent); err != nil {
		return nil, said(http.StatusBadRequest, map[string]any{"message": "Unexpected end of JSON input", "error": "Bad Request"})
	}
	if len(r.Body) > 690_000 {
		return nil, tw.untried("%d bytes in one request", len(r.Body))
	}
	if holds(map[string]any(sent), func(text string) bool { return strings.ContainsRune(text, 0) }) {
		return nil, invalidData()
	}
	return sent, nil
}

// holds says whether any text in a value is one that is looked for.
func holds(v any, is func(string) bool) bool {
	switch v := v.(type) {
	case string:
		return is(v)
	case []any:
		return slices.ContainsFunc(v, func(v any) bool { return holds(v, is) })
	case map[string]any:
		for _, v := range v {
			if holds(v, is) {
				return true
			}
		}
	}
	return false
}
