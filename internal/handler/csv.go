package handler

import (
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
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
func writeCSV(w io.Writer, header []string, rows [][]string) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(csvSafeAll(header)); err != nil {
		return fmt.Errorf("writing header: %w", err)
	}
	for i, row := range rows {
		if err := cw.Write(csvSafeAll(row)); err != nil {
			return fmt.Errorf("writing row %d of %d: %w", i+1, len(rows), err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flushing after %d rows: %w", len(rows), err)
	}
	return nil
}

// sendCSV sends records as a download: the fixed columns of each, then one for
// every field that any of them has, in the order of their names. line says what
// one record has in the fixed columns, and its fields. A download that is cut
// short is said as writeCSV says it.
func sendCSV[T any](w http.ResponseWriter, file string, fixed []string, records []T, line func(T) ([]string, map[string]string)) error {
	names := map[string]bool{}
	for _, record := range records {
		_, data := line(record)
		for name := range data {
			names[name] = true
		}
	}
	keys := slices.Sorted(maps.Keys(names))

	rows := make([][]string, 0, len(records))
	for _, record := range records {
		row, data := line(record)
		for _, k := range keys {
			row = append(row, data[k])
		}
		rows = append(rows, row)
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, file))
	return writeCSV(w, append(fixed, keys...), rows)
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
