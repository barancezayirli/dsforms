package handler

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"iter"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// writeCSV writes a header and rows, each name and value as text (csvSafe), and
// reports whether the download the client received is complete. Every CSV the
// app writes goes through it, so callers pass values as they are.
//
// csv.Writer buffers, so a write failure surfaces either on a later Write or not
// until Flush — which means the last chunk of a large export can fail after the
// handler has already decided everything went well, and a short file looks like
// a complete one unless the error is asked for.
//
// The response cannot be un-sent — status and part of the body have already
// gone — so the error exists to be logged and correlated, not recovered from.
// Returning it rather than logging inside keeps that decision at the call site,
// which is the only place that knows which export this was.
func writeCSV(w io.Writer, header []string, total int, rows iter.Seq[[]string]) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(csvSafeAll(header)); err != nil {
		return fmt.Errorf("writing header: %w", err)
	}
	written := 0
	for row := range rows {
		written++
		if err := cw.Write(csvSafeAll(row)); err != nil {
			return fmt.Errorf("writing row %d of %d: %w", written, total, err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flushing after %d rows: %w", total, err)
	}
	return nil
}

// A file has a column for each of columnsForFields fields at most. What a record has beyond them
// stands in one last column, otherFields, a line "name: value" for each.
const (
	columnsForFields = 200
	otherFields      = "Other fields"
	// setIn sets in every line of a field there but its first, so that no value can look
	// like another field.
	setIn = "    "
)

var lineBreak = regexp.MustCompile("\r\n|[\n\v\f\r\u0085\u2028\u2029]")

// WriteCSV is writeCSV for what writes a file that is no download, as the file with
// everything of an organization. total is for the words of an error alone.
func WriteCSV(w io.Writer, header []string, total int, rows iter.Seq[[]string]) error {
	return writeCSV(w, header, total, rows)
}

const (
	// As many names are counted, and so many bytes of them, before those that would get no
	// column anyway are forgotten: visitors pick the names.
	namesCounted, bytesOfNames = 5000, 4 << 20
)

// Columns are the columns of a file of records whose fields somebody else named: one for
// every field that any of them has, in the order of their names. Of more than
// columnsForFields the usual names keep a column, then other spellings of them
// (sender.Nearness), then those that most records have, and the last column is otherFields.
// Every record is given to Add, then Header, then each to Row.
type Columns struct {
	has       map[string]int // how many records have each field
	bytes     int            // of the names in has
	most      int            // bytes before the next forgetting
	forgot    bool
	names     []string
	column    map[string]bool
	hasOthers bool
}

// Add counts the fields of a record.
func (c *Columns) Add(data map[string]string) {
	if c.has == nil {
		c.has, c.most = map[string]int{}, bytesOfNames
	}
	for name := range data {
		if c.has[name] == 0 {
			c.bytes += len(name)
		}
		c.has[name]++
	}
	if len(c.has) > namesCounted || c.bytes > c.most {
		c.forget()
	}
}

// first is the names that get a column, in the order of their names.
func (c *Columns) first() []string {
	keys := slices.Sorted(maps.Keys(c.has))
	if len(keys) > columnsForFields {
		// The usual names, then other spellings of them, then those that most have, and of as
		// many the first by their names.
		slices.SortStableFunc(keys, func(x, y string) int {
			return cmp.Or(sender.Nearness(x)-sender.Nearness(y), c.has[y]-c.has[x])
		})
		keys = keys[:columnsForFields]
		slices.Sort(keys)
	}
	return keys
}

// forget keeps the names that would get a column now. Nothing is lost by it: what has no
// column stands in the last one.
func (c *Columns) forget() {
	kept := make(map[string]int, columnsForFields)
	c.bytes = 0
	for _, name := range c.first() {
		kept[name] = c.has[name]
		c.bytes += len(name)
	}
	c.forgot = c.forgot || len(kept) < len(c.has)
	c.has, c.most = kept, max(bytesOfNames, 2*c.bytes)
}

// Header is the first line of the file: fixed, then the columns of the fields.
func (c *Columns) Header(fixed []string) []string {
	c.names = c.first()
	c.hasOthers = c.forgot || len(c.has) > len(c.names)
	c.column = make(map[string]bool, len(c.names))
	for _, name := range c.names {
		c.column[name] = true
	}
	header := append(slices.Clone(fixed), c.names...)
	if c.hasOthers {
		header = append(header, otherFields)
	}
	return header
}

// Row is the line of one record: fixed, then its fields.
func (c *Columns) Row(fixed []string, data map[string]string) []string {
	row := fixed
	for _, k := range c.names {
		row = append(row, data[k])
	}
	if c.hasOthers {
		var rest []string
		for _, name := range slices.Sorted(maps.Keys(data)) {
			if !c.column[name] {
				rest = append(rest, lineBreak.ReplaceAllString(name+": "+data[name], "${0}"+setIn))
			}
		}
		row = append(row, strings.Join(rest, "\n"))
	}
	return row
}

// sendCSV sends records as a download: the fixed columns of each, then one for
// every field that any of them has, as Columns says. line says what one record has in the fixed columns, and its fields. Each
// row is made as it is written, so that what is held does not grow with the columns
// times the records. A download that is cut short is said as writeCSV says it.
func sendCSV[T any](w http.ResponseWriter, file string, fixed []string, records []T, line func(T) ([]string, map[string]string)) error {
	var columns Columns
	for _, record := range records {
		_, data := line(record)
		columns.Add(data)
	}
	header := columns.Header(fixed)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, file))
	return writeCSV(w, header, len(records), func(yield func([]string) bool) {
		for _, record := range records {
			if !yield(columns.Row(line(record))) {
				return
			}
		}
	})
}

// csvSafeAll returns a copy of one line with every field written as text.
func csvSafeAll(line []string) []string {
	safe := make([]string, len(line))
	for i, s := range line {
		safe[i] = csvSafe(s)
	}
	return safe
}

// csvSafe writes as text whatever a spreadsheet could read as a formula, by
// putting a single quote in front of it. Nothing else changes.
//
// A formula starts with = + - @ or a full-width form of one. It is quoted
// wherever a cell could begin, past spaces and double quotes: at the start of a
// value, and after a semicolon, a tab or a line break inside one, since a
// spreadsheet may split there. Only "-)" inside a value stays. A value that
// begins with a tab or a carriage return is quoted as a whole too.
func csvSafe(s string) string {
	var out strings.Builder
	if strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") {
		out.WriteByte('\'')
	}
	atValueStart, atCellStart := true, true
	for i, r := range s {
		switch r {
		case ' ', '"':
		case '\t', '\r', '\n':
			atCellStart = true
		case ';':
			atValueStart, atCellStart = false, true
		default:
			smiley := !atValueStart && (r == '-' || r == '－') && strings.HasPrefix(s[i+utf8.RuneLen(r):], ")")
			if atCellStart && !smiley && strings.ContainsRune("=+-@＝＋－＠", r) {
				out.WriteByte('\'')
			}
			atValueStart, atCellStart = false, false
		}
		_, size := utf8.DecodeRuneInString(s[i:]) // an invalid byte is copied as it is
		out.WriteString(s[i : i+size])
	}
	return out.String()
}
