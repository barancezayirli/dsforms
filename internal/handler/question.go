package handler

// A question before what can't be undone. With the script it opens over the page, fed by
// the data attributes of the form; without it the form, which says that nothing was asked
// yet (its hidden field "ask", marked data-ask), is answered with the same words on a page
// of their own, ask.html.

import "net/http"

// askField is what a form holds that nobody has asked about yet. The script takes it out
// of what it sends, once the person has said yes.
const askField = "ask"

// Question is what is asked, in the box and on the page alike.
type Question struct {
	Title, Text string
	Yes         string  // the button that does it
	No          string  // the other one, "" for "Cancel"
	Stops       []Stops // what stops with a yes, in rows below the text
}

// AskData is ask.html.
type AskData struct {
	PageData
	Question Question
	Below    string // where the yes is sent, below "/admin/"
	Back     string // the page it was asked from, below "/admin/" too
}

// Unasked reports whether a form was sent without anybody having been asked: ask.html
// answers it, and nothing is done. Who may do it is for the caller to check, at this step
// and again when the yes comes.
func Unasked(r *http.Request) bool { return r.PostFormValue(askField) != "" }
