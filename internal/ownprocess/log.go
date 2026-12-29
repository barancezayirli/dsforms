package ownprocess

import (
	"bytes"
	"log"
	"regexp"
	"strings"
	"sync"
	"testing"
	"unicode"
)

// The program's log is one for the whole process: a test that reads it is not run
// beside others.

// Said is what was logged. It may be read while something still writes to it.
type Said struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (s *Said) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *Said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// Reset forgets what was said until now.
func (s *Said) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text.Reset()
}

// LogOf is what the program's log says from now on, until the test ends.
func LogOf(t testing.TB) *Said {
	said := &Said{}
	before := log.Writer()
	log.SetOutput(said)
	t.Cleanup(func() { log.SetOutput(before) })
	return said
}

// Logged is what the program's log says while do runs.
func Logged(do func()) string {
	said := &Said{}
	before := log.Writer()
	defer log.SetOutput(before)
	log.SetOutput(said)
	do()
	return said.String()
}

const (
	aUUID = `[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`
	inHex = `(?:[a-z]+_)?[0-9a-f]{32,}`
)

var (
	onlyDigits = regexp.MustCompile(`^\d+$`)
	inARow     = regexp.MustCompile(aUUID + `|` + inHex + `|[A-Za-z0-9_-]+`)
	// The last is a key of rand.Text. In base64 are 16 or 32 bytes.
	random   = regexp.MustCompile(`^(?:` + aUUID + `|(?:[a-z]+_)?(?:[0-9a-f]{32}|[0-9a-f]{64})|[A-Z2-7]{26})$`)
	noLetter = regexp.MustCompile(`^(?:[a-z]+_)?\d+$`)
	inBase64 = regexp.MustCompile(`^(?:[A-Za-z0-9_-]{22}|[A-Za-z0-9_-]{43})$`)
)

// Says is whether a log says a word. A number is looked for outside the ids and the random keys:
// one of those has any four digits in it now and then. Every other word is looked for everywhere.
func Says(text, word string) bool {
	if onlyDigits.MatchString(word) {
		apart := regexp.MustCompile(`(?:^|[_-])` + word + `(?:[_-]|$)`)
		text = inARow.ReplaceAllStringFunc(text, func(signs string) string {
			// The number of a card is digits alone, also with a word before it, words in a row are small
			// letters, or have the number between two marks, and what is stuck to a key makes it longer: all of these stay.
			small, big := strings.ContainsFunc(signs, unicode.IsLower), strings.ContainsFunc(signs, unicode.IsUpper)
			if random.MatchString(signs) && (small || big) && !noLetter.MatchString(signs) || inBase64.MatchString(signs) && small && big && !apart.MatchString(signs) {
				return "(id)"
			}
			return signs
		})
	}
	return strings.Contains(text, word)
}
