// Package sheet writes the tables that a spreadsheet opens, for a download of a
// page and for the file with everything of an organization.
package sheet

import (
	"encoding/csv"
	"fmt"
	"io"
	"iter"
	"strings"
	"time"
	"unicode/utf8"
)

// Stamp is a moment as every file that is handed out has it.
func Stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// Write writes a header and rows, each name and value as text (csvSafe), and
// reports whether all of it was written. Every CSV the app writes goes through it,
// so callers pass values as they are. total is for the words of an error alone.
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
func Write(w io.Writer, header []string, total int, rows iter.Seq[[]string]) error {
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
