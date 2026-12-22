package handler

import (
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/store"
)

// What somebody is told who filled in a form on a website of an owner, when
// their message or sign-up is not taken. They have never heard of the product:
// the page has no name of it, no link and no word about why.

// VisitorPages is what makes the page such a visitor gets.
type VisitorPages struct {
	Templates map[string]*template.Template
	AssetVer  string
}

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
}

const goBack = "Use your browser's Back button to return to what you typed, "

var (
	formGone = turnedAway{status: http.StatusNotFound, icon: "question", title: "This form is no longer here",
		advice: "If you can, tell the owner of the website.", error: "form not found"}
	waitlistGone = turnedAway{status: http.StatusNotFound, icon: "question", title: "This list is no longer here",
		advice: "If you can, tell the owner of the website.", error: "waitlist not found"}
	notStored = turnedAway{status: http.StatusInternalServerError, icon: "warning", title: "Something went wrong",
		advice: goBack + "then try again in a moment.", error: "internal error"}
	storeBusy = turnedAway{status: http.StatusServiceUnavailable, icon: "warning", title: "Busy right now",
		advice: goBack + "wait a moment and try again.", error: "busy, try again"}
	tooMany = turnedAway{status: http.StatusTooManyRequests, icon: "warning", title: "Too many tries",
		advice: goBack + "wait a minute and try again.", error: "too many requests"}
	tooLong = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "That was too long",
		advice: goBack + "make it shorter and send it again.", bare: "bad request"}
	notReadable = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "The form could not be read",
		advice: goBack + "and send it again. If this happens again, tell the owner of the website.", bare: "bad request"}
	// noFields is a post with nothing in it that can be read, which may well be
	// the website's doing: it never says that the visitor left it empty.
	noFields = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "Nothing could be read",
		advice: "Nothing in this form could be read. Please tell the owner of the website. " +
			"Your browser's Back button returns to the form.", bare: "no form data"}
	badAddress = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "Check the email address",
		advice: goBack + "correct the email address and send it again.", bare: "invalid email"}
	noAddress = turnedAway{status: http.StatusBadRequest, icon: "warning", title: "An email address is needed",
		advice: goBack + "fill in your email address and send it again.", bare: "email is required"}
)

// wantsJSON says whether a program asks. Everybody else is somebody with a
// browser.
func wantsJSON(r *http.Request) bool {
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
		w.Header().Set("Retry-After", "30")
	}
	if wantsJSON(r) {
		if what.bare != "" {
			http.Error(w, what.bare, what.status)
			return
		}
		writeJSON(w, what.status, map[string]string{"error": what.error})
		return
	}
	text := "Your " + sent + " was not sent. " + what.advice
	err := WritePage(w, p.Templates["form_gone.html"], "form_gone.html", what.status,
		map[string]any{"AssetVer": p.AssetVer, "Icon": what.icon, "Title": what.title, "Text": text})
	if err != nil {
		log.Printf("visitor page: %v", err)
		http.Error(w, what.title+". "+text, what.status)
	}
}

// failed answers a post that the store did not take.
func (p VisitorPages) failed(w http.ResponseWriter, r *http.Request, sent string, err error) {
	what := notStored
	if store.Busy(err) {
		what = storeBusy
	}
	p.refuse(w, r, sent, what)
}

// unread answers a post that r.ParseForm can't read.
func (p VisitorPages) unread(w http.ResponseWriter, r *http.Request, sent string, err error) {
	what := notReadable
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		what = tooLong
	}
	p.refuse(w, r, sent, what)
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
	if wantsJSON(r) {
		writeJSON(w, tooMany.status, map[string]string{"error": tooMany.error})
		return
	}
	http.Error(w, "Too many requests", tooMany.status)
}
