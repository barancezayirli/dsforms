package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// testTemplates parses the real templates the same way main.go does.
func testTemplates(t *testing.T) map[string]*template.Template {
	t.Helper()
	funcMap := TemplateFuncs()
	// The real base.html, not a stub — these tests are the only ones that
	// exercise the actual shell. It renders the icon sprite, so icons.html
	// and the shared parts have to come with it, as parseTemplates() pairs them
	// in main.go.
	files := []string{"../../templates/base.html"}
	for _, p := range TemplatePartials {
		files = append(files, "../../templates/"+p)
	}
	base, err := template.New("base").Funcs(funcMap).ParseFiles(files...)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	tmpls := map[string]*template.Template{}
	for _, name := range []string{"waitlists.html", "waitlist_new.html", "waitlist_edit.html", "waitlist_detail.html", "broadcast_new.html", "broadcast_detail.html"} {
		c, err := base.Clone()
		if err != nil {
			t.Fatalf("clone: %v", err)
		}
		if _, err := c.ParseFiles("../../templates/" + name); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		tmpls[name] = c
	}
	return tmpls
}

type nopNotifier struct{}

func (nopNotifier) Notify() {}

func setupWaitlistAdmin(t *testing.T) (*store.Store, *WaitlistHandler) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	h := &WaitlistHandler{
		Store: s,
		Base: Base{
			Nav:       s,
			SecretKey: "test-secret",
			BaseURL:   "https://example.com",
			Templates: testTemplates(t),
		},
		Broadcaster: nopNotifier{},
	}
	return s, h
}

// withUser injects an authenticated user into the request context.
func withUser(req *http.Request) *http.Request {
	ctx := auth.WithUser(req.Context(), store.User{ID: "u1", Username: "admin"})
	return req.WithContext(ctx)
}

// withURLParam injects a chi URL param into the request context (accumulates).
func withURLParam(req *http.Request, key, val string) *http.Request {
	rctx, _ := req.Context().Value(chi.RouteCtxKey).(*chi.Context)
	if rctx == nil {
		rctx = chi.NewRouteContext()
	}
	rctx.URLParams.Add(key, val)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func TestWaitlistListPage(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch List"})

	req := withUser(httptest.NewRequest("GET", "/admin/waitlists", nil))
	w := httptest.NewRecorder()
	h.List(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Launch List") {
		t.Error("body should contain the waitlist name")
	}
}

func TestWaitlistCreate(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)

	form := url.Values{"name": {"My List"}, "redirect": {"https://x.com/ok"}}
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/new", strings.NewReader(form.Encode())))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Create(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	list, _ := s.ListWaitlists()
	if len(list) != 1 || list[0].Name != "My List" {
		t.Errorf("waitlists = %+v, want one named My List", list)
	}
}

func TestWaitlistCreateRequiresName(t *testing.T) {
	t.Parallel()
	_, h := setupWaitlistAdmin(t)
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/new", strings.NewReader("name=")))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Create(w, req)
	if w.Code != http.StatusOK { // re-renders form with error
		t.Errorf("status = %d, want 200 (re-render)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Type a name.") {
		t.Error("expected validation error in body")
	}
}

func TestWaitlistEditPage(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch List"})

	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/edit", nil))
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.EditPage(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Launch List") {
		t.Error("body should show the waitlist name")
	}
	if !strings.Contains(body, "/w/wl") {
		t.Error("body should show the public endpoint snippet with /w/{id}")
	}
}

func TestWaitlistUpdate(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Old"})

	form := url.Values{"name": {"New Name"}, "confirm_subject": {"Hi"}}
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/edit", strings.NewReader(form.Encode())))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.Edit(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	got, _ := s.GetWaitlist("wl")
	if got.Name != "New Name" || got.ConfirmSubject != "Hi" {
		t.Errorf("after update = %+v, want New Name / Hi", got)
	}
}

func TestWaitlistDelete(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "X"})

	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/delete", nil))
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.Delete(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	if _, err := s.GetWaitlist("wl"); err == nil {
		t.Error("waitlist should be deleted")
	}
}

