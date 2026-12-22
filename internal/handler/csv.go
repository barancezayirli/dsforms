package handler

import (
	"encoding/csv"
	"fmt"
	"io"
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

// csvSafe writes a value that begins with a spreadsheet formula character as
// text, by putting a single quote in front of it.
func csvSafe(s string) string {
	if len(s) > 0 {
		switch s[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + s
		}
	}
	return s
}
