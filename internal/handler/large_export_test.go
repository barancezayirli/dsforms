package handler

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sender"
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
		{"messages", []string{"id", "submitted_at", "ip", "read", "tags"}, func(t *testing.T, records []map[string]string) func() []byte {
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
		{"sign-ups", []string{"position", "email", "joined_at", "left_at"}, func(t *testing.T, records []map[string]string) func() []byte {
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

// aBreak is whatever a line ends with: what the Unicode standard says a line must break after
// (UAX 14).
var aBreak = regexp.MustCompile("\r\n|[\n\v\f\r\u0085\u2028\u2029]")

// further is what each further line of one field begins with.
const further = "    "

// inOneCell is what the last column says of these fields: "name: value" for each, in the order of
// their names, and whatever goes on in another line is set in there.
func inOneCell(fields map[string]string) string {
	var all []string
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		all = append(all, aBreak.ReplaceAllString(name+": "+fields[name], "${0}"+further))
	}
	return strings.Join(all, "\n")
}

// isWhole fails unless every field of every record is in the file: in the column of its name,
// or in the last one as inOneCell has them. It gives the names that have a column.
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
		if got, want := line[len(line)-1], inOneCell(left); got != want {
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

// TestTheUsualFieldsHaveAColumnOfTheirOwn: who wrote and what, however the name of the field is
// spelled and however few have it. As many names as there are columns are in more messages.
func TestTheUsualFieldsHaveAColumnOfTheirOwn(t *testing.T) { // large exports
	t.Parallel()
	usual := []string{"name", "Full Name", "full_name", "fullName", "EMAIL", "From", "subject", "Message", "body", "Content"}
	for _, e := range exports() {
		for what, seldom := range map[string][]string{"in one message": usual, "in one message, with others like them": slices.Concat(usual, spellings("message"), spellings("content"))} {
			t.Run(e.name+", "+what, func(t *testing.T) {
				t.Parallel()
				records := []map[string]string{{}, {}, {}}
				for _, record := range records {
					for _, name := range names("aa", fieldColumns) {
						record[name] = "x"
					}
				}
				all := []string{"email", "message"} // which every message has beside those
				for _, name := range all {
					for i := range records {
						records[i][name] = fmt.Sprint(name, " of ", i)
					}
				}
				for _, name := range seldom {
					records[1][name] = "y " + name
				}
				columns := isWhole(t, e, e.of(t, records), records)
				if len(seldom) == len(usual) {
					all = append(all, usual...)
				}
				for _, name := range all {
					if !slices.Contains(columns, name) {
						t.Errorf("%q has no column", name)
					}
				}
			})
		}
	}
}

// spellings is a word in each way that capitals and small letters allow, the first in small ones.
func spellings(word string) []string {
	return respelled(word, func(letter byte) string { return string(letter - 'a' + 'A') })
}

// respelled is a word with each choice of its letters changed, the first with none.
func respelled(word string, change func(letter byte) string) (all []string) {
	for which := range 1 << len(word) {
		var way strings.Builder
		for i := range len(word) {
			if which&(1<<i) != 0 {
				way.WriteString(change(word[i]))
			} else {
				way.WriteByte(word[i])
			}
		}
		all = append(all, way.String())
	}
	return all
}

// TestAUsualFieldInSmallLettersKeepsItsColumn beside a crowd of others that count as usual too, in
// as many messages or in more: two posts can't move what a real message has into the last column.
func TestAUsualFieldInSmallLettersKeepsItsColumn(t *testing.T) { // large exports
	t.Parallel()
	apart := func(by string) []string {
		return respelled("fullname", func(letter byte) string { return by + string(letter) })[1:]
	}
	message, content := spellings("message")[1:], spellings("content")[1:]
	real := map[string]string{"email": "jane@example.org", "message": "hello", "name": "Jane"}
	for _, e := range exports() {
		for what, posts := range map[string][2][]string{
			"in capitals, each its own": {message, content},
			"in capitals, both alike":   {slices.Concat(message, content), slices.Concat(message, content)},
			"in small letters, spaced":  {apart(" "), apart("_")},
		} {
			t.Run(e.name+", "+what, func(t *testing.T) {
				t.Parallel()
				records := []map[string]string{{}, maps.Clone(real), {}}
				for i, names := range posts {
					for _, name := range names {
						records[2*i][name] = "x " + name
					}
				}
				columns := isWhole(t, e, e.of(t, records), records)
				for _, name := range slices.Sorted(maps.Keys(real)) {
					if !slices.Contains(columns, name) {
						t.Errorf("%q of a real message has no column", name)
					}
				}
			})
		}
	}
}

// TestNoValueLooksLikeAnotherField in the last column, however a line of it ends, and no name
// does either: each line that is not set in begins a field.
func TestNoValueLooksLikeAnotherField(t *testing.T) { // large exports
	t.Parallel()
	const lie = "email: boss@example.org"
	for _, e := range exports() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()
			said := map[string]string{"zz-last": "the end"}
			for i, end := range []string{"\n", "\r\n", "\r", "\v", "\f", "\u0085", "\u2028", "\u2029", "\n\n", "\n\r"} {
				said[fmt.Sprint("said-", i)] = "well" + end + lie + end + lie
				said[fmt.Sprint("named-", i, end, lie)] = "x"
			}
			records := []map[string]string{said, {}, {}}
			for _, name := range names("aa", fieldColumns) {
				records[1][name], records[2][name] = "x", "y"
			}
			for _, line := range readCSV(t, bytes.NewReader(e.of(t, records)))[1:] {
				if ofRecord(t, line) != 0 {
					continue
				}
				var begun, want []string
				for _, one := range aBreak.Split(line[len(line)-1], -1) {
					if one != "" && !strings.HasPrefix(one, further) {
						begun = append(begun, one)
					}
				}
				for _, name := range slices.Sorted(maps.Keys(said)) {
					want = append(want, aBreak.Split(name+": "+said[name], 2)[0])
				}
				if !slices.Equal(begun, want) {
					t.Errorf("these lines begin a field:\n%q\nwant\n%q", begun, want)
				}
			}
		})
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
				onlyQuotesAdded(t, inOneCell(odd), line[len(line)-1])
			}
		})
	}
}