func TestWaitlistDetailShowsEntries(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`})

	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wl", nil))
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.Detail(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "a@x.com") {
		t.Error("body should list the entry email")
	}
}

func TestWaitlistEntryDelete(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`})

	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/entries/e1/delete", nil))
	req = withURLParam(req, "id", "wl")
	req = withURLParam(req, "entryID", "e1")
	w := httptest.NewRecorder()
	h.DeleteEntry(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	n, _ := s.CountEntries("wl")
	if n != 0 {
		t.Errorf("entries = %d, want 0", n)
	}
}

func TestWaitlistExportCSV(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{"name":"Al"}`})

	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/export", nil))
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.ExportCSV(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "email") || !strings.Contains(body, "a@x.com") {
		t.Errorf("CSV missing expected content: %q", body)
	}
}

func TestWaitlistExportCSVSanitizesFormulas(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	// Malicious extra field value starting with '=' (formula trigger).
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{"note":"=cmd|'/c calc'!A1"}`})

	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/export", nil))
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.ExportCSV(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	// The dangerous value must be neutralized with a leading apostrophe.
	if !strings.Contains(body, "'=cmd") {
		t.Errorf("formula not sanitized; CSV body = %q", body)
	}
}

// TestTheWaitlistExportWritesEachNameAndValueAsTextOnce is F1-R1.
func TestTheWaitlistExportWritesEachNameAndValueAsTextOnce(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	if _, _, err := s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "+ada@example.com",
		RawData: `{"=sum":"-one","'=quoted":"'=two","name":"Ada"}`}); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ListEntries("wl")
	if err != nil || len(entries) != 1 {
		t.Fatalf("ListEntries: %d entries, %v", len(entries), err)
	}

	req := withURLParam(withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/export", nil)), "id", "wl")
	w := httptest.NewRecorder()
	h.ExportCSV(w, req)

	want := [][]string{
		{"position", "email", "joined_at", "'=quoted", "'=sum", "name"},
		{"1", "'+ada@example.com", entries[0].CreatedAt.Format("2006-01-02T15:04:05Z"), "'=two", "'-one", "Ada"},
	}
	if got := readCSV(t, w.Body); !reflect.DeepEqual(got, want) {
		t.Errorf("F1-R1 the export is\n%q\nwant\n%q", got, want)
	}
}

// TestWriteCSVWritesEveryNameAndValueAsText is F1-R1, for whatever export calls
// it: the header and the cells follow one rule.
func TestWriteCSVWritesEveryNameAndValueAsText(t *testing.T) {
	t.Parallel()
	given := []string{
		"=a", "+b", "-c", "@d", "\te", "\rf", "=", "-5", "a;=b", // written as text
		"", "name", "a=b", "'=a", "7", "3.5", "2026-12-21T09:30:00Z",
		"0b6f3c1e-8f57-4c0e-9d3b-2f1f5f0c7a11", "203.0.113.7", "::1", "ada@example.com", "true",
	}
	want := []string{
		"'=a", "'+b", "'-c", "'@d", "'\te", "'\rf", "'=", "'-5", "a;'=b",
		"", "name", "a=b", "'=a", "7", "3.5", "2026-12-21T09:30:00Z",
		"0b6f3c1e-8f57-4c0e-9d3b-2f1f5f0c7a11", "203.0.113.7", "::1", "ada@example.com", "true",
	}
	var out bytes.Buffer
	if err := writeCSV(&out, given, [][]string{given, given}); err != nil {
		t.Fatal(err)
	}
	lines := readCSV(t, &out)
	if len(lines) != 3 {
		t.Fatalf("wrote %d lines, want a header and two rows", len(lines))
	}
	for i, where := range []string{"the header", "the first row", "the last row"} {
		if !slices.Equal(lines[i], want) {
			t.Errorf("F1-R1 %s is\n%q\nwant\n%q", where, lines[i], want)
		}
	}
}

