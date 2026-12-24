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

// sendCSV sends records as a download: the fixed columns of each, then one for
// every field that any of them has, in the order of their names. Of more than
// columnsForFields the usual names (sender.Usual) keep a column, then those that most
// records have, and the last column is otherFields. line says what one record has in the fixed columns, and its fields. Each
// row is made as it is written, so that what is held does not grow with the columns
// times the records. A download that is cut short is said as writeCSV says it.
func sendCSV[T any](w http.ResponseWriter, file string, fixed []string, records []T, line func(T) ([]string, map[string]string)) error {
	has := map[string]int{} // how many records have each field
	for _, record := range records {
		_, data := line(record)
		for name := range data {
			has[name]++
		}
	}
	keys := slices.Sorted(maps.Keys(has))
	beyond := len(keys) > columnsForFields
	if beyond {
		// The usual names, then those that most have, and of as many the first by their names.
		usual := func(name string) int {
			if sender.Usual(name) {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(keys, func(x, y string) int { return cmp.Or(usual(x)-usual(y), has[y]-has[x]) })
		keys = keys[:columnsForFields]
		slices.Sort(keys)
	}
	column := make(map[string]bool, len(keys))
	for _, k := range keys {
		column[k] = true
	}
	header := append(slices.Clone(fixed), keys...)
	if beyond {
		header = append(header, otherFields)
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, file))
	return writeCSV(w, header, len(records), func(yield func([]string) bool) {
		for _, record := range records {
			row, data := line(record)
			for _, k := range keys {
				row = append(row, data[k])
			}
			if beyond {
				var rest []string
				for _, name := range slices.Sorted(maps.Keys(data)) {
					if !column[name] {
						rest = append(rest, lineBreak.ReplaceAllString(name+": "+data[name], "${0}"+setIn))
					}
				}
				row = append(row, strings.Join(rest, "\n"))
			}
			if !yield(row) {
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
