// Package legal is the four legal texts of the hosted service: the terms, the privacy page, what
// is not acceptable, and who is responsible for the data. An install has none of them.
//
// The texts are files in texts/, each with a version, the day it holds from and what changed. Who
// runs the service comes from the settings and every number from whoever keeps to it, so this
// package is given both and writes down neither. Beside each text is a list, <name>.held, of what
// holds each of its sentences.
package legal

import (
	"embed"
	"html/template"
	"time"
)

//go:embed texts/*.txt
var texts embed.FS

// NoticeDays is how long before a change that matters everybody is told of it.
const NoticeDays = 30

// Values is what the texts are filled in with. None of it may be missing, and none of it is ever
// markup: a name with two stars in it shows two stars.
type Values struct {
	Name     string // who runs the service
	Kind     string // "a person" or "a company"
	Address  string // where they get post, on one line
	Contact  string // their email address
	Site     string // the address of the service, which each link of the plain text is made of
	Law      string // the place whose law holds
	Currency string // of the smallest sum that is answered for

	Helpers []Helper // the companies that help to run it, in this order

	NoticeDays, BackupDays, LogDays, VisitDays            int
	TriesAgainDays, UnpaidEndsDays                        int
	SessionDays, KnownBrowserDays, InviteDays, ExportDays int
	VerifyHours                                           int
}

// Helper is a company that helps to run the service.
type Helper struct {
	Name, Place, For string
	Messages         bool // it may come near what is sent through a form
}

// Page is one text, filled in.
type Page struct {
	Path    string // its address on the website
	Title   string
	Version string        // a day, as 2027-01-15
	From    time.Time     // the day it holds from
	Changed string        // what is new in this version
	HTML    template.HTML // without the title
	Text    string        // the whole of it for an email, with its title
}

// Pages are the four of them as they are drawn, the terms first. It gives an error where a value is
// missing or a text can't be read.
func Pages(v Values) ([]Page, error) { panic("todo") }

// Read fills in and reads one text. After a head of lines "key: value" come paragraphs, headings
// ("## "), lists ("- "), **bold** and [links](/terms). Whatever else looks like markup, a key that
// it doesn't know and a value that it isn't given are errors.
func Read(text string, v Values) (Page, error) { panic("todo") }
