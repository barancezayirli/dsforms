package sender

import (
	"regexp"
	"strings"
	"unicode"
)

// phoneDigits is how many digits in a row are read as a phone number.
const phoneDigits = 7

// hanDigits are the digits of Japanese and Chinese that are written as letters.
const hanDigits = "零一二三四五六七八九"

const (
	day    = `(?:0?[1-9]|[12]\d|3[01])` // or a month, in either order
	year   = `(?:19|20)\d\d`
	dashes = `[-./\x{2010}-\x{2014}]`
)

// whenItIs is a date with its whole year, one year to another, or a time.
var whenItIs = regexp.MustCompile(`\b(?:` + day + dashes + ` ?` + day + dashes + ` ?` + year + `|` + year + dashes + day + dashes + day +
	`|` + year + ` ?` + dashes + ` ?` + year + `|(?:[01]?\d|2[0-3]):[0-5]\d)\b`)

// ofWhen stands for a digit of those.
const ofWhen = '\x00'

// partsNumbers says that r stands between two numbers and not within one.
func partsNumbers(r rune) bool {
	return unicode.In(r, unicode.L, unicode.Sc, unicode.Pi, unicode.Pf) || strings.ContainsRune(",;!?%&\"'\u060c\u061b\u061f\u3001", r)
}

// HoldsPhone says whether a text has seven digits or more, of any script, with nothing but blanks
// and signs between them. Dates and times by themselves are none; with any other digit beside
// them they count as the rest does. Long numbers of another meaning are taken for one too.
func HoldsPhone(s string) bool {
	text := []rune(whenItIs.ReplaceAllStringFunc(plain(s), func(when string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return ofWhen
			}
			return r
		}, when)
	}))
	when, others := 0, 0
	for i, r := range text {
		switch {
		case r == ofWhen:
			when++
		case unicode.IsNumber(r) || strings.ContainsRune(hanDigits, r):
			others++
		case partsNumbers(r) || r == ':' && i+1 < len(text) && unicode.IsSpace(text[i+1]):
			when, others = 0, 0
		}
		if others > 0 && when+others >= phoneDigits {
			return true
		}
	}
	return false
}
