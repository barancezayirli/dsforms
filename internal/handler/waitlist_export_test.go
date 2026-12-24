package handler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/store"
)

func TestWaitlistExportCSV(t *testing.T) {
	t.Parallel()
	s, h := setupWaitlistAdmin(t)
	_ = s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"})
	_, _ = s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{"name":"Al"}`}, store.NoLimit())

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
	_, _ = s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "a@x.com", RawData: `{"note":"=cmd|'/c calc'!A1"}`}, store.NoLimit())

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
	if _, err := s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "wl", Email: "+ada@example.com",
		RawData: `{"=sum":"-one","'=quoted":"'=two","name":"Ada"}`}, store.NoLimit()); err != nil {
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
	if err := writes(&out, given, [][]string{given, given}); err != nil {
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

// writes is writeCSV as these tests call it, with the whole table in hand.
func writes(to io.Writer, header []string, rows [][]string) error {
	return writeCSV(to, header, len(rows), slices.Values(rows))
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
		if err := writes(&file, table[0], table[1:]); err != nil {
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
		err := writes(&failAfter{n: 64}, header, rows)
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
		if err := writes(&failAfter{n: 0}, header, rows); err == nil {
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
		err := writes(&failAfter{n: 4096}, header, big)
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
		if err := writes(&buf, header, rows); err != nil {
			t.Fatalf("writeCSV: %v", err)
		}
		if got := strings.Count(strings.TrimSpace(buf.String()), "\n") + 1; got != len(rows)+1 {
			t.Errorf("wrote %d lines, want %d (header + %d rows)", got, len(rows)+1, len(rows))
		}
	})
}
