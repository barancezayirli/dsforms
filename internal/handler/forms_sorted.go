package handler

import (
	"slices"
	"strconv"
	"strings"
)

// A list that is put in order ("lines lines-sorted", static/sorted.js): each row has a key of its own,
// which is sent with it, and its buttons send what is to be done as "do": add, up-<key>,
// down-<key> or remove-<key>. That is all a person needs who has no script.

// pressSorted does what a button asks to the rows. It returns them, which button was
// pressed ("add", "up", "down", "remove", or "" for what asks nothing) and the key of the
// row that it is about, the new one for "add". blank is a new row under its key.
func pressSorted[T any](rows []T, do string, key func(T) string, blank func(string) T) (out []T, pressed, at string) {
	if do == "add" {
		n := len(rows) + 1
		for slices.ContainsFunc(rows, func(row T) bool { return key(row) == strconv.Itoa(n) }) {
			n++
		}
		at = strconv.Itoa(n)
		return append(rows, blank(at)), do, at
	}
	pressed, at, _ = strings.Cut(do, "-")
	i := slices.IndexFunc(rows, func(row T) bool { return key(row) == at })
	if i < 0 {
		return rows, "", ""
	}
	switch pressed {
	case "up":
		if i > 0 {
			rows[i-1], rows[i] = rows[i], rows[i-1]
		}
	case "down":
		if i < len(rows)-1 {
			rows[i+1], rows[i] = rows[i], rows[i+1]
		}
	case "remove":
		rows = slices.Delete(rows, i, i+1)
	default:
		return rows, "", ""
	}
	return rows, pressed, at
}
