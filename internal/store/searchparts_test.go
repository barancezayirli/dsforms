package store

import (
	"strings"
	"testing"
	"unicode"
)

// The limit on a search holds only when a part is what SQLite looks up: a
// letter that it takes for a mark would join any number of words into "one".
func TestAPartOfASearchIsAWordOfTheIndex(t *testing.T) { // GRD-AC22
	t.Parallel()
	s := mustNew(t)
	for _, q := range []string{
		"CREATE VIRTUAL TABLE temp.letters USING fts5(data)",
		"CREATE VIRTUAL TABLE temp.words USING fts5vocab(temp, letters, instance)",
	} {
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// A block of letters at a time, each behind an "a": one word, but for what ends it.
	for block := rune(0); block <= unicode.MaxRune; block += 0x400 {
		var b strings.Builder
		for r := block; r < block+0x400; r++ {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("@.-_'", r) {
				b.WriteString("a" + string(r))
			}
		}
		if b.Len() == 0 {
			continue
		}
		var indexed int
		if _, err := s.DB().Exec("DELETE FROM temp.letters"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec("INSERT INTO temp.letters VALUES (?)", b.String()); err != nil {
			t.Fatal(err)
		}
		if err := s.DB().QueryRow("SELECT COUNT(*) FROM temp.words").Scan(&indexed); err != nil {
			t.Fatal(err)
		}
		if parts := len(strings.FieldsFunc(b.String(), endsPart)); parts != indexed {
			t.Errorf("GRD-AC22 U+%04X to U+%04X: %d parts are counted, and SQLite has %d words", block, block+0x3FF, parts, indexed)
		}
	}
}

func TestRepeatsInASearch(t *testing.T) { // GRD-AC22
	t.Parallel()
	for in, want := range map[string]string{
		"2026-12-12":                       `"2026-12-12"`,
		"boxes Boxes a.boxes boxes":        `"boxes" AND "a.boxes"`,
		strings.Repeat("a.", 1000) + "b.c": `"` + strings.Repeat("a.", 50) + `a" AND "b.c"`,
	} {
		if got := ftsQuery(in); got != want {
			t.Errorf("GRD-AC22 ftsQuery(%.40q…) = %q, want %q", in, got, want)
		}
	}
}
