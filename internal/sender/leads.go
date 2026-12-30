package sender

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// What in a text an email program or a browser makes a link of, and what of it nobody sees.
// HoldsAddress is asked of a name that a stranger typed, HoldsAnyAddress of a text that no
// person has read before others do, and HoldsLink of a postal address that stands in an email.

const (
	nonJoiner = '\u200c'
	joiner    = '\u200d'
	selector  = '\ufe0f' // makes a picture of a sign
	blackFlag = '\U0001F3F4'
	// The selectors of the shapes of a letter, from the seventeenth on.
	firstShape, lastShape = '\U000E0100', '\U000E01EF'
)

// flagLetter says that r is one of the letters of a flag, such as England's.
func flagLetter(r rune) bool { return r >= 0xE0020 && r <= 0xE007F }

// Visible is a text without what nobody sees. What is part of a word or of a
// picture that is seen stays: the joiners between letters or emoji, the selector
// behind a sign, the selector of a shape behind a Han letter, and the letters of a flag.
func Visible(text string) string {
	in := []rune(text)
	// next[i] is the first character from i on that is seen by itself.
	next := make([]rune, len(in)+1)
	for i := len(in) - 1; i >= 0; i-- {
		if next[i] = next[i+1]; !Unseen(in[i]) {
			next[i] = in[i]
		}
	}
	joins := func(r rune) bool { return unicode.In(r, unicode.L, unicode.M, unicode.S) }
	var out strings.Builder
	var last rune // the last character that is seen by itself
	flag := false // in the letters of a flag
	for i, r := range in {
		flag = flagLetter(r) && (flag || i > 0 && in[i-1] == blackFlag)
		switch {
		case !Unseen(r):
			last = r
		case r == joiner || r == nonJoiner:
			if !joins(last) || !joins(next[i]) {
				continue
			}
		case r >= firstShape && r <= lastShape:
			// Which shape of a Han letter it is, as names of places are written.
			if i == 0 || !unicode.Is(unicode.Han, in[i-1]) {
				continue
			}
		case r == selector:
			keycap := strings.ContainsRune("0123456789#*", last) && next[i] == '\u20e3'
			if !keycap && !unicode.IsSymbol(last) && !strings.ContainsRune("‼⁉〰〽", last) {
				continue
			}
		case !flag:
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

var www = regexp.MustCompile(`(?i)www[` + Dots + `]`)

// HoldsAddress says whether a text holds something that leads somewhere: an
// address with a scheme or an "@", one with "www.", or a dot with a lower-case
// letter or a digit behind it and a word before it.
func HoldsAddress(s string) bool {
	r := slices.DeleteFunc([]rune(s), Hidden)
	seen := string(r)
	if strings.Contains(seen, "://") || strings.Contains(seen, "@") || www.MatchString(seen) {
		return true
	}
	inWord := func(c rune) bool { return unicode.In(c, unicode.L, unicode.M, unicode.Nd) || c == '-' || c == '_' }
	for i := 1; i+1 < len(r); i++ {
		if strings.ContainsRune(Dots, r[i]) && inWord(r[i-1]) && (unicode.IsLower(r[i+1]) || unicode.IsDigit(r[i+1])) {
			return true
		}
	}
	return false
}

// otherDots are full stops of other writings, which some readers take for a dot of an address.
const otherDots = "\u0589\u06d4\u0701\u0702\u2e3c\ua4f8\ua60e"

// closingMarks end a word or a sentence, and are no part of an address that stands before them
// or behind.
const closingMarks = ",.!?:;)"

// Closes says that r is such a mark, or a quote.
func Closes(r rune) bool {
	return strings.ContainsRune(closingMarks+Dots+otherDots+`"'`, r) || unicode.In(r, unicode.Pi, unicode.Pf) || r == '\u201a' || r == '\u201e'
}

// plain is a text as it is looked through: without what nobody sees, and with the wide and other
// shapes of the signs of an address as those of a computer.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case Hidden(r) && !unicode.IsSpace(r):
			return -1
		case r >= '\uff01' && r <= '\uff5e':
			return r - 0xfee0
		case strings.ContainsRune("\u2044\u2215\\", r):
			return '/'
		case r == '\ufe55' || r == '\ufe13' || r == '\u2236':
			return ':'
		case r == '\ufe6b':
			return '@'
		}
		return r
	}, s)
}

