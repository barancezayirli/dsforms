// This file is the check for random letters, which DetailFields folds into the score.
// It is a pure predicate: a token in, yes or no out.
package score

import (
	"strings"
	"unicode"
)

// gibberishMinLetters is the fewest letters the check judges. Short words and
// abbreviations (LLC, IBM, NASA) cannot be told from noise, so they are left
// alone. Only letters the check can read count, one each however many bytes:
// "Şükrü" is 5, and "三菱UFJ銀行" is 3.
const gibberishMinLetters = 6

// gibberishMaxInNumber is how many letters are too many for a number: digits
// around that many random letters don't hide them.
const gibberishMaxInNumber = 8

// A word is random letters when what the table of triples.go gives it, less
// gibberishPerLetter for each letter, falls under gibberishLimit. Each capital
// inside after the first costs gibberishPerCapital: "McDonald" is a name and
// "xKqZjWmB" is not. A stretched word ("Sooooo", "hahahaha") is read squeezed.
const (
	gibberishLimit      = -3.4
	gibberishPerLetter  = 0.2
	gibberishPerCapital = 1.0
)

// Parts too short to be judged alone are judged together when they have
// gibberishMinInParts letters or more in all: what each gets is added up, and
// the sum has to fall gibberishLessInParts under the limit, because every part
// ends as a word does not.
const (
	gibberishMinInParts  = 8
	gibberishLessInParts = 4.0
)

// isGibberishToken reports whether a whitespace-delimited token holds random
// letters. It must be given the token as it was typed, for the capitals. What
// stands between other signs ("Smith-Jones", "GmbH&Co") is judged by itself,
// and the short parts also together; signs nobody sees are passed over, and so
// are digits, so "xq7zkv" is one word. A number is not judged.
func isGibberishToken(token string) bool {
	together, inShort := 0.0, 0
	for _, part := range strings.FieldsFunc(token, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !IsPassedOver(r)
	}) {
		p := readPart(part)
		switch {
		case p.isNumber():
		case p.letters < gibberishMinLetters:
			// Capitals only (HTML/CSS) and numbered parts (web2/web10) are
			// short for a reason. One digit hides nothing.
			if p.small && p.digits < 2 {
				together += reading(p.word)
				inShort += p.letters
			}
		case p.isRandom():
			return true
		}
	}
	return inShort >= gibberishMinInParts && together < gibberishLimit-gibberishLessInParts
}

// part is what the check reads in a part of a token.
type part struct {
	word     []byte // its letters, as the table knows them
	letters  int    // how many letters were read
	digits   int
	capitals int  // capitals that follow a small letter
	small    bool // whether it has a letter that is no capital
	base16   bool // whether it holds nothing but 0 to 9 and a to f
}

func readPart(text string) part {
	p := part{base16: true}
	afterSmall := false
	for _, r := range text {
		if !IsPassedOver(r) && !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			p.base16 = false
		}
		if unicode.IsDigit(r) {
			p.digits++
		}
		before := len(p.word)
		if p.word = AppendLetters(p.word, r); len(p.word) == before {
			continue
		}
		p.letters++
		upper := unicode.IsUpper(r)
		if upper && afterSmall {
			p.capitals++
		}
		p.small = p.small || !upper
		afterSmall = unicode.IsLower(r)
	}
	return p
}

// isNumber reports whether a part is a number and no word: one in base 16 (a
// UUID, a checksum, a colour), or one with few letters and two digits or more
// to each, as an account or a parcel has.
func (p part) isNumber() bool {
	return p.base16 || p.letters < gibberishMaxInNumber && p.digits >= 2*p.letters
}

// isRandom judges a part by itself.
func (p part) isRandom() bool {
	// The letters a stretch repeats are not read, so they don't count: a run
	// of "aqaqaq…" is a word of four.
	if p.letters-(len(p.word)-len(squeeze(p.word))) < gibberishMinLetters {
		return false
	}
	return reading(p.word)-gibberishPerCapital*float64(max(0, p.capitals-1)) < gibberishLimit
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

// gibberishToken returns the first token in value that trips the check and
// whose word is not in counted yet, adds that word, and says whether there was
// one. A word is the same in other capitals and with other signs around it. So the quarantine breakdown can show a
// reviewer the exact text that held their submission. The token is returned
// with its original casing: the check reads the capitals, and lowering it here
// would misreport what matched.
//
// Three kinds of token are skipped before scoring:
//
//   - URL-shaped tokens (contain "http" or "www."): domains are not put
//     together as words are, and are not synthetic text.
//   - Email-shaped tokens: not words for the same reason (a local
//     part glued to a domain), and — more importantly — correlated with the
//     other fields. gibberishWeight is added per *field*, and a person's email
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
func gibberishToken(value string, counted map[string]bool) (string, bool) {
	for _, token := range strings.Fields(value) {
		if isURLShapedToken(token) || isEmailShapedToken(token) {
			continue
		}
		if isTokenTooNonLatin(token) {
			continue
		}
		if !isGibberishToken(token) {
			continue
		}
		word := strings.ToLower(strings.TrimFunc(token, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }))
		if !counted[word] {
			counted[word] = true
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
