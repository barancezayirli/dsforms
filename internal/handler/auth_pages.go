package handler

import "strings"

// What the templates of the hosted service's own pages are given (internal/hosted makes
// it). It is here beside the templates' other data, so that the tests that run every
// template run them with their real types. Root is empty for these pages, which are below
// no organization.

// Piece is a part of a sentence: plain, a name set apart, or a link.
type Piece struct {
	Text   string
	Strong bool
	Href   string
	Code   bool   // something to type, as a name of a setting
	Short  string // the text where there is less room, "" for Text
}

// pieceAndMark is a piece with the full stop or the comma that follows it.
type pieceAndMark struct {
	Piece
	Mark string
}

// withMarks takes a full stop or a comma that follows a name or an address to it, so that a page
// can hold the two together at the end of a line.
func withMarks(words []Piece) (all []pieceAndMark) {
	for _, one := range words {
		if n := len(all); n > 0 && all[n-1].Strong && one.Text != "" && strings.Contains(".,", one.Text[:1]) {
			all[n-1].Mark, one.Text = one.Text[:1], one.Text[1:]
		}
		all = append(all, pieceAndMark{Piece: one})
	}
	return all
}

// TermsData is the page that asks for the new terms: what is new, the version that it shows,
// where it leads once they are accepted (To), and the ways out. Export is "" for whoever owns
// nothing. Send is where the form goes.
type TermsData struct {
	Send, AssetVer, Day, Changed, Version, To, Wrong, Export, Delete string
	Words                                                            []Piece
	Also                                                             []Piece // which pages that are part of the terms are new too
	Out                                                              string  // where "Sign out" sends
}

// SignUpData is signup.html.
type SignUpData struct {
	// Again says that a link that was too old led here.
	Again    bool
	AssetVer string
	Root     string
	Email    string
	Ticked   bool
	Terms    []Piece // the words beside the box, with their links
	Privacy  []Piece // what is said under it of the page about privacy
	Error    string  // over the form
	Mistakes
}

// ForgotData is forgot.html.
type ForgotData struct {
	AssetVer string
	Root     string
	Email    string
	Error    string
	Mistakes
}

// ResetData is reset.html.
type ResetData struct {
	AssetVer string
	Root     string
	Secret   string // of the link that was opened
	Error    string
	Mistakes
}

// StateData is account_state.html: a page that says how something stands, with at most
// one thing to do about it.
type StateData struct {
	AssetVer string
	Root     string
	Tab      string // the title of the tab, without the product
	Notice   string // what an action just did
	Error    string
	Icon     string
	Title    string
	Words    []Piece

	// A button, or a link. Do says where the button sends: "again" for the email, "verify"
	// "address" or "notify" with the Secret of a link, "end" with the key of the link that ends
	// emails, "logout".
	Do, Secret, Button string
	To                 string // the address that "again" sends to, as the page names it
	Disabled           bool
	Secondary          bool // the button or the link is not the page's main one
	Link, LinkText     string
	LinkIcon           string // the icon on the link
	Also, AlsoText     string // a second link under the first, not the page's main one
	Fewer, FewerText   string // a quiet one for less than the next does
	Quiet, QuietText   string // a last one, which nobody is led to
	SignOut            bool   // the foot has the button that signs out, beside FootLink
	AskPassword        bool   // the form asks for the password
	Mistakes

	Delete *DeleteQuestion // the page asks whether an account is to be deleted
	Leave  *LeaveBox       // the button that leaves an organization, after its question

	Foot, FootLink, FootLinkText string
}

// LeaveBox is the button by which somebody leaves an organization, and what is asked first.
type LeaveBox struct {
	Name string
	Ask  Question
}

// DeleteQuestion is what is asked before somebody deletes their account.
type DeleteQuestion struct {
	Root  string // of the page it is asked on
	Back  string // where "Cancel" and "Close" lead, below Root's /admin; "" is that itself
	Bare  bool   // it is a page of its own, outside of any organization, and no box
	Says  []Piece
	Owned []OwnedAlone // the organizations that keep the account: theirs is the only owner
	Error string
	Wrong Mistakes
}

// OwnedAlone is an organization that somebody is the only owner of, its people, and the question
// before deleting it. Members is "" where its page is closed, as nobody else can be made an owner then.
type OwnedAlone struct{ Name, Members, Delete string }
