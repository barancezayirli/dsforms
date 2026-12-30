package setup

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// What a form gives, and the words of its ready-made form.

// How many characters each can have.
const (
	mostOfAnAddress = 2000
	mostOfAName     = 200 // the name of a link, and the subject of its email
	mostOfALetter   = 10000
	mostOfReady     = 200 // the title, the button and the thank-you text
)

// The colours of a ready-made form that its owner picks among.
const (
	ColoursLight   = "light"
	ColoursDark    = "dark"
	ColoursVisitor = "visitor" // as the visitor has it
)

// Ready is the form with the words and the colours of its ready-made form as they are stored, and
// what is wrong with them: "title", "button", "thanks". Colours that there are none of are "", for
// which the store keeps those that it has.
func Ready(typed store.Form) (store.Form, []Mistake) {
	var wrong []Mistake
	for _, one := range []struct {
		field string
		words *string
	}{{"title", &typed.ReadyTitle}, {"button", &typed.ReadyButton}, {"thanks", &typed.ReadyThanks}} {
		*one.words = strings.TrimSpace(*one.words)
		if utf8.RuneCountInString(*one.words) > mostOfReady {
			wrong = append(wrong, Mistake{one.field, string(fields.LongName)})
		}
	}
	if !slices.Contains([]string{ColoursLight, ColoursDark, ColoursVisitor}, typed.ReadyColours) {
		typed.ReadyColours = ""
	}
	return typed, wrong
}

// Link is a link that a form gives and what its page calls it, as they are stored, and what is wrong
// with them: "link", "link_name".
func (r Rules) Link(link, name string) (to, called string, wrong []Mistake) {
	to, called = strings.TrimSpace(link), strings.TrimSpace(name)
	switch {
	case utf8.RuneCountInString(to) > mostOfAnAddress:
		wrong = append(wrong, Mistake{"link", tooLong})
	case !freebie.Link(to):
		wrong = append(wrong, Mistake{"link", notALink})
	case r.inside(to, true):
		wrong = append(wrong, Mistake{"link", InsideAddress})
	}
	switch {
	case utf8.RuneCountInString(called) > mostOfAName:
		wrong = append(wrong, Mistake{"link_name", "That name is too long."})
	case strings.ContainsFunc(called, notInALinkName):
		wrong = append(wrong, Mistake{"link_name", "A name has no line breaks and no hidden signs."})
	}
	return to, called, wrong
}

// notInALinkName says that a name of a link can't have r. The marks by which a text that is
// written from right to left stays readable are taken, though nobody sees them; a blank of no
// width is not.
func notInALinkName(r rune) bool {
	switch r {
	case '\u200e', '\u200f', '\u061c':
		return false
	case '\u200b', '\ufeff':
		return true
	}
	return sender.BreaksOrTurns(r)
}

// Subject is the subject of an email as it is stored: one line, without blanks around it.
func Subject(typed string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(typed))
}

// Text is the text of an email as it is stored: with line breaks of one kind.
func Text(typed string) string { return strings.ReplaceAll(typed, "\r\n", "\n") }

// Letter is the email of a freebie as it is stored, and what is wrong with it: "subject", "text".
func Letter(subject, text string) (line, body string, wrong []Mistake) {
	line, body = Subject(subject), Text(text)
	for _, one := range []struct{ field, value, missing string }{{"subject", line, "Write a subject."}, {"text", body, "Write the text of the email."}} {
		if nothingToRead(one.value) {
			wrong = append(wrong, Mistake{one.field, one.missing})
		}
	}
	for _, one := range []struct {
		field, value string
		most         int
	}{{"subject", line, mostOfAName}, {"text", body, mostOfALetter}} {
		if utf8.RuneCountInString(one.value) > one.most {
			wrong = append(wrong, Mistake{one.field, tooLong})
		}
	}
	return line, body, wrong
}

// nothingToRead says whether a reader would see nothing: blanks and signs that are not seen.
func nothingToRead(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return !sender.IsBlank(r) && !sender.Unseen(r) }) < 0
}
