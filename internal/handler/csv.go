package handler

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"unicode"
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
// A formula starts with = + - @ or a full-width form of one. It is quoted at the
// start of a value, after any white space, and also inside a value after a
// semicolon, a tab or a line break: a spreadsheet set to split on semicolons
// begins a new cell there. Inside a value a dash that cannot start a calculation
// stays (plainDash). A value that begins with a tab or a carriage return is
// quoted as a whole too.
func csvSafe(s string) string {
	var out strings.Builder
	if strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\r") {
		out.WriteByte('\'')
	}
	atValueStart := true // nothing but white space so far
	atPartStart := true  // nothing but spaces since a cell could have begun
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
		case '\t', '\r', '\n':
			atPartStart = true
		case ';':
			atValueStart, atPartStart = false, true
		default:
			if atPartStart && needsQuote(s[i:], atValueStart) {
				out.WriteByte('\'')
			}
			atValueStart, atPartStart = false, false
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

// needsQuote reports whether text has to be quoted where a cell could begin.
func needsQuote(text string, atValueStart bool) bool {
	first, size := utf8.DecodeRuneInString(text)
	switch first {
	case '=', '+', '@', '＝', '＋', '＠':
		return true
	case '-', '－':
		return atValueStart || !plainDash(text[size:])
	}
	return false
}

// plainDash reports whether what follows a dash rules out a calculation: the end
// of the part or a space, also after more dashes, or one bracket of a smiley
// followed by the end, a space or punctuation.
func plainDash(rest string) bool {
	ends := func(s string) bool { return s == "" || strings.IndexByte(" ;\t\r\n", s[0]) >= 0 }
	if ends(strings.TrimLeft(rest, "-－")) {
		return true
	}
	if after, ok := strings.CutPrefix(rest, ")"); ok {
		next, _ := utf8.DecodeRuneInString(after)
		return ends(after) || unicode.IsPunct(next)
	}
	after, ok := strings.CutPrefix(rest, "(")
	if !ok {
		return false
	}
	if decimals, dot := strings.CutPrefix(after, "."); dot {
		return decimals == "" || decimals[0] < '0' || decimals[0] > '9'
	}
	return ends(after) || strings.IndexByte(",!?:)", after[0]) >= 0
}