// HoldsAnyAddress says whether anything in a text could be taken for an address or a link,
// whatever its script or its ending. It refuses more than HoldsAddress, and honest texts with it:
// no list of endings or schemes would hold.
func HoldsAnyAddress(s string) bool {
	text := plain(s)
	if low := strings.ToLower(text); strings.Contains(low, "//") || strings.Contains(low, "www") {
		return true
	}
	r := []rune(text)
	sign := func(c rune) bool { return !unicode.IsSpace(c) && !Closes(c) }
	for i := 1; i+1 < len(r); i++ {
		switch {
		case r[i] == '@':
			if !unicode.IsSpace(r[i-1]) && !unicode.IsSpace(r[i+1]) {
				return true
			}
		case r[i] == ':':
			if !unicode.IsSpace(r[i+1]) && endsAScheme(r[:i]) {
				return true
			}
		case strings.ContainsRune(Dots+otherDots, r[i]):
			if sign(r[i-1]) && sign(r[i+1]) && !endsASentence(r, i) && (!unicode.IsDigit(r[i-1]) || !unicode.IsDigit(r[i+1]) || fourNumbers(r, i)) {
				return true
			}
		}
	}
	return false
}

// HoldsLink is HoldsAnyAddress for a text in which dots cut words short, such as a postal
// address: "P.O. Box", "S.p.A.", "Musterstr.5" and "No:5" are no address there. A dot is let
// pass where what follows it can't be the ending of one: a single letter, or a number after a
// word; a colon where a number follows it. "P.O.Box" stays refused, since ".box" is an ending.
func HoldsLink(s string) bool {
	r := []rune(plain(s))
	var apart strings.Builder
	for i, c := range r {
		apart.WriteRune(c)
		number := c == ':' && i+1 < len(r) && unicode.IsDigit(r[i+1])
		if number || i > 0 && strings.ContainsRune(Dots+otherDots, c) && cutsShort(r, i) {
			apart.WriteByte(' ')
		}
	}
	return HoldsAnyAddress(apart.String())
}

// cutsShort says that no ending of an address follows the dot at at, which is not the first of r.
func cutsShort(r []rune, at int) bool {
	next := at + 1
	if next == len(r) {
		return false
	}
	if unicode.IsDigit(r[next]) {
		// Between two numbers it may be one of the address of a server.
		return !unicode.IsDigit(r[at-1])
	}
	if !unicode.IsLetter(r[next]) {
		return false
	}
	for next++; next < len(r) && unicode.IsMark(r[next]); {
		next++
	}
	return next == len(r) || !unicode.IsLetter(r[next]) && !unicode.IsDigit(r[next])
}

// longestEnding is how many letters of Japanese or Chinese an ending of an address has at most.
const longestEnding = 10

// endsASentence says that the dot at at is a full stop of Japanese or Chinese between two
// sentences: it stands between letters of those, and more of them follow, up to a blank, a mark
// or the end, than an ending of an address has. A "/" or a ":" behind them says an address.
func endsASentence(r []rune, at int) bool {
	eastAsian := func(c rune) bool {
		return unicode.In(c, unicode.Han, unicode.Hiragana, unicode.Katakana) || strings.ContainsRune("\u30fc\uff70\uff9e\uff9f", c)
	}
	if r[at] != '\u3002' && r[at] != '\uff61' || !eastAsian(r[at-1]) {
		return false
	}
	end := at + 1
	for end < len(r) && eastAsian(r[end]) {
		end++
	}
	if end-at-1 <= longestEnding {
		return false
	}
	return end == len(r) || unicode.IsSpace(r[end]) || unicode.IsPunct(r[end]) && r[end] != '/' && r[end] != ':'
}

// endsAScheme says that text ends with a word that has a letter, as "sms" before its colon.
func endsAScheme(text []rune) bool {
	for i := len(text) - 1; i >= 0; i-- {
		switch c := text[i]; {
		case unicode.IsLetter(c):
			return true
		case !unicode.IsDigit(c) && !unicode.IsMark(c) && !strings.ContainsRune("+-.", c):
			return false
		}
	}
	return false
}

// fourNumbers says that the dot at at stands among four groups of digits or more, as in the
// address of a server: 3.5 and 1.000.000 have fewer.
func fourNumbers(r []rune, at int) bool {
	dot := func(i int) bool { return strings.ContainsRune(Dots+otherDots, r[i]) }
	digit := func(i int) bool { return i >= 0 && i < len(r) && unicode.IsDigit(r[i]) }
	groups := 2
	for _, step := range []int{-1, 1} {
		i := at + step
		for groups < 4 {
			for digit(i) {
				i += step
			}
			if i < 0 || i >= len(r) || !dot(i) || !digit(i+step) {
				break
			}
			i += step
			groups++
		}
	}
	return groups >= 4
}
