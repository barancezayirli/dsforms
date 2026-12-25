package takeout

// How macOS and Windows compare the names of files. macOS takes a letter with an accent for one,
// whether it is one sign or two, a Korean syllable for its parts, and "ß" for "SS"; Windows asks
// only for capitals, which this covers.

import (
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// folds.txt has each sign that is not compared as its small letter, with what it is compared as:
// its canonical parts, case folded in full. It is made of the Unicode data of Python:
//
//	nfd = lambda s: unicodedata.normalize("NFD", s)
//	for every code point c, but the syllables of Korean: to = nfd(nfd(c).casefold())
//	where to != c.lower() or len(to) > 1: one line of the numbers in hex, c first
//
//go:embed folds.txt
var folded string

var folds = sync.OnceValue(func() map[rune]string {
	out := map[rune]string{}
	for line := range strings.Lines(folded) {
		var signs []rune
		for _, hex := range strings.Fields(line) {
			n, _ := strconv.ParseInt(hex, 16, 32) // TestTheTableOfFoldsReads
			signs = append(signs, rune(n))
		}
		out[signs[0]] = string(signs[1:])
	}
	return out
})

// The syllables of Korean are made of their parts by counting (Unicode, section 3.12).
const (
	syllables, leads, vowels, tails = 0xAC00, 0x1100, 0x1161, 0x11A7
	nVowels, nTails, nSyllables     = 21, 28, 19 * nVowels * nTails
)

// asCompared is name as the file systems compare it: two that give the same are one file.
func asCompared(name string) string {
	var out []rune
	for _, r := range name {
		if n := r - syllables; n >= 0 && n < nSyllables {
			out = append(out, leads+n/(nVowels*nTails), vowels+n%(nVowels*nTails)/nTails)
			if n%nTails != 0 {
				out = append(out, tails+n%nTails)
			}
		} else if to, ok := folds()[r]; ok {
			out = append(out, []rune(to)...)
		} else {
			out = append(out, unicode.ToLower(r))
		}
	}
	// The marks of one letter are one whatever order they were typed in. Sorting all of them takes
	// a few for one that are two, which costs a number in a name and no file.
	for from, to := 0, 0; from < len(out); from = to + 1 {
		for to = from; to < len(out) && unicode.Is(unicode.Mn, out[to]); to++ {
		}
		slices.Sort(out[from:to])
	}
	return string(out)
}
