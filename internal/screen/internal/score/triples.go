package score

import (
	_ "embed"
	"unicode"
)

// The table behind the check for random letters: for every two letters of a
// word, or its start and one letter, how likely each next letter, or the end of
// the word, is in ordinary text of 29 languages taken together. Its sources and
// their licences are in triples.txt; maketable makes it again from them.
//
// One entry is 4 bits, two to a byte, the first in the high half. An entry is a
// level: the natural logarithm of how many times as likely the letter is as one
// drawn from 27 at random, in steps of TripleStep from TripleLowest.

// A run that fails leaves the table as it was.
//
//go:generate sh -c "go run ./maketable > triples.new && mv triples.new triples.bin"

//go:embed triples.bin
var triples string

const (
	wordStart = 0  // the first letter of a triple, before a word's first
	wordEnd   = 26 // the third, after its last

	// TripleEntries is how many entries the table has: a letter or the start, a
	// letter, then a letter or the end.
	TripleEntries = 27 * 26 * 27
	// TripleBytes is the size of the table.
	TripleBytes = (TripleEntries + 1) / 2

	TripleLowest = -6.5
	TripleStep   = 0.6
	TripleLevels = 16
)

// TripleIndex is where the table holds a triple. a is 0 for the start of a word
// and 1 to 26 for a to z, b is 0 to 25 for a to z, and c is 0 to 25 for a to z
// and 26 for the end of a word.
func TripleIndex(a, b, c int) int {
	return (a*26+b)*27 + c
}

func tripleValue(a, b, c int) float64 {
	i := TripleIndex(a, b, c)
	level := triples[i/2] >> 4
	if i%2 == 1 {
		level = triples[i/2] & 0xf
	}
	return TripleLowest + TripleStep*float64(level)
}

// letterScore adds up the table's values over a word of the letters a to z: the
// higher, the more it is put together as words are.
func letterScore(word []byte) float64 {
	if len(word) == 0 {
		return 0
	}
	sum := 0.0
	a := wordStart
	for i := range word {
		c := wordEnd
		if i+1 < len(word) {
			c = int(word[i+1] - 'a')
		}
		sum += tripleValue(a, int(word[i]-'a'), c)
		a = int(word[i]-'a') + 1
	}
	return sum
}

// plainLetters is what a letter is read as when it is not one of a to z.
var plainLetters = buildPlainLetters()

func buildPlainLetters() map[rune]string {
	plain := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th", 'ø': "o", 'đ': "d", 'ð': "d", 'ł': "l", 'ı': "i"}
	for base, marked := range map[string]string{
		"a": "áàâäãåāăąạảấầẩẫậắằẳẵặ", "c": "çćĉċč", "d": "ď", "e": "éèêëēĕėęěẹẻẽếềểễệ", "g": "ĝğġģ", "h": "ĥħ",
		"i": "íìîïĩīĭįịỉ", "j": "ĵ", "k": "ķ", "l": "ĺļľŀ", "n": "ñńņň", "o": "óòôöõōŏőơọỏốồổỗộớờởỡợ", "r": "ŕŗř",
		"s": "śŝşšș", "t": "ţťŧț", "u": "úùûüũūŭůűųưụủứừửữự", "w": "ŵẁẃẅ", "y": "ýÿŷȳỳỷỹỵ", "z": "źżž",
	} {
		for _, r := range marked {
			plain[r] = base
		}
	}
	return plain
}

// AppendLetters appends to word what the table reads r as: r in small letters
// without its accent. A letter the table has no place for adds nothing.
func AppendLetters(word []byte, r rune) []byte {
	r = unicode.ToLower(r)
	if r >= 'a' && r <= 'z' {
		return append(word, byte(r))
	}
	return append(word, plainLetters[r]...)
}
