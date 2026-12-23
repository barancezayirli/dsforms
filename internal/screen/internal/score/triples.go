package score

import (
	_ "embed"
	"unicode"
)

// The table behind the check for random letters: for every two letters of a
// word, or its start and one letter, how likely each next letter, or the end of
// the word, is in ordinary text of many languages written in Latin letters,
// taken together. Its sources and their licences are in triples.txt; maketable
// makes it again from them.
//
// One entry is a byte, a level: the natural logarithm of how many times as
// likely the letter is as one drawn from 27 at random, in steps of TripleStep
// from TripleLowest.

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
	TripleBytes = TripleEntries

	TripleLowest = -7.0
	TripleStep   = 0.04
	TripleLevels = 256
)

// TripleIndex is where the table holds a triple. a is 0 for the start of a word
// and 1 to 26 for a to z, b is 0 to 25 for a to z, and c is 0 to 25 for a to z
// and 26 for the end of a word.
func TripleIndex(a, b, c int) int {
	return (a*26+b)*27 + c
}

func tripleValue(a, b, c int) float64 {
	return TripleLowest + TripleStep*float64(triples[TripleIndex(a, b, c)])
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
	plain := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th", 'ĳ': "ij"}
	for base, marked := range map[string]string{
		"a": "áàâäãåāăąạảấầẩẫậắằẳẵặǎᴀ", "b": "ɓʙ", "c": "çćĉċčᴄ", "d": "ďđðɗḍḏᴅ", "e": "éèêëēĕėęěẹẻẽếềểễệəɛǝᴇ", "f": "ꜰ",
		"g": "ĝğġģḡɢ", "h": "ĥħḥḫʜ", "i": "íìîïĩīĭįịỉıǐɪ", "j": "ĵᴊ", "k": "ķƙĸᴋ", "l": "ĺļľŀłḷʟ", "m": "ḿṃᴍ",
		"n": "ñńņňŋṅǹṇɴ", "o": "óòôöõōŏőơọỏốồổỗộớờởỡợøɔǒᴏ", "p": "ᴘ", "q": "ꞯ", "r": "ŕŗřṛʀ", "s": "śŝşšșṣꜱ",
		"t": "ţťŧțṭṯᴛ",
		"u": "úùûüũūŭůűųưụủứừửữựǔǖǘǚǜᴜ", "v": "ᴠ", "w": "ŵẁẃẅᴡ", "y": "ýÿŷȳỳỷỹỵƴʏ", "z": "źżžẓᴢ",
	} {
		for _, r := range marked {
			plain[r] = base
		}
	}
	return plain
}

// IsPassedOver reports whether r stands between letters without ending a word:
// an accent or another mark written by itself, or a sign that does not show,
// such as a zero width space or a soft hyphen.
func IsPassedOver(r rune) bool {
	return unicode.Is(unicode.M, r) || unicode.Is(unicode.Cf, r)
}

// AppendLetters appends to word what the table reads r as: r in small letters
// without its accent, a fullwidth letter as the narrow one. A letter the table
// has no place for adds nothing.
func AppendLetters(word []byte, r rune) []byte {
	r = unicode.ToLower(r)
	if r >= 'ａ' && r <= 'ｚ' {
		r -= 'ａ' - 'a'
	}
	if r >= 'a' && r <= 'z' {
		return append(word, byte(r))
	}
	return append(word, plainLetters[r]...)
}
