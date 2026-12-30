package setup

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
)

// A text that an agent sets is read by visitors and stands in emails to them, where no person
// has seen it first. So it has no address, no link and no phone number in it, in any way that it
// gets to them.

const (
	noAddresses = "Leave out addresses and links: a person can add one on the page."                                    // not drawn
	noPhones    = "Leave out phone numbers, and all numbers of seven digits or more: a person can add one on the page." // not drawn
	noUnseen    = "Leave out signs that nobody sees: a person can add them on the page."                                // not drawn
	blankApart  = "Let {{name}} and its like stand by itself, with a blank around it: a person can write it otherwise." // not drawn
)

// filledIn is a place that the email of a freebie fills in for a visitor (letter.ForFreebie).
// Anything else between braces is text as any other.
var filledIn = regexp.MustCompile(`\{\{(?:name|email)\}\}`)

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

// asVisitorsGet are the ways in which the text of an email gets to visitors: with a name and an
// address for them, and with neither, as the email is filled in (letter.ForFreebie).
func asVisitorsGet(text string) (all []string) {
	for _, visitor := range []letter.Person{{}, {Name: "word", Email: "word"}} {
		_, filled := letter.ForFreebie("", "", "", text, letter.Link{}, visitor)
		var said strings.Builder
		for _, span := range filled.Body {
			said.WriteString(span.Text)
		}
		all = append(all, said.String())
	}
	return all
}

// unseen says whether a text has a sign that nobody sees and that is no part of a word or of a
// picture that is seen.
func unseen(text string) bool {
	return sender.Visible(text) != text || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && !unicode.IsSpace(r) })
}

// leads says what is wrong with a text that could take whoever reads it somewhere else.
func leads(text string) []Mistake {
	switch {
	case sender.HoldsAnyAddress(text):
		return []Mistake{{"words", noAddresses}}
	case sender.HoldsPhone(text):
		return []Mistake{{"words", noPhones}}
	}
	return nil
}

// NoAddressesAsTheyStand says what is wrong with texts that are shown as they are written, at
// the field "words": nothing is filled in there.
func NoAddressesAsTheyStand(texts ...string) []Mistake {
	for _, one := range texts {
		if unseen(one) {
			return []Mistake{{"words", noUnseen}}
		}
		if wrong := leads(one); wrong != nil {
			return wrong
		}
	}
	return nil
}

// NoAddresses says what is wrong with texts of an email, which is filled in for each visitor: as
// they are written, and as each gets them.
func NoAddresses(texts ...string) []Mistake {
	if wrong := NoAddressesAsTheyStand(texts...); wrong != nil {
		return wrong
	}
	for _, one := range texts {
		for _, read := range asVisitorsGet(one) {
			if wrong := leads(read); wrong != nil {
				return wrong
			}
		}
		if !standsAlone(one) {
			return []Mistake{{"words", blankApart}}
		}
	}
	return nil
}