// mostHave is which names get a column, as the downloads always chose them: the usual ones, then
// other spellings of them, then those that most records have, and of as many the first by name.
// It is written once more here, and counts every name there is.
func mostHave(records []map[string]string) []string {
	has := map[string]int{}
	for _, record := range records {
		for name := range record {
			has[name]++
		}
	}
	all := slices.Sorted(maps.Keys(has))
	slices.SortStableFunc(all, func(x, y string) int {
		return cmp.Or(sender.Nearness(x)-sender.Nearness(y), has[y]-has[x])
	})
	return slices.Sorted(slices.Values(all[:fieldColumns]))
}

// TestNoColumnIsLostHoweverManyNamesThereAre: visitors pick the names, and may send any number of
// them. What two messages have keeps its column before what one has, also where thousands of other
// names stand between the two, and also where those are long.
func TestNoColumnIsLostHoweverManyNamesThereAre(t *testing.T) { // large exports, T28 review 1
	t.Parallel()
	for what, tt := range map[string]struct{ messages, own, long int }{
		"more than 5000 names":       {52, 200, 12},
		"more than 4 MB of names":    {52, 90, 1000},
		"many more, and seldom ones": {120, 200, 12},
	} {
		for _, e := range exports() {
			t.Run(what+", "+e.name, func(t *testing.T) {
				t.Parallel()
				random := rand.New(rand.NewPCG(28, 1))
				records := make([]map[string]string, tt.messages)
				for i := range records {
					records[i] = map[string]string{"email": "jane@example.org"}
					for n := range tt.own {
						name := fmt.Sprintf("%012x", random.Uint64()>>16)
						records[i][name+strings.Repeat("0", tt.long-len(name))] = fmt.Sprint("x ", n)
					}
				}
				// The first message and the last, and two in the middle.
				records[0]["zcompany"], records[tt.messages-1]["zcompany"] = "Lind", "Lind and Daughters"
				records[tt.messages/2]["zphone"], records[tt.messages/2+1]["zphone"] = "1", "2"
				want := mostHave(records)
				if !slices.Contains(want, "zcompany") || !slices.Contains(want, "zphone") {
					t.Fatal("what two messages have gets no column, so this tests nothing")
				}
				columns := isWhole(t, e, e.of(t, records), records)
				if !slices.Equal(columns, want) {
					for _, name := range want {
						if !slices.Contains(columns, name) {
							t.Errorf("%.40q had a column and has none", name)
							break
						}
					}
					t.Errorf("the columns are not those of before: zcompany has one: %v, zphone: %v", slices.Contains(columns, "zcompany"), slices.Contains(columns, "zphone"))
				}
			})
		}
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
