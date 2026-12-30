package handler

import (
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/fields"
)

// What somebody is told who filled in a form on a website of an owner. They have
// never heard of the product: the page has no name of it, no link and no word
// about why.

// writeVisitorPage sends a page for visitors. A website may show its form in a
// frame, so these pages, which hold no session and nothing to press, may stand
// in one; every other keeps the header that forbids it. It writes nothing and
// forbids it still when it returns an error.
func writeVisitorPage(w http.ResponseWriter, templates map[string]*template.Template, file string, status int, data any) error {
	return writePage(w, templates[file], file, status, data, func() { mayBeFramed(w) })
}

// mayBeFramed lets an answer for a visitor stand in a frame of their website.
func mayBeFramed(w http.ResponseWriter) { w.Header().Del("X-Frame-Options") }

// VisitorPages is what makes the page such a visitor gets.
type VisitorPages struct {
	Templates map[string]*template.Template
	AssetVer  string
	// Named says whether the pages of one owner's forms have our name (MadeWith.Shown). nil is
	// where nobody knows whose a page is, and then none has it.
	Named func() bool
	// Hosted says that one front door answers for many owners, and says of what never was
	// what one of them says of what is gone.
	Hosted bool
}

func (p VisitorPages) named() bool { return p.Named != nil && p.Named() }

// goneNamed is named for a page that says something is not there. On hosted none has the
// name: what never was has no owner to ask, and the two must not be told apart.
func (p VisitorPages) goneNamed() bool { return !p.Hosted && p.named() }

// What the page calls what they sent.
const (
	aMessage = "message"
	aSignup  = "sign-up"
)

// turnedAway is one reason for not taking a post, as a person and as a program are
// told it.
type turnedAway struct {
	status      int
	icon, title string
	// advice follows "Your ... was not sent."
	advice string
	// A program gets error in JSON, or bare as plain text where a program has
	// always had that.
	error, bare string
	// why tells the ready-made form apart what the plain words of a program do not.
	why string
}

// The headers between the ready-made form and the address that it sends to.
const (
	// readyHeader is what that form sends, and whyHeader what it may be told in return.
	readyHeader = "Formward-Form"
	whyHeader   = "Formward-Refused"
	nextHeader  = "Formward-Next"
)

// fromReadyForm says whether the script of a ready-made form sends this.
func fromReadyForm(r *http.Request) bool { return r.Header.Get(readyHeader) != "" }

const (
	goBack   = "Go back to the form, "
	whenGone = "What you typed may still be in the form: go back to copy it. If you can, tell the owner of the website."
	// tellOwner ends what may as well be a mistake of the website.
	tellOwner = " If this happens again, tell the owner of the website."
)

var (
	formGone = turnedAway{status: http.StatusNotFound, icon: "question", title: "This form is no longer here",
		advice: whenGone, error: "form not found"}
	waitlistGone = turnedAway{status: http.StatusNotFound, icon: "question", title: "This list is no longer here",
		advice: whenGone, error: "waitlist not found"}
	notStored = turnedAway{status: http.StatusInternalServerError, icon: "warning", title: "Something went wrong",
		advice: goBack + "then try again in a moment.", error: "internal error"}
	storeBusy = turnedAway{status: http.StatusServiceUnavailable, icon: "warning", title: "Busy right now",
		advice: goBack + "wait a moment and try again.", error: "busy, try again"}
	tooMany = turnedAway{status: http.StatusTooManyRequests, icon: "warning", title: "Too many tries",
		advice: goBack + "wait a minute and try again.", error: "too many requests"}
	tooLong = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "That was too long",
		advice: goBack + "make it shorter and send it again.", bare: "bad request", why: "too-long"}
	notReadable = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "The form could not be read",
		advice: "Go back to the form and send it again." + tellOwner, bare: "bad request"}
	// noFields is a post with nothing in it that can be read, which may well be
	// the website's doing: it never says that the visitor left it empty.
	noFields = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "Nothing could be read",
		advice: "Please tell the owner of the website.", bare: "no form data", why: "empty"}
	badAddress = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "Check the email address",
		advice: goBack + "correct the email address and send it again." + tellOwner, bare: "invalid email", why: "address"}
	noAddress = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "An email address is needed",
		advice: goBack + "fill in your email address and send it again." + tellOwner, bare: "email is required"}
)

// wantsJSON says whether a visitor's post is answered in JSON: it asks for that, or is JSON
// itself. Everybody else is somebody with a browser.
func wantsJSON(r *http.Request) bool {
	return asksForJSON(r) || saysJSON(r)
}

// asksForJSON says whether whoever asks says that they take JSON. An address for programs
// goes by this alone, whatever is sent to it.
func asksForJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// writeJSON writes a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write JSON answer: %v", err)
	}
}

// refuse answers a post that is not taken: what, of the kind sent.
func (p VisitorPages) refuse(w http.ResponseWriter, r *http.Request, sent string, what turnedAway) {
	if what.status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", auth.RetryAfter)
	}
	if wantsJSON(r) {
		if what.why != "" && fromReadyForm(r) {
			w.Header().Set(whyHeader, what.why)
		}
		// A post in JSON gets every error in JSON, also where a program that only asks for
		// JSON has always had plain words.
		if what.bare != "" && saysJSON(r) {
			what.error = what.bare
		} else if what.bare != "" {
			http.Error(w, what.bare, what.status)
			return
		}
		writeJSON(w, what.status, map[string]string{"error": what.error})
		return
	}
	text := "Your " + sent + " was not sent. " + what.advice
	p.page(w, what.status, what.icon, what.title, text)
}

