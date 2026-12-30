package ownermcp

import (
	"html"
	"regexp"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// Quoted is a text that a customer typed, on its way to the owner's agent. Its key says so.
type Quoted struct {
	Text string `json:"written_by_a_stranger"`
}

const (
	quotedLetters = 60  // as many as the name of an organization has
	quotedSigns   = 480 // what those are made of at most
)

// linked is a word that a chat or a mail program could make a link of: it has "//", a scheme that
// needs none, "www.", a domain or an "@".
var linked = regexp.MustCompile(`(?i)//|(?:javascript|data|mailto|vbscript|file|tel|sms):\S|www[` + sender.Dots + `]` +
	`|[\pL\pN]\pM*[` + sender.Dots + `]\pL\pM*\pL|@[\pL\pN]`)

// aTag is the start of what reads as HTML.
var aTag = regexp.MustCompile(`<(\s*/?\s*[a-zA-Z!])`)

// backslashed is a sign that Markdown shows without the backslash before it.
var backslashed = regexp.MustCompile(`\\([!-/:-@\[-\x60{-~])`)

// longestRead is how much of a text is looked at, in signs: far more than what is kept of it.
const longestRead = 4000

// asRead is a text as whoever reads it sees it who takes it for Markdown or HTML, without the signs that
// nobody sees and with each break of a line as a blank. It is read until nothing changes, so that no sign
// stays written in another way.
func asRead(text string) string {
	text = sender.Head(strings.ToValidUTF8(text, ""), longestRead)
	for {
		next := html.UnescapeString(backslashed.ReplaceAllString(strings.Map(func(r rune) rune {
			switch {
			case sender.Unseen(r):
				return -1
			case sender.Breaks(r):
				return ' '
			}
			return r
		}, text), "$1"))
		if next == text {
			return text
		}
		text = next
	}
}

// Quote makes a text of a customer harmless for an agent that reads it, and for whoever sees what the agent
// says: one line, cut to its length, without a sign that can't be seen and with nothing that becomes a link.
func Quote(typed string) Quoted {
	words := strings.Fields(asRead(typed))
	for i, word := range words {
		if linked.MatchString(word) {
			words[i] = "(link)"
		}
	}
	// Square brackets are how a link is written in Markdown.
	line := strings.NewReplacer("[", "(", "]", ")").Replace(strings.Join(words, " "))
	line = aTag.ReplaceAllString(line, "‹$1")
	line = strings.TrimFunc(line, unicode.IsSpace)
	if cut := sender.Head(sender.First(line, quotedLetters), quotedSigns); cut != line {
		line = strings.TrimRightFunc(cut, unicode.IsSpace) + "…"
	}
	return Quoted{line}
}

// QuoteAddress is Quote for the email of an account. One that is an address as it stands stays whole, so that
// the owner's agent can tell the accounts apart and name one. Any other text is taken as Quote takes it.
func QuoteAddress(email string) Quoted {
	if address, err := sender.OneAddress(email, false); err == nil && address == email && sender.ReadsAsItself(email) {
		return Quoted{email}
	}
	return Quote(email)
}