// TestCSVSafe is F1-R1: what is written as text, and what stays as typed.
func TestCSVSafe(t *testing.T) {
	t.Parallel()
	for name, cases := range map[string]map[string]string{
		"at the start": {
			"=danger": "'=danger", "+danger": "'+danger", "-danger": "'-danger", "@danger": "'@danger",
			"\tdanger": "'\tdanger", "\rdanger": "'\rdanger",
			"＝one": "'＝one", "＋one": "'＋one", "－one": "'－one", "＠one": "'＠one",
			"+44 20 7946 0958": "'+44 20 7946 0958",
			"- item":           "'- item",
		},
		"after a semicolon, a tab or a line break": {
			"a;=b": "a;'=b", "a;+b": "a;'+b", "a;-b": "a;'-b", "a;@b": "a;'@b",
			"a\t=b": "a\t'=b", "a\n=b": "a\n'=b", "a\r=b": "a\r'=b", "a\r\n=b": "a\r\n'=b",
			"a;＝b": "a;'＝b", "a;＋b": "a;'＋b", "a;－b": "a;'－b", "a;＠b": "a;'＠b",
			"a;  =b": "a;  '=b", "a\n =b": "a\n '=b",
			"a;-5": "a;'-5", "a;－5": "a;'－5", "a\n-élan": "a\n'-élan", "a\t-A1": "a\t'-A1",
			"a;- 5": "a;'- 5", "a;-- 5": "a;'-- 5", "a\n- item": "a\n'- item", "a\n-- Ada": "a\n'-- Ada", "a\n－ item": "a\n'－ item",
			"sorry;-(": "sorry;'-(", "a;-( 1+1)": "a;'-( 1+1)", "a; －(1+1)": "a; '－(1+1)", "a;-+1": "a;'-+1", "a;-,": "a;'-,",
			"a;-": "a;'-", "a\n--\nAda": "a\n'--\nAda", "a\n-- \r\nAda": "a\n'-- \r\nAda", "a\n－－\nb": "a\n'－－\nb",
			"a;-;b": "a;'-;b", "a; - - ;b": "a; '- - ;b", "a\t-\tb": "a\t'-\tb", "a;-\tb": "a;'-\tb", "a\t-;b": "a\t'-;b",
			// A double quote hides nothing.
			`a;"=1+1;b`: `a;"'=1+1;b`, `a;" =1+1`: `a;" '=1+1`, `a; ""+b`: `a; ""'+b`, "a\t\"@b": "a\t\"'@b", "a\n\"＝b": "a\n\"'＝b",
			`a;"-5"`: `a;"'-5"`, `a;-";b`: `a;'-";b`,
			";=b":             ";'=b",
			"a;=b;c;\n+d\t@e": "a;'=b;c;\n'+d\t'@e",
			"=a;=b":           "'=a;'=b",
			"\xff;=b":         "\xff;'=b",
			"Hello,\n\nPlease send:\n- two chairs\n- one table; blue\n\nCall me:\n+44 20 7946 0958\nAda": "Hello,\n\nPlease send:\n'- two chairs\n'- one table; blue\n\nCall me:\n'+44 20 7946 0958\nAda",
		},
		"as typed": {
			"": "", " ": "", "safe": "", "a=b": "", "a = b": "", "1+1": "", "a - b": "", "ada@example.com": "",
			"ada@example.com; bob@example.com": "",
			"020 7946-0958":                    "",
			"(+44) 20 7946 0958":               "",
			"Thanks ;-) see you":               "", "a;-)": "", "a;-), b": "", "a;-)))": "", "a;－) b": "", `a;"-)`: "",
			`She said "yes"; "no" - and left`: "", `a;"b"`: "", `a;"";b`: "",
			"https://example.com/list;page=2?sort=-date;q=a+b&to=@ada": "",
			"Élodie Müller; naïve café – déjà vu":                      "",
			"👍🏽 great; 🙂 thanks\n👩‍👩‍👧 = family":                       "",
			"'=quoted": "", "a;'=quoted": "", "a;b": "", "a;\n;": "", "\xff;\xfe": "",
		},
	} {
		for in, want := range cases {
			if name == "as typed" {
				want = in
			}
			if got := csvSafe(in); got != want {
				t.Errorf("F1-R1 %s: csvSafe(%q) = %q, want %q", name, in, got, want)
			}
		}
	}
}

