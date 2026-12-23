package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// TestSlow_ALongSearchIsAnsweredAsFastAsAShortOne compares searches of the same
// messages, one after the other, so that a busy computer slows all of them: a
// long one, a short one of the same kind, and one as long without a word in it,
// which is what it takes to read so much. The app and the MCP tool ask here
// alike.
func TestSlow_ALongSearchIsAnsweredAsFastAsAShortOne(t *testing.T) { // GRD-AC22
	s, err := New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 3000)
		INSERT INTO submissions (id, form_id, data) SELECT 'm' || n, 'f1', '{"message":"about the boxes, the boxes and more boxes"}' FROM i`); err != nil {
		t.Fatal(err)
	}
	took := func(query string) time.Duration {
		from := time.Now()
		if _, err := s.SearchSubmissions(query, access.AllForms(), 51); err != nil {
			t.Errorf("GRD-AC22 %.40q…: %v", query, err)
		}
		return time.Since(from)
	}
	different := func(joiner string, size int) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, "word%d%s", i, joiner)
		}
		return b.String()
	}
	same := func(word, joiner string, size int) string {
		return strings.Repeat(word+joiner, size/len(word+joiner))
	}
	for what, long := range map[string]func(size int) string{
		"one word, with dots":            func(n int) string { return same("boxes", ".", n) },
		"one word, with hyphens":         func(n int) string { return same("boxes", "-", n) },
		"one word, with at signs":        func(n int) string { return same("boxes", "@", n) },
		"one word, with apostrophes":     func(n int) string { return same("boxes", "'", n) },
		"one word, with blanks":          func(n int) string { return same("boxes", " ", n) },
		"two words, joined and not":      func(n int) string { return same("boxes.the", " ", n) },
		"different words, with dots":     func(n int) string { return "boxes." + different(".", n) },
		"different words, with blanks":   func(n int) string { return "boxes " + different(" ", n) },
		"one word of one letter":         func(n int) string { return strings.Repeat("a", n) },
		"nothing but dots, and one word": func(n int) string { return strings.Repeat(". ", n/2) + "boxes" },
	} {
		// A long one first, then 1 MB: a slow one is told before it takes minutes.
		for _, size := range []int{4 << 10, 1 << 20} {
			query, wordless := long(size), strings.Repeat(". ", size/2)
			brief, read, whole := time.Hour, time.Hour, time.Hour
			for range 5 {
				brief, read, whole = min(brief, took(long(300))), min(read, took(wordless)), min(whole, took(query))
				if whole <= 4*(brief+read) {
					break
				}
			}
			if whole > 4*(brief+read) {
				t.Errorf("GRD-AC22 %s, %d KB: %v, a short one %v, and to read as much %v", what, size>>10, whole, brief, read)
				break
			}
			t.Logf("%s, %d KB: %v, a short one %v, and to read as much %v", what, size>>10, whole, brief, read)
		}
	}
}
