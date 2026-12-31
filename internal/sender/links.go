package sender

import "regexp"

// What counts as a link, in two strengths. A text that a person writes under their own name is asked with
// MailLinks, which lets "Dr. Smith", "A.B. Tools" and "Studio 2.5" pass. A text that stands where anybody may
// click it without knowing who wrote it is asked with CouldLink, which takes all that MailLinks does and more.
// HoldsAddress and HoldsAnyAddress (leads.go) are asked of what strangers send to a form.

// mailLink is an address with a scheme, one that begins with "www.", an "@" between letters, or a domain,
// which ends in two letters or more.
var mailLink = regexp.MustCompile(`(?i)://` +
	`|(?:^|[^\pL\pN\pM])www[` + Dots + `]` +
	`|[\pL\pN]\pM*@[\pL\pN]` +
	`|[\pL\pN]\pM*[` + Dots + `]\pL\pM*(?:\pL\pM*)+(?:[^\pL\pN\pM]|$)`)

// chatLink is "//", a scheme that needs none, "www.", a domain or an "@" before a letter.
var chatLink = regexp.MustCompile(`(?i)//|(?:javascript|data|mailto|vbscript|file|tel|sms):\S|www[` + Dots + `]` +
	`|[\pL\pN]\pM*[` + Dots + `]\pL\pM*\pL|@[\pL\pN]`)

// MailLinks says whether a mail program would make a link of anything in a text.
func MailLinks(s string) bool { return mailLink.MatchString(s) }

// CouldLink says whether a chat or a mail program could make a link of anything in a text.
func CouldLink(s string) bool { return chatLink.MatchString(s) }