// TestAnExportHoldsNoFormulaHoweverItIsSplit is F1-R1 on the file itself, for
// any mix of the characters the rule is about.
func TestAnExportHoldsNoFormulaHoweverItIsSplit(t *testing.T) {
	t.Parallel()
	check := func(table [][]string) {
		t.Helper()
		var file bytes.Buffer
		if err := writeCSV(&file, table[0], table[1:]); err != nil {
			t.Fatal(err)
		}
		for _, separator := range []string{";", "\t"} {
			for _, cell := range spreadsheetCells(file.String(), separator) {
				if startsFormula(cell) && !harmlessDash.MatchString(cell) {
					t.Fatalf("F1-R1 split on %q, a cell begins with a formula character: %q\nvalues %q\nfile %q", separator, cell, table, file.String())
				}
			}
		}
		back := readCSV(t, &file)
		if len(back) != len(table) {
			t.Fatalf("F1-R1 %d lines read back, want %d: %q", len(back), len(table), table)
		}
		for i, line := range table {
			if len(back[i]) != len(line) {
				t.Fatalf("F1-R1 %q reads back as %q", line, back[i])
			}
			for j, value := range line {
				onlyQuotesAdded(t, value, back[i][j])
			}
		}
	}

	for _, value := range []string{
		" =a", "\t=a", "\n=a", "\r\n@a", " \n\t -a", "\n- item", " ＝a", `"=a`, `" =a`, "\n\"=a", // before the first word
		`a;"=1+1;b`, `a;" =1+1`, `a,b;"=1+1`, "a;-", "a;-\tb", "a\t-;b", "a,b;", `a;"`,
	} {
		check([][]string{{value, "5+5", value}, {"name", value, "5+5"}})
	}
	parts := []string{"=", "+", "-", "@", "＝", "＋", "－", "＠", ";", "\t", "\n", "\r", " ", "'", ",", "\"", "(", ".", "a", "é", "7", "🙂", ")"}
	random := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		table := make([][]string, 2)
		for i := range table {
			table[i] = make([]string, 3)
			for j := range table[i] {
				for range random.IntN(9) {
					table[i][j] += parts[random.IntN(len(parts))]
				}
			}
		}
		check(table)
	}
}

// spreadsheetCells is where a file may begin a cell when it is split on
// separator: line breaks end a row, and a double quote neither holds a cell
// together nor is part of what it begins with, so ""=1+1 is =1+1.
func spreadsheetCells(file, separator string) []string {
	cells := strings.FieldsFunc(file, func(r rune) bool { return strings.ContainsRune(separator+"\r\n", r) })
	for i := range cells {
		cells[i] = strings.TrimLeft(cells[i], ` "`)
	}
	return cells
}

// harmlessDash is a dash with a closing bracket directly after it.
var harmlessDash = regexp.MustCompile(`^[-－]\)`)

func startsFormula(cell string) bool {
	first, _ := utf8.DecodeRuneInString(cell)
	return strings.ContainsRune("=+-@＝＋－＠", first)
}

