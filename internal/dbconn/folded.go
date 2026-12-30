package dbconn

// SQLite's lower() knows A to Z alone. folded() is for what is compared without capitals in any alphabet.

import (
	"database/sql/driver"
	"strings"
	"unicode"

	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("folded", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, ok := args[0].(string)
		if !ok {
			return args[0], nil
		}
		return Folded(text), nil
	})
}

// Folded is text in the one spelling that all its capitals and small letters have: of each letter and those
// that are it in another case (unicode.SimpleFold) the smallest, so that the two small sigmas are one.
func Folded(text string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
			least = min(least, other)
		}
		return least
	}, text)
}
