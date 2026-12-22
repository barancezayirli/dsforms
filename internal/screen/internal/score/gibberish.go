// This file is the check for random letters, which Detail folds into the score.
// It is a pure predicate: a token in, yes or no out.
package score

import (
	"strings"
	"unicode"
)

// gibberishMinLetters is the fewest letters the check judges. Short words and
// abbreviations (LLC, IBM, NASA) cannot be told from noise, so they are left
// alone. Letters are counted, not bytes: "Şükrü" is 5 letters in 8 bytes.
const gibberishMinLetters = 6

// A word is random letters when what the table of triples.go gives it, less
// gibberishPerLetter for each letter, falls under gibberishLimit. A word with
// capitals inside is also read as its pieces (Java, Script), and the better of
// the two readings counts; each capital costs gibberishPerCapital, though the
// first is free in the word read whole. So "McDonald" is a name and
// "xKqZjWmB" is not. A stretched word ("Sooooo", "hahahaha") is read squeezed;
// capitals inside such a run ("HaHaHaHa") make pieces, each squeezed alone.
const (
	gibberishLimit      = -4.2
	gibberishPerLetter  = 0.3
	gibberishPerCapital = 2.0
)

// isGibberishToken reports whether a whitespace-delimited token holds random
// letters. It must be given the token as it was typed, for the capitals. What
// stands between other signs ("Smith-Jones", "GmbH&Co") is judged by itself;
// digits are passed over, so "xq7zkv" is one word.
func isGibberishToken(token string) bool {
	for _, part := range strings.FieldsFunc(token, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r)
	}) {
		if isRandomLetters(part) {
			return true
		}
	}
	return false
}

func isRandomLetters(part string) bool {
	var word []byte
	var starts []int // where in word a capital inside it stands
	letters, small := 0, false
	for _, r := range part {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		if unicode.IsUpper(r) && small {
			starts = append(starts, len(word))
		}
		small = unicode.IsLower(r)
		word = AppendLetters(word, r)
	}
	// The letters a stretch repeats are not read, so they don't count: a run
	// of "aqaqaq…" is a word of four.
	if letters-(len(word)-len(squeeze(word))) < gibberishMinLetters {
		return false
	}

	capitals := float64(len(starts))
	whole := reading(word) - gibberishPerCapital*max(0, capitals-1)
	pieces, from := -gibberishPerCapital*capitals, 0
	for _, to := range append(starts, len(word)) {
		pieces += reading(word[from:to])
		from = to
	}
	return max(whole, pieces) < gibberishLimit
}

// reading is what a word gets, less what its letters cost.
func reading(word []byte) float64 {
	w := squeeze(word)
	return letterScore(w) - gibberishPerLetter*float64(len(w))
}

// squeeze keeps two of a letter or a pair of letters that stands three times or
// more in a row: a stretched or repeated word is not random letters.
func squeeze(word []byte) []byte {
	out := make([]byte, 0, len(word))
	for _, c := range word {
		out = append(out, c)
		for _, u := range []int{1, 2} {
			if n := len(out); n >= 3*u && string(out[n-u:]) == string(out[n-2*u:n-u]) && string(out[n-u:]) == string(out[n-3*u:n-2*u]) {
				out = out[:n-u]
			}
		}
	}
	return out
}

// fieldHasGibberish reports whether value contains at least one gibberish token.
// Three kinds of token are skipped before scoring:
//
//   - URL-shaped tokens (contain "http" or "www."): domains are not put
//     together as words are, and are not synthetic text.
//   - Email-shaped tokens: not words for the same reason (a local
//     part glued to a domain), and — more importantly — correlated with the
//     other fields. Score adds gibberishWeight per *field*, and a person's email
//     usually contains their surname while a company's domain usually contains
//     the company name, so scoring "Sobczyk" once in `name` and again in
//     "m.sobczyk@sobczyk.pl" turns one signal into the two independent ones the
//     threshold assumes. The email carries no gibberish evidence the name or
//     company field does not already carry on its own. The cost is that a bot
//     whose *only* gibberish sits in the email address scores gibberishWeight
//     less; in every captured sample such bots fill name/message with gibberish
//     too (see TestRealSpamSamples), and losing a real customer is the worse error.
//   - Tokens with very few Latin characters: the table knows only the letters
//     a to z, so it can say nothing about Cyrillic, Arabic, CJK, etc.
func fieldHasGibberish(value string) bool {
	_, ok := gibberishToken(value)
	return ok
}

// gibberishToken returns the first token in value that trips the check,
// alongside whether one was found. It exists so Detail can report *which* token
// fired: fieldHasGibberish found that token already and threw it away, and the
// quarantine breakdown has to show a reviewer the exact text that held their
// submission. The token is returned with its original casing: the check reads
// the capitals, and lowering it here would misreport what matched.
func gibberishToken(value string) (string, bool) {
	for _, token := range strings.Fields(value) {
		if isURLShapedToken(token) || isEmailShapedToken(token) {
			continue
		}
		if isTokenTooNonLatin(token) {
			continue
		}
		if isGibberishToken(token) {
			return token, true
		}
	}
	return "", false
}

// isTokenTooNonLatin reports whether a token contains too few Latin letters
// for the check for random letters to judge it: in a token that is mostly
// Cyrillic, CJK, Arabic or another script, the few Latin letters say nothing.
// The 33% Latin threshold is chosen to protect primarily non-Latin text while
// allowing mixed-script tokens to still be evaluated if they contain other signals.
func isTokenTooNonLatin(token string) bool {
	latinLetters := 0
	totalLetters := 0
	for _, r := range token {
		if !unicode.IsLetter(r) {
			continue
		}
		totalLetters++
		// Use unicode.Is(unicode.Latin, r) to properly count all Latin letters
		// including accented ones (é, ñ, ö, ü, etc.), not just ASCII a-z/A-Z.
		if unicode.Is(unicode.Latin, r) {
			latinLetters++
		}
	}
	// Skip if <= 33% of letters are Latin (to avoid flagging Cyrillic, CJK, Arabic, etc.)
	if totalLetters > 0 && float64(latinLetters)/float64(totalLetters) <= 0.33 {
		return true
	}
	return false
}

// isURLShapedToken reports whether a token looks like it could be a URL. Reuses
// containsLink so the token-level exemption and the main filter's link detection
// can never drift apart; containsLink expects an already-lowercased string, so
// the token is lowercased here — matching stays case-insensitive like every
// other check in this package (mobile keyboards autocapitalize sentence starts,
// so "Https://MySite.io" and "WWW.Example.com" are ordinary user input).
func isURLShapedToken(token string) bool {
	return containsLink(strings.ToLower(token))
}

// isEmailShapedToken reports whether a token is structurally an email address:
// exactly one "@", a non-empty local part, and a domain containing a dot. The
// dot and single-"@" requirements keep the exemption narrow enough that a bot
// cannot dodge the gibberish check by sprinkling an "@" into a random string.
func isEmailShapedToken(token string) bool {
	local, domain, found := strings.Cut(token, "@")
	if !found || local == "" || domain == "" {
		return false
	}
	if strings.Contains(domain, "@") {
		return false // more than one "@" — not an address
	}
	return strings.Contains(domain, ".")
}
