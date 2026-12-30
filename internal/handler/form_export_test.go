package handler

import (
	"encoding/csv"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

func TestExportCSVContentType(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "a@b.com"})
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/export", "")
	ct := w.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/csv") {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}
}

func TestExportCSVHeaders(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice","email":"a@b.com"}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s2", FormID: "f1", RawData: `{"name":"Bob","phone":"123"}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/export", "")
	body := w.Body.String()
	// Header should contain union of keys: email, name, phone (sorted)
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) < 1 {
		t.Fatal("no CSV output")
	}
	header := lines[0]
	if !strings.Contains(header, "email") || !strings.Contains(header, "name") || !strings.Contains(header, "phone") {
		t.Errorf("header = %q, missing expected field columns", header)
	}
}

func TestExportCSVValues(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice","email":"a@b.com"}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s2", FormID: "f1", RawData: `{"name":"Bob","phone":"123"}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/export", "")
	body := w.Body.String()
	// Row for s1 should have email=a@b.com but phone="" (missing)
	if !strings.Contains(body, "Alice") || !strings.Contains(body, "a@b.com") {
		t.Error("CSV missing Alice's data")
	}
	if !strings.Contains(body, "Bob") || !strings.Contains(body, "123") {
		t.Error("CSV missing Bob's data")
	}
}

func TestExportCSVSanitizesFormulas(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	// Malicious field value starting with '=' (formula trigger).
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"message":"=cmd|'/c calc'!A1"}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/export", "")
	body := w.Body.String()
	// The dangerous value must be neutralized with a leading apostrophe.
	if !strings.Contains(body, "'=cmd") {
		t.Errorf("formula not sanitized; CSV body = %q", body)
	}
}

// TestTheFormExportWritesAFieldNameAsText is F1-R1.
func TestTheFormExportWritesAFieldNameAsText(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	at := time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)
	for _, sub := range []store.Submission{
		{ID: "s1", IP: "203.0.113.7", CreatedAt: at, RawData: `{"=sum":"one","+plus":"two","-minus":"three","@at":"four","\ttab":"five","name":"=six"}`},
		{ID: "s2", IP: "2001:db8::1", CreatedAt: at.Add(time.Minute), RawData: `{"name":"Ada","age":"36"}`},
	} {
		sub.FormID = "f1"
		if _, err := s.TakeSubmission(sub, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}

	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/export", "")

	got := readCSV(t, w.Body)
	slices.SortFunc(got[1:], slices.Compare)
	want := [][]string{
		{"id", "submitted_at", "ip", "read", "tags", "'\ttab", "'+plus", "'-minus", "'=sum", "'@at", "age", "name"},
		{"s1", "2026-12-21T09:30:00Z", "203.0.113.7", "false", "", "five", "two", "three", "one", "four", "", "'=six"},
		{"s2", "2026-12-21T09:31:00Z", "2001:db8::1", "false", "", "", "", "", "", "", "36", "Ada"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("F1-R1 the export is\n%q\nwant\n%q", got, want)
	}
}

// TestTheFormExportHasTheTagsOfEachMessage: in one column, in the order they were put there. A
// field of the form that is called so too stays beside it, and a tag is never a formula.
func TestTheFormExportHasTheTagsOfEachMessage(t *testing.T) { // TAG-AC3, TAG-R2, E6
	t.Parallel()
	s, r := setupAdmin(t)
	if err := s.CreateForm(store.Form{ID: "f1", Name: "C"}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)
	for n, tags := range [][]string{{"Sales lead", "big order"}, {"-1/2", "O'Neill & Sons"}, nil} {
		id := fmt.Sprint("s", n+1)
		sub := store.Submission{ID: id, FormID: "f1", IP: "203.0.113.7", CreatedAt: at, RawData: `{"tags":"typed"}`}
		if _, err := s.TakeSubmission(sub, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		for _, tag := range tags {
			if _, err := s.Tag(id, tag, false, at); err != nil {
				t.Fatal(err)
			}
		}
	}

	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/export", "")

	got := readCSV(t, w.Body)
	slices.SortFunc(got[1:], slices.Compare)
	want := [][]string{
		{"id", "submitted_at", "ip", "read", "tags", "tags"},
		{"s1", "2026-12-21T09:30:00Z", "203.0.113.7", "false", "Sales lead, big order", "typed"},
		{"s2", "2026-12-21T09:30:00Z", "203.0.113.7", "false", "'-1/2, O'Neill & Sons", "typed"},
		{"s3", "2026-12-21T09:30:00Z", "203.0.113.7", "false", "", "typed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TAG-AC3 the export is\n%q\nwant\n%q", got, want)
	}
}

// readCSV reads an export the way a spreadsheet does.
func readCSV(t *testing.T, r io.Reader) [][]string {
	t.Helper()
	lines, err := csv.NewReader(r).ReadAll()
	if err != nil {
		t.Fatalf("reading the export: %v", err)
	}
	if len(lines) == 0 {
		t.Fatal("the export has no header")
	}
	return lines
}

func TestExportCSVEmpty(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/export", "")
	body := w.Body.String()
	// Should have header but no data rows
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) != 1 {
		t.Errorf("lines = %d, want 1 (header only)", len(lines))
	}
}