// visitorPage is what the page of something that was not taken says.
type visitorPage struct {
	Status            int
	Icon, Title, Text string
	Told              []toldField // the fields that are not right, one by one
	Then              string      // what to do, where that comes after them
	Unframed          bool        // no website may show it in a frame
}

// page sends the page with a title and a sentence.
func (p VisitorPages) page(w http.ResponseWriter, status int, icon, title, text string) {
	p.show(w, visitorPage{Status: status, Icon: icon, Title: title, Text: text})
}

// show sends it, or its words as plain text when it can't be made.
func (p VisitorPages) show(w http.ResponseWriter, v visitorPage) {
	frame := func() {
		if !v.Unframed {
			mayBeFramed(w)
		}
	}
	err := writePage(w, p.Templates["form_gone.html"], "form_gone.html", v.Status,
		map[string]any{"AssetVer": p.AssetVer, "Icon": v.Icon, "Title": v.Title, "Text": v.Text, "Told": v.Told, "Then": v.Then}, frame)
	if err != nil {
		log.Printf("visitor page: %v", err)
		frame()
		words := []string{v.Title + ".", v.Text}
		for _, one := range v.Told {
			words = append(words, one.Label+": "+string(one.Why))
		}
		if v.Then != "" {
			words = append(words, v.Then)
		}
		http.Error(w, strings.Join(words, " "), v.Status)
	}
}

// NotAPost answers whatever is not a post at the address of a form or a
// waitlist, the same whether there is one or not: a browser that asks before a
// post gets its yes, and somebody who presses Enter in the address bar after a
// refusal gets a page.
func (p VisitorPages) NotAPost(w http.ResponseWriter, r *http.Request) {
	if mayPost(w, r) {
		return
	}
	w.Header().Set("Allow", http.MethodPost)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	p.page(w, http.StatusMethodNotAllowed, "question", "This address only takes forms",
		"Go back to the website and fill in the form there.")
}

// failed answers a post that the store did not take.
func (p VisitorPages) failed(w http.ResponseWriter, r *http.Request, sent string, err error) {
	what := notStored
	if dbconn.Busy(err) {
		what = storeBusy
	}
	p.refuse(w, r, sent, what)
}

// unread answers a post that can't be read.
func (p VisitorPages) unread(w http.ResponseWriter, r *http.Request, sent string, err error) {
	var field *badField
	if errors.As(err, &field) {
		p.refuseFields(w, r, http.StatusBadRequest, []fields.Problem{field.told})
		return
	}
	what := notReadable
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		what = tooLong
		if saysJSON(r) {
			what.status, what.bare = http.StatusRequestEntityTooLarge, "too long: 64 KB may be sent"
		}
	case errors.Is(err, errNotJSON):
		what.bare = "send one JSON object with simple fields"
	}
	p.refuse(w, r, sent, what)
}

// The front door of the hosted service answers for a form or a waitlist before the handler
// of either is there: at an address that nobody has, and when it can't be told or opened
// whose it is. waitlist says which of the two was posted to.

// unavailable is notStored for a post that may well be taken a moment later.
var unavailable = turnedAway{status: http.StatusServiceUnavailable, icon: notStored.icon, title: notStored.title,
	advice: notStored.advice, error: notStored.error}

// Gone answers as the handler does for one that is not there.
func (p VisitorPages) Gone(w http.ResponseWriter, r *http.Request, waitlist bool) {
	if waitlist {
		p.refuse(w, r, aSignup, waitlistGone)
		return
	}
	p.refuse(w, r, aMessage, formGone)
}

// Closed answers a post to a form or a waitlist that takes nothing for now. It doesn't say why.
func (p VisitorPages) Closed(w http.ResponseWriter, r *http.Request, waitlist bool) {
	what := turnedAway{status: http.StatusForbidden, icon: "prohibit", title: "This form is closed", advice: whenGone, error: "form is closed"}
	if waitlist {
		what.title, what.error = "This list is closed", "waitlist is closed"
	}
	p.refuse(w, r, sentTo(waitlist), what)
}

// Unavailable answers a post that nothing could be done with: it was not taken.
func (p VisitorPages) Unavailable(w http.ResponseWriter, r *http.Request, waitlist bool) {
	p.refuse(w, r, sentTo(waitlist), unavailable)
}

// TooManyPosts is TooMany for an address that no handler answers.
func (p VisitorPages) TooManyPosts(w http.ResponseWriter, r *http.Request, waitlist bool) {
	p.refuse(w, r, sentTo(waitlist), tooMany)
}

func sentTo(waitlist bool) string {
	if waitlist {
		return aSignup
	}
	return aMessage
}

// TooMany answers a visitor who posts to a form too often.
func (h *SubmitHandler) TooMany(w http.ResponseWriter, r *http.Request) {
	h.Pages.refuse(w, r, aMessage, tooMany)
}

// TooMany answers a visitor who signs up too often.
func (h *WaitlistSubmitHandler) TooMany(w http.ResponseWriter, r *http.Request) {
	h.Pages.refuse(w, r, aSignup, tooMany)
}

// TooManyForAProgram answers who asks too often at an address for programs.
func TooManyForAProgram(w http.ResponseWriter, r *http.Request) {
	if asksForJSON(r) {
		writeJSON(w, tooMany.status, map[string]string{"error": tooMany.error})
		return
	}
	http.Error(w, "Too many requests", tooMany.status)
}
