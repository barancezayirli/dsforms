package setup

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// A text that an agent sets is read by visitors and stands in emails to them, where no person
// has seen it first. So it has no address and no link in it, in any way that it gets to them.

const (
	noAddresses = "Leave out addresses and links: a person can add one on the page."                                    // not drawn
	noUnseen    = "Leave out signs that nobody sees: a person can add them on the page."                                // not drawn
	blankApart  = "Let {{name}} and its like stand by itself, with a blank around it: a person can write it otherwise." // not drawn
)

// filledIn is a place that an email or a page fills in for a visitor.
var filledIn = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// standsAlone says whether each such place in a text has a blank or an end of a line on both
// sides, but for closing marks behind it: what a visitor typed joins no word of the text then.
func standsAlone(text string) bool {
	for _, at := range filledIn.FindAllStringIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:at[0]])
		after, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(text[at[1]:], sender.Closes))
		if at[0] > 0 && !unicode.IsSpace(before) || after != utf8.RuneError && !unicode.IsSpace(after) {
			return false
		}
	}
	return true
}

// asVisitorsGet are the ways in which a text gets to visitors: as it is written, with each such
// place empty, also without the blank before it, and with a word in it.
func asVisitorsGet(text string) []string {
	var taken strings.Builder
	rest := text
	for _, at := range filledIn.FindAllStringIndex(text, -1) {
		before := rest[:at[0]-(len(text)-len(rest))]
		taken.WriteString(strings.TrimRight(before, " \t\u00a0"))
		rest = text[at[1]:]
	}
	taken.WriteString(rest)
	return []string{taken.String(), filledIn.ReplaceAllString(text, ""), filledIn.ReplaceAllString(text, "word")}
}

// unseen says whether a text has a sign that nobody sees and that is no part of a word or of a
// picture that is seen.
func unseen(text string) bool {
	return sender.Visible(text) != text || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && !unicode.IsSpace(r) })
}

// NoAddresses says what is wrong with texts that an agent sets, at the field "words".
func NoAddresses(texts ...string) []Mistake {
	for _, one := range texts {
		if unseen(one) {
			return []Mistake{{"words", noUnseen}}
		}
		for _, read := range asVisitorsGet(one) {
			if sender.HoldsAnyAddress(read) {
				return []Mistake{{"words", noAddresses}}
			}
		}
		if !standsAlone(one) {
			return []Mistake{{"words", blankApart}}
		}
	}
	return nil
}
