package sheet

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

// The columns of a file whose fields visitors named (PAY-AC34, PAY-R20): none is lost, none can
// pass for another, and however many there are the file stays one that a spreadsheet opens.

var fixed = []string{"id", "came"}

// table is the file of these records, as whoever makes one goes about it.
func table(c *Columns, records ...map[string]string) (header []string, rows [][]string) {
	for _, one := range records {
		c.Add(one)
	}
	header = c.Header(fixed)
	for n, one := range records {
		rows = append(rows, c.Row([]string{fmt.Sprint(n), "today"}, one))
	}
	return header, rows
}

// many is a record with fields f0000, f0001 and so on, from one number up to another.
func many(from, to int) map[string]string {
	out := map[string]string{}
	for n := from; n < to; n++ {
		out[fmt.Sprintf("f%04d", n)] = fmt.Sprint("v", n)
	}
	return out
}

func with(record map[string]string, more ...string) map[string]string {
	for i := 0; i < len(more); i += 2 {
		record[more[i]] = more[i+1]
	}
	return record
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("PAY-AC34 %s: %q, want %q", what, got, want)
	}
}

// each has every line as long as the header: a spreadsheet would show a value under another name.
func each(t *testing.T, header []string, rows [][]string) {
	t.Helper()
	for n, row := range rows {
		if len(row) != len(header) {
			t.Errorf("PAY-AC34 line %d has %d values under %d names", n, len(row), len(header))
		}
	}
}

func TestEveryFieldThatAnyRecordHasGetsAColumn(t *testing.T) { // PAY-AC34
	t.Parallel()
	for _, sparing := range []bool{false, true} {
		header, rows := table(&Columns{Sparing: sparing},
			map[string]string{"name": "Ada", "message": "Hello"}, map[string]string{}, map[string]string{"size": "L", "name": "Ben"})
		same(t, "the names stand in their order", header, []string{"id", "came", "message", "name", "size"})
		same(t, "the first", rows[0], []string{"0", "today", "Hello", "Ada", ""})
		same(t, "one without a field", rows[1], []string{"1", "today", "", "", ""})
		same(t, "the last", rows[2], []string{"2", "today", "", "Ben", "L"})
	}
	same(t, "a file without a record", (&Columns{}).Header(fixed), fixed)
}

// TestTwoHundredFieldsHaveAColumn: with one more, the usual names keep theirs, then other
// spellings of them, then what most records have, then the first by their names.
func TestTwoHundredFieldsHaveAColumn(t *testing.T) { // PAY-AC34
	t.Parallel()
	full, _ := table(&Columns{}, many(0, 200))
	if len(full) != 202 || full[201] != "f0199" {
		t.Errorf("PAY-AC34 with 200 fields there are %d columns, and the last is %q", len(full), full[len(full)-1])
	}
	record := with(many(0, 300), "zz-often", "yes", "email", "ada@people.example", "message", "Hello", "E-Mail", "her other one")
	header, rows := table(&Columns{}, record, map[string]string{"zz-often": "again"}, map[string]string{"f0001": "short"})
	each(t, header, rows)
	if n := len(header); n != 2+200+1 || header[n-1] != "Other fields" {
		t.Fatalf("PAY-AC34 with 304 fields there are %d columns, and the last is %q", n, header[n-1])
	}
	for name, want := range map[string]bool{"email": true, "message": true, "E-Mail": true, "zz-often": true, "f0001": true, "f0195": true, "f0196": false, "f0299": false} {
		if slices.Contains(header, name) != want {
			t.Errorf("PAY-AC34 the field %q has a column of its own: %t, want %t", name, !want, want)
		}
	}
	if !slices.IsSorted(header[2:202]) {
		t.Errorf("PAY-AC34 the names stand in no order: %q", header)
	}
	rest := rows[0][202]
	lines := strings.Split(rest, "\n")
	if len(lines) != 104 || lines[0] != "f0196: v196" || lines[103] != "f0299: v299" {
		t.Errorf("PAY-AC34 the last column has %d lines, from %q to %q", len(lines), lines[0], lines[len(lines)-1])
	}
	if got := rows[1][202] + rows[2][202]; got != "" {
		t.Errorf("PAY-AC34 with no other field the last column says %q", got)
	}
}

// TestNoValueLooksLikeAnotherField in the last column: whoever sends a line break and a name
// would have written a field that nobody sent.
func TestNoValueLooksLikeAnotherField(t *testing.T) { // PAY-AC34
	t.Parallel()
	for what, ends := range map[string]string{"a new line": "\n", "of Windows": "\r\n", "a return": "\r", "of a page": "\f", "down": "\v",
		"of the next line": "\u0085", "between lines": "\u2028", "between paragraphs": "\u2029"} {
		record := with(many(0, 200), "zz-a", "one"+ends+"zz-paid: yes", "zz-b"+ends+"zz-free", "two")
		_, rows := table(&Columns{}, record)
		want := "zz-a: one" + ends + "    zz-paid: yes\nzz-b" + ends + "    zz-free: two"
		if got := rows[0][202]; got != want {
			t.Errorf("PAY-AC34 with a line that ends %s it says %q, want %q", what, got, want)
		}
	}
}