// onlyQuotesAdded fails unless wrote is value with single quotes put in. The
// CSV reader gives a line break inside a value as \n.
func onlyQuotesAdded(t *testing.T, value, wrote string) {
	t.Helper()
	rest := strings.ReplaceAll(value, "\r\n", "\n")
	for i := 0; i < len(wrote); i++ {
		switch {
		case rest != "" && wrote[i] == rest[0]:
			rest = rest[1:]
		case wrote[i] != '\'':
			t.Fatalf("F1-R1 %q is written as %q, which changes more than adding quotes", value, wrote)
		}
	}
	if rest != "" {
		t.Fatalf("F1-R1 %q is written as %q, which loses %q", value, wrote, rest)
	}
}

// recordingNotifier counts Notify calls.
type recordingNotifier struct{ calls int }

func (n *recordingNotifier) Notify() { n.calls++ }

func TestBroadcastCreateEnqueuesAndNotifies(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	notifier := &recordingNotifier{}
	h.Broadcaster = notifier
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e2", WaitlistID: "wl", Email: "b@x.com", RawData: `{}`})

	// With the number of people that the page showed, as a browser sends it.
	form := url.Values{"subject": {"We launched"}, "body": {"Come back"}}
	given := httptest.NewRecorder()
	h.BroadcastPage(given, withURLParam(withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/broadcast", nil)), "id", "wl"))
	for _, m := range hiddenField.FindAllStringSubmatch(given.Body.String(), -1) {
		form.Set(m[1], m[2])
	}
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/broadcast", strings.NewReader(form.Encode())))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.CreateBroadcast(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	if notifier.calls != 1 {
		t.Errorf("Notify calls = %d, want 1", notifier.calls)
	}
	pending, _ := s.NextPendingDeliveries(10)
	if len(pending) != 2 {
		t.Errorf("pending deliveries = %d, want 2", len(pending))
	}
}

func TestBroadcastCreateRequiresSubjectAndBody(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`})

	form := url.Values{"subject": {""}, "body": {"x"}}
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/broadcast", strings.NewReader(form.Encode())))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.CreateBroadcast(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render with error)", w.Code)
	}
	pending, _ := s.NextPendingDeliveries(10)
	if len(pending) != 0 {
		t.Errorf("pending = %d, want 0 (nothing enqueued on validation error)", len(pending))
	}
}

func TestBroadcastDetailShowsCounts(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	if _, _, err := s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "wl", Subject: "S", Body: "B"}, nil); err != nil {
		t.Fatal(err)
	}

	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/broadcasts/b1", nil))
	req = withURLParam(req, "id", "wl")
	req = withURLParam(req, "bid", "b1")
	w := httptest.NewRecorder()
	h.BroadcastDetail(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Waiting") {
		t.Error("body should show delivery status counts")
	}
}

func TestBroadcastDetailUnknownReturns404(t *testing.T) {
	t.Parallel()
	_, h := setupWaitlistAdmin(t)
	// Need a real waitlist so getWaitlistOr404 passes; the broadcast id is bogus.
	if err := h.Store.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"}); err != nil {
		t.Fatalf("seed waitlist: %v", err)
	}
	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/broadcasts/nope", nil))
	req = withURLParam(req, "id", "wl")
	req = withURLParam(req, "bid", "nope")
	w := httptest.NewRecorder()
	h.BroadcastDetail(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 for unknown broadcast", w.Code)
	}
}

func TestBroadcastDetailWrongWaitlistReturns404(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	if err := s.CreateWaitlist(store.Waitlist{ID: "wlA", Name: "A"}); err != nil {
		t.Fatalf("seed A: %v", err)
	}
	if err := s.CreateWaitlist(store.Waitlist{ID: "wlB", Name: "B"}); err != nil {
		t.Fatalf("seed B: %v", err)
	}
	// Broadcast belongs to wlB.
	if _, _, err := s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wlB", Email: "a@x.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "bB", WaitlistID: "wlB", Subject: "S", Body: "B"}, nil); err != nil {
		t.Fatalf("seed broadcast: %v", err)
	}
	// Request it under wlA's URL → must 404.
	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wlA/broadcasts/bB", nil))
	req = withURLParam(req, "id", "wlA")
	req = withURLParam(req, "bid", "bB")
	w := httptest.NewRecorder()
	h.BroadcastDetail(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 for cross-waitlist broadcast", w.Code)
	}
}

func TestWaitlistNewPage(t *testing.T) {
	t.Parallel()
	_, h := setupWaitlistAdmin(t)
	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/new", nil))
	w := httptest.NewRecorder()
	h.NewPage(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "New waitlist") {
		t.Error("body should contain the new-waitlist form heading")
	}
}

func TestBroadcastPageRenders(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`})
	req := withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/broadcast", nil))
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.BroadcastPage(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Write to everyone") {
		t.Error("body should render the page to write to the waitlist")
	}
}

