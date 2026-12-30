package sender

import (
	"regexp"
	"strings"
	"unicode"
)

// How many digits in a row are read as a phone number: by themselves, and behind a plus.
const (
	phoneDigits = 7
	plusDigits  = 5
)

// pluses are the shapes of a plus.
const pluses = "+\u207a\u208a\ufb29\ufe62\u2795"

// longMarks are letters of Japanese that phones and mail programs read as dashes.
const longMarks = "\u30fc\uff70"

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

// partsNumbers says that r stands between two numbers and not within one. A comma, a semicolon, a
// quote, an apostrophe and "&" do, so that amounts and lists can be written: no phone and no mail
// program joins digits across them. Any other sign is taken to stand within one.
func partsNumbers(r rune) bool {
	return !strings.ContainsRune(longMarks, r) && unicode.In(r, unicode.L, unicode.Sc, unicode.Pi, unicode.Pf) || strings.ContainsRune(",;!?%&\"'\u060c\u061b\u061f\u3001", r)
}

// HoldsPhone says whether a text has seven digits or more, of any script, with nothing but blanks
// and signs between them. Dates and times by themselves are none; with any other digit beside
// them they count as the rest does. Behind a plus, with no more than blanks and brackets
// before the first digit, five of any kind are enough. Long numbers of another meaning are taken for one too.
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
	const noPlus = -1
	behind := noPlus // how many digits stand behind a plus
	for i, r := range text {
		switch {
		case strings.ContainsRune(pluses, r):
			behind = max(behind, 0)
			continue
		case r == ofWhen:
			when++
		case unicode.IsNumber(r) || strings.ContainsRune(hanDigits, r):
			others++
		case partsNumbers(r) || r == ':' && i+1 < len(text) && unicode.IsSpace(text[i+1]):
			when, others, behind = 0, 0, noPlus
			continue
		default:
			if behind == 0 && !unicode.IsSpace(r) && !unicode.In(r, unicode.Ps, unicode.Pe) {
				behind = noPlus
			}
			continue
		}
		if behind != noPlus {
			behind++
		}
		if behind >= plusDigits || others > 0 && when+others >= phoneDigits {
			return true
		}
	}
	return false
}
