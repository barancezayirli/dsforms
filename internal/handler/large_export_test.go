package handler

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// Large exports: a file has a column for each of 200 fields at most, and what a message has
// beyond them stands in one last column.

const (
	fieldColumns = 200
	theRest      = "Other fields"
)

// anExport is one of the two downloads there are.
type anExport struct {
	name  string
	fixed []string // the columns of every file
	// kept keeps these records, the oldest first, and gives what downloads the file.
	kept func(t *testing.T, records []map[string]string) (download func() []byte)
}

// of is the file of these records.
func (e anExport) of(t *testing.T, records []map[string]string) []byte {
	t.Helper()
	return e.kept(t, records)()
}

var from = time.Date(2027, 3, 1, 9, 30, 0, 0, time.UTC)

func exports() []anExport {
	typed := func(t *testing.T, record map[string]string) string {
		raw, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	took := func(t *testing.T, err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	return []anExport{
		{"messages", []string{"id", "submitted_at", "ip", "read"}, func(t *testing.T, records []map[string]string) func() []byte {
			s, r := setupAdmin(t)
			took(t, s.CreateForm(store.Form{ID: "f1", Name: "C"}))
			for i, record := range records {
				_, err := s.TakeSubmission(store.Submission{ID: fmt.Sprintf("n%04d", i), FormID: "f1", IP: "203.0.113.7", CreatedAt: from.Add(time.Duration(i) * time.Minute),
					RawData: typed(t, record)}, store.NoLimit())
				took(t, err)
			}
			signedIn := loginCookie(t, s)
			return func() []byte {
				w := doAdminRequestAs(t, signedIn, r, "GET", "/admin/forms/f1/export", "")
				if w.Code != http.StatusOK {
					t.Fatalf("the export answers %d", w.Code)
				}
				return w.Body.Bytes()
			}
		}},
		{"sign-ups", []string{"position", "email", "joined_at"}, func(t *testing.T, records []map[string]string) func() []byte {
			s, h := setupWaitlistAdmin(t)
			took(t, s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"}))
			for i, record := range records {
				_, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("e", i), WaitlistID: "wl", Email: fmt.Sprintf("n%04d@example.org", i), CreatedAt: from,
					RawData: typed(t, record)}, store.NoLimit())
				took(t, err)
			}
			return func() []byte {
				w := httptest.NewRecorder()
				h.ExportCSV(w, withURLParam(withUser(httptest.NewRequest("GET", "/admin/waitlists/wl/export", nil)), "id", "wl"))
				if w.Code != http.StatusOK {
					t.Fatalf("the export answers %d", w.Code)
				}
				return w.Body.Bytes()
			}
		}},
	}
}

// ofRecord is which record a line of a file is of.
func ofRecord(t *testing.T, line []string) (n int) {
	t.Helper()
	for _, cell := range line {
		if got, _ := fmt.Sscanf(cell, "n%04d", &n); got == 1 {
			return n
		}
	}
	t.Fatalf("the line %q is of no record", line)
	return 0
}

// names is so many names of fields, in the order of the alphabet.
func names(prefix string, many int) (all []string) {
	for i := range many {
		all = append(all, fmt.Sprintf("%s-%04d", prefix, i))
	}
	return all
}

// TestAFileWithUpTo200FieldsIsAsItAlwaysWas, to the byte: the fixed columns, and one for each
// field that anybody sent, in the order of their names.
func TestAFileWithUpTo200FieldsIsAsItAlwaysWas(t *testing.T) { // large exports
	t.Parallel()
	for _, e := range exports() {
		for _, many := range []int{0, 1, fieldColumns - 1, fieldColumns} {
			t.Run(fmt.Sprintf("%s, %d fields", e.name, many), func(t *testing.T) {
				t.Parallel()
				all := names("field", many)
				records := []map[string]string{{}, {}, {}}
				for i, name := range all { // each has some, and nobody has all
					records[i%3][name] = fmt.Sprintf("a \"word\", %d", i)
				}
				file := e.of(t, records)
				lines := readCSV(t, bytes.NewReader(file))
				if want := append(slices.Clone(e.fixed), all...); !slices.Equal(lines[0], want) {
					t.Fatalf("the header is %q, want %q", lines[0], want)
				}
				for _, line := range lines[1:] {
					n := ofRecord(t, line)
					for i, name := range all {
						if got := line[len(e.fixed)+i]; got != records[n][name] {
							t.Errorf("record %d has %q as %q, want %q", n, name, got, records[n][name])
						}
					}
				}
				var again bytes.Buffer
				w := csv.NewWriter(&again)
				if err := w.WriteAll(lines); err != nil || !bytes.Equal(again.Bytes(), file) {
					t.Errorf("the file is written otherwise than such a table is (%v)", err)
				}
			})
		}
	}
}

// isWhole fails unless every field of every record is in the file: in the column of its name,
// or in the last one as "name: value", those of one record in the order of their names. It gives
// the names that have a column.
func isWhole(t *testing.T, e anExport, file []byte, records []map[string]string) (columns []string) {
	t.Helper()
	lines := readCSV(t, bytes.NewReader(file))
	header := lines[0]
	if want := len(e.fixed) + fieldColumns + 1; len(header) != want || header[want-1] != theRest || !slices.Equal(header[:len(e.fixed)], e.fixed) {
		t.Fatalf("the header has %d columns, the last %q; want %d, the last %q", len(header), header[len(header)-1], want, theRest)
	}
	columns = header[len(e.fixed) : len(header)-1]
	if !slices.IsSorted(columns) || len(slices.Compact(slices.Clone(columns))) != fieldColumns {
		t.Errorf("the columns of the fields are not 200 names in their order: %q", columns)
	}
	if len(lines) != len(records)+1 {
		t.Fatalf("%d lines, want %d and the header", len(lines), len(records))
	}
	for _, line := range lines[1:] {
		n := ofRecord(t, line)
		left := maps.Clone(records[n])
		for i, name := range columns {
			if got := line[len(e.fixed)+i]; got != left[name] {
				t.Errorf("record %d has %q as %q, want %q", n, name, got, left[name])
			}
			delete(left, name)
		}
		var rest []string
		for _, name := range slices.Sorted(maps.Keys(left)) {
			rest = append(rest, name+": "+left[name])
		}
		if got, want := line[len(line)-1], strings.Join(rest, "\n"); got != want {
			t.Errorf("record %d has beside its columns\n%q\nwant\n%q", n, got, want)
		}
	}
	return columns
}

// TestTheFieldsMostMessagesHaveKeepTheirColumns: with a few names too many, and
// with a great many, where each message has names of its own.
func TestTheFieldsMostMessagesHaveKeepTheirColumns(t *testing.T) { // large exports
	t.Parallel()
	common := []string{"email", "message", "zz-company"} // the last ones by their names too
	for _, e := range exports() {
		for _, own := range []int{66, 700} { // of each record, which nobody else has
			t.Run(fmt.Sprintf("%s, %d of their own", e.name, own), func(t *testing.T) {
				t.Parallel()
				records := make([]map[string]string, 3)
				for i := range records {
					records[i] = map[string]string{}
					for _, name := range common {
						records[i][name] = fmt.Sprintf("%s of %d", name, i)
					}
					for _, name := range names(fmt.Sprint("own-", i), own) {
						records[i][name] = "x " + name
					}
				}
				records[1]["zy-of-two"], records[2]["zy-of-two"] = "a", "b"
				file := e.of(t, records)
				columns := isWhole(t, e, file, records)
				for _, name := range append(slices.Clone(common), "zy-of-two") {
					if !slices.Contains(columns, name) {
						t.Errorf("%q, which more messages have than the others, has no column", name)
					}
				}
				if !bytes.Equal(file, e.of(t, records)) {
					t.Error("the same export twice gives two files")
				}
			})
		}
	}
}

// TestTheLastColumnIsTextLikeAnyOther: whatever is in a name or in a value begins no formula
// there, and a field may be called as the column is.
func TestTheLastColumnIsTextLikeAnyOther(t *testing.T) { // large exports, F1-R1
	t.Parallel()
	odd := map[string]string{"=1+1": "=2+2", "+a\n=b": "c", "a": "x\n=3+3;=4+4\t@five", "b\t-c": "\r\n+6", theRest: "-7", " @d": "\"=8", "": "=9"}
	for _, e := range exports() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()
			records := []map[string]string{maps.Clone(odd), {}, {}}
			for _, name := range names("usual", fieldColumns) {
				records[1][name], records[2][name] = "x", "y"
			}
			file := e.of(t, records)
			for _, separator := range []string{";", "\t"} {
				for _, cell := range spreadsheetCells(string(file), separator) {
					if startsFormula(cell) {
						t.Errorf("F1-R1 split on %q, a cell begins with a formula character: %q", separator, cell)
					}
				}
			}
			for _, line := range readCSV(t, bytes.NewReader(file))[1:] {
				if ofRecord(t, line) != 0 {
					continue
				}
				var rest []string
				for _, name := range slices.Sorted(maps.Keys(odd)) {
					rest = append(rest, name+": "+odd[name])
				}
				onlyQuotesAdded(t, strings.Join(rest, "\n"), line[len(line)-1])
			}
		})
	}
}

// TestAnExportGrowsAsWhatIsInItDoes, and not as its columns times its rows: twice as many
// messages, each with names of its own, take about twice as much, in the file and in memory.
// It is not parallel, since what is allocated is counted for the whole program.
func TestAnExportGrowsAsWhatIsInItDoes(t *testing.T) { // large exports
	const own = 1000
	for _, e := range exports() {
		takes := func(many int) (file int, memory uint64) {
			records := make([]map[string]string, many)
			for i := range records {
				records[i] = map[string]string{}
				for _, name := range names(fmt.Sprint(i), own) {
					records[i][name] = "x"
				}
			}
			download := e.kept(t, records)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			file = len(download())
			runtime.ReadMemStats(&after)
			return file, after.TotalAlloc - before.TotalAlloc
		}
		file, memory := takes(20)
		file2, memory2 := takes(40)
		if file2 > 3*file || memory2 > 3*memory {
			t.Errorf("%s: with twice as many the file has %d bytes and not %d, and %d are allocated and not %d; want about twice as many of each",
				e.name, file2, file, memory2, memory)
		}
	}
}