func TestWaitlistEditRequiresName(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Old"})
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/edit", strings.NewReader("name=")))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.Edit(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Type a name.") {
		t.Error("expected validation error in body")
	}
	got, _ := s.GetWaitlist("wl")
	if got.Name != "Old" {
		t.Errorf("name should be unchanged on validation failure, got %q", got.Name)
	}
}

func TestWaitlistDeleteNotFound(t *testing.T) {
	t.Parallel()
	_, h := setupWaitlistAdmin(t)
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/missing/delete", nil))
	req = withURLParam(req, "id", "missing")
	w := httptest.NewRecorder()
	h.Delete(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestBroadcastCreateEmptyWaitlist(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	form := url.Values{"subject": {"S"}, "body": {"B"}}
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/broadcast", strings.NewReader(form.Encode())))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.CreateBroadcast(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render, no signups)", w.Code)
	}
	pending, _ := s.NextPendingDeliveries(10)
	if len(pending) != 0 {
		t.Errorf("pending = %d, want 0 (nothing enqueued)", len(pending))
	}
}

func TestBroadcastCreateRequiresBody(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{}`})
	form := url.Values{"subject": {"has subject"}, "body": {""}}
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wl/broadcast", strings.NewReader(form.Encode())))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = withURLParam(req, "id", "wl")
	w := httptest.NewRecorder()
	h.CreateBroadcast(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render, empty body)", w.Code)
	}
	pending, _ := s.NextPendingDeliveries(10)
	if len(pending) != 0 {
		t.Errorf("pending = %d, want 0", len(pending))
	}
}

func TestWaitlistEntryDeleteWrongWaitlist(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wlA", Name: "A"})
	_ = s.CreateWaitlist(store.Waitlist{ID: "wlB", Name: "B"})
	_, _, _ = s.CreateEntry(store.WaitlistEntry{ID: "eB", WaitlistID: "wlB", Email: "a@x.com", RawData: `{}`})
	// Try to delete wlB's entry via wlA's URL → 404, entry survives.
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/wlA/entries/eB/delete", nil))
	req = withURLParam(req, "id", "wlA")
	req = withURLParam(req, "entryID", "eB")
	w := httptest.NewRecorder()
	h.DeleteEntry(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
	if n, _ := s.CountEntries("wlB"); n != 1 {
		t.Errorf("wlB entry should survive; count = %d, want 1", n)
	}
}

// failAfter is an io.Writer that accepts n bytes and then refuses, standing in
// for a client that disconnects or a socket that errors mid-download.
type failAfter struct {
	n     int
	wrote int
}

func (f *failAfter) Write(p []byte) (int, error) {
	if f.wrote >= f.n {
		return 0, errors.New("connection reset by peer")
	}
	f.wrote += len(p)
	return len(p), nil
}

// TestWriteCSVReportsATruncatedDownload covers the error path that used to be
// unreachable.
//
// csv.Writer buffers, so a failed write surfaces on a later Write or not until
// Flush. The forms export called Flush and never asked whether it worked, so a
// truncated CSV went out as a clean 200 and the operator got a short file with
// nothing saying it was short. The waitlist export checked; nothing kept the two
// in step.
//
// The response cannot be recovered — status and part of the body are already
// gone — so the whole value of the error is that it gets logged and correlated.
// That only happens if it is returned at all.
func TestWriteCSVReportsATruncatedDownload(t *testing.T) {
	t.Parallel()

	header := []string{"id", "email"}
	rows := make([][]string, 200)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("id-%d", i), "someone@example.com"}
	}

	t.Run("a writer that fails partway is reported", func(t *testing.T) {
		t.Parallel()
		err := writeCSV(&failAfter{n: 64}, header, rows)
		if err == nil {
			t.Fatal("writeCSV reported success for a download that was cut short.\n" +
				"The client keeps a truncated file and the server logs nothing, which " +
				"is exactly the state this returns an error to prevent.")
		}
		// The message has to be diagnosable — how far it got, out of how many.
		// Which of the two failure points reports it depends on buffering:
		// csv.Writer holds ~4KB, so a small export fails at Flush and a large one
		// on a Write. Both carry the count; the assertion is on that, not on
		// which path ran.
		if !strings.Contains(err.Error(), "200") {
			t.Errorf("error %q does not say how many rows were involved, so a short "+
				"file cannot be correlated with anything", err)
		}
	})

	t.Run("a writer that fails immediately is reported", func(t *testing.T) {
		t.Parallel()
		if err := writeCSV(&failAfter{n: 0}, header, rows); err == nil {
			t.Error("writeCSV reported success having written nothing at all")
		}
	})

	t.Run("a failure past the buffer names the row", func(t *testing.T) {
		t.Parallel()
		// Enough data to force real writes through, so the mid-loop Write error
		// path runs rather than only the final Flush.
		big := make([][]string, 4000)
		for i := range big {
			big[i] = []string{fmt.Sprintf("id-%d", i), strings.Repeat("x", 64)}
		}
		err := writeCSV(&failAfter{n: 4096}, header, big)
		if err == nil {
			t.Fatal("writeCSV reported success for a download cut short mid-stream")
		}
		if !strings.Contains(err.Error(), "of 4000") {
			t.Errorf("error %q does not name the row it stopped at", err)
		}
	})

	t.Run("a healthy writer succeeds and writes every row", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		if err := writeCSV(&buf, header, rows); err != nil {
			t.Fatalf("writeCSV: %v", err)
		}
		if got := strings.Count(strings.TrimSpace(buf.String()), "\n") + 1; got != len(rows)+1 {
			t.Errorf("wrote %d lines, want %d (header + %d rows)", got, len(rows)+1, len(rows))
		}
	})
}

// The waitlist admin paths had no validation of any kind before this — not on
// the redirect, not on anything but the name.

func TestWaitlistCreateRejectsUnusableRedirect(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	form := url.Values{"name": {"Launch"}, "redirect": {"htp://customer.example/joined"}}
	req := withUser(httptest.NewRequest("POST", "/admin/waitlists/new", strings.NewReader(form.Encode())))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Create(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render with the reason)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Redirect must be") {
		t.Errorf("page did not explain the redirect problem; got:\n%s", w.Body.String())
	}
	if wls, _ := s.ListWaitlists(); len(wls) != 0 {
		t.Errorf("stored %d waitlists, want 0", len(wls))
	}
}

func TestWaitlistEditRejectsUnusableRedirect(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl1", Name: "Launch", Redirect: "https://customer.example/joined"})

	form := url.Values{"name": {"Launch"}, "redirect": {"customer.example/joined"}}
	req := withURLParam(withUser(httptest.NewRequest("POST", "/admin/waitlists/wl1/edit", strings.NewReader(form.Encode()))), "id", "wl1")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Edit(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render with the reason)", w.Code)
	}
	got, err := s.GetWaitlist("wl1")
	if err != nil {
		t.Fatalf("GetWaitlist: %v", err)
	}
	if got.Redirect != "https://customer.example/joined" {
		t.Errorf("stored redirect = %q, want the original — a rejected edit must not "+
			"overwrite the working value", got.Redirect)
	}
}