// TestTooManyNamesAreForgottenAndNoFieldIsLost: the file with everything holds no more names than
// it has to, and a download counts each.
func TestTooManyNamesAreForgottenAndNoFieldIsLost(t *testing.T) { // PAY-AC34
	t.Parallel()
	usual := map[string]string{"email": "ada@people.example", "zz-size": "L"}
	records := []map[string]string{usual, usual}
	for n := range 6 {
		records = append(records, many(n*1000, (n+1)*1000))
	}
	late := map[string]string{"zz-late": "here", "zz-size": "M"}
	records = append(records, late, late, late)
	for _, sparing := range []bool{false, true} {
		c := &Columns{Sparing: sparing}
		for _, one := range records {
			c.Add(one)
			if n := len(c.has); sparing && n > 5000 {
				t.Fatalf("PAY-AC34 it holds %d names", n)
			}
		}
		if n := len(c.has); !sparing && n != 6003 {
			t.Errorf("PAY-AC34 a download counts %d names, want each of 6003", n)
		}
		header := c.Header(fixed)
		for _, name := range []string{"email", "zz-size", "zz-late"} {
			if !slices.Contains(header, name) {
				t.Errorf("PAY-AC34 sparing %t: what most have, %q, has no column", sparing, name)
			}
		}
		if len(header) != 203 || header[202] != "Other fields" {
			t.Fatalf("PAY-AC34 sparing %t: there are %d columns, and the last is %q", sparing, len(header), header[len(header)-1])
		}
		for n, record := range records {
			row := c.Row([]string{"", ""}, record)
			found := 0
			for i, value := range row[2:202] {
				if name := header[2+i]; value != record[name] {
					t.Fatalf("PAY-AC34 sparing %t: line %d has %q under %q, want %q", sparing, n, value, name, record[name])
				} else if value != "" {
					found++
				}
			}
			if row[202] != "" {
				found += strings.Count(row[202], "\n") + 1
			}
			if found != len(record) {
				t.Errorf("PAY-AC34 sparing %t: line %d has %d of its %d fields", sparing, n, found, len(record))
			}
		}
	}
}

// TestWhatTheLastRecordHadForgottenIsInTheFile: no record comes after it to bring a new name.
func TestWhatTheLastRecordHadForgottenIsInTheFile(t *testing.T) { // PAY-AC34
	t.Parallel()
	record := many(0, 5001)
	c := &Columns{Sparing: true}
	c.Add(record)
	header := c.Header(fixed)
	if len(header) != 203 || header[202] != "Other fields" {
		t.Fatalf("PAY-AC34 there are %d columns, and the last is %q", len(header), header[len(header)-1])
	}
	if others := strings.Split(c.Row([]string{"", ""}, record)[202], "\n"); len(others) != 5001-200 {
		t.Errorf("PAY-AC34 in the last column are %d fields, want the 4801 that have none of their own", len(others))
	}
}

// TestAFewNamesOfAGreatLengthAllHaveAColumn: they are too long to hold many, and none is given up
// for that while there are columns.
func TestAFewNamesOfAGreatLengthAllHaveAColumn(t *testing.T) { // PAY-AC34
	t.Parallel()
	c := &Columns{Sparing: true}
	var record = map[string]string{}
	for n := range 9 {
		record[strings.Repeat(fmt.Sprint(n), 1<<20)] = "v"
	}
	c.Add(record)
	if c.Header(fixed); len(c.names) != 9 || c.hasOthers {
		t.Errorf("PAY-AC34 of nine names %d have a column, and others stand in the last one: %t", len(c.names), c.hasOthers)
	}
}

// TestLongNamesAreForgottenByTheirBytes too, however few they are: what is held of them stays small.
func TestLongNamesAreForgottenByTheirBytes(t *testing.T) { // PAY-AC34
	t.Parallel()
	c := &Columns{Sparing: true}
	for n := range 2000 { // fewer than are too many by their number
		c.Add(map[string]string{fmt.Sprint(strings.Repeat("n", 10_000), n): "x"})
		held := 0
		for name := range c.has {
			held += len(name)
		}
		if held > 4<<20+10_004 {
			t.Fatalf("PAY-AC34 after %d records %d bytes of names are held", n+1, held)
		}
	}
}

// full takes so many bytes, as a disk or a browser that goes away does.
type full struct{ left int }

var errFull = errors.New("zz no space left")

func (f *full) Write(p []byte) (int, error) {
	if len(p) > f.left {
		return 0, errFull
	}
	f.left -= len(p)
	return len(p), nil
}

func rowsOf(n int, value string) func(yield func([]string) bool) {
	return func(yield func([]string) bool) {
		for i := range n {
			if !yield([]string{fmt.Sprint(i), value}) {
				return
			}
		}
	}
}

// TestAFileIsWrittenWholeOrSaysThatItIsNot: a short one looks like a whole one. It says how far it
// came.
func TestAFileIsWrittenWholeOrSaysThatItIsNot(t *testing.T) { // PAY-AC34, F1-R1
	t.Parallel()
	var out bytes.Buffer
	if err := Write(&out, []string{"id", "=name"}, 2, rowsOf(2, "@SUM(A1), \"b\"\nc")); err != nil {
		t.Fatal(err)
	}
	read, err := csv.NewReader(&out).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the first line", read[0], []string{"id", "'=name"})
	same(t, "the last line", read[2], []string{"1", "'@SUM(A1), \"b\"\nc"})

	long := strings.Repeat("x", 10_000) // more than waits to be written
	for what, tc := range map[string]struct {
		w      io.Writer
		header string
		value  string
		says   string
	}{
		"at the header":   {&full{}, long, "", "writing header"},
		"in the middle":   {&full{25_000}, "id", long, "writing row 3 of 9"},
		"at the very end": {&full{}, "id", "short", "flushing after 9 rows"},
	} {
		err := Write(tc.w, []string{tc.header, "value"}, 9, rowsOf(9, tc.value))
		if !errors.Is(err, errFull) || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("PAY-AC34 with no space left %s it says %v, want %q and why", what, err, tc.says)
		}
	}
}
