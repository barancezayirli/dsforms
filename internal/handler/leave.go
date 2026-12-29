package handler

// The address by which somebody leaves a waitlist, and comes back (ACT-R20, ACT-AC43 to
// AC46): what the link in the foot of an email opens, and what the button of a mail program
// posts to (RFC 8058 §3.2). Whoever has the key can do both, so it is in no log line.

import (
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/store"
)

// LeaveStore is what the address to leave by needs from storage.
type LeaveStore interface {
	GetWaitlist(id string) (store.Waitlist, error)
	Linked(waitlistID, key string) (store.WaitlistEntry, error)
	Leave(waitlistID, key string, now time.Time) error
	JoinAgain(waitlistID, key string) error
}

// The states of the page to leave by, which leave.html draws (public.unsubscribe).
const (
	LeaveAsks  = "ask"  // with the button that leaves
	LeaveDone  = "left" // with the address, and the button that joins again
	LeaveBack  = "back" // on the list again
	LeaveNoOne = "dead" // a link of nobody, whatever is wrong with it
)

// What the buttons of the page post: the field and its two values.
const (
	LeaveField = "do"
	LeaveGo    = "leave"
	LeaveJoin  = "join"
)

// LeavePage is what leave.html is given.
type LeavePage struct {
	AssetVer string
	State    string
	List     string // the waitlist's name
	Email    string // of who has left alone: the question names nobody
	From     string // the organization, on the hosted service; "" on an install
	Named    bool   // our mark stands above the page, and our name in the tab
}

// Asks says that the page has the button that leaves, and Left the one that joins again.
func (p LeavePage) Asks() bool { return p.State == LeaveAsks }
func (p LeavePage) Left() bool { return p.State == LeaveDone }

// Icon, Heading and Words are what the card of the page says.
func (p LeavePage) Icon() string {
	switch p.State {
	case LeaveAsks:
		return "envelope-simple"
	case LeaveNoOne:
		return "question"
	}
	return "check-circle"
}

func (p LeavePage) Heading() string {
	switch p.State {
	case LeaveAsks:
		return "Leave this list?"
	case LeaveDone:
		return "You have left the list"
	case LeaveBack:
		return "You are back on the list"
	}
	return "This link does not work"
}

func (p LeavePage) Words() []Piece {
	switch p.State {
	case LeaveAsks:
		from := "."
		if p.From != "" {
			from = " from " + Isolate(p.From) + "."
		}
		return []Piece{{Text: "You get no more emails about "}, {Text: Isolate(p.List), Strong: true}, {Text: from}}
	case LeaveDone:
		return []Piece{{Text: p.Email, Strong: true}, {Text: " gets no more emails about " + Isolate(p.List) + "."}}
	case LeaveBack:
		// Nothing is drawn for this one: the list is named, and no sentence is made up.
		return []Piece{{Text: Isolate(p.List), Strong: true}}
	}
	return []Piece{{Text: "Open it again from the newest email. If it still fails, ask the people who sent it to take you off."}}
}

// LeaveHandler answers GET, HEAD and POST at /w/{waitlistID}/leave/{key}.
type LeaveHandler struct {
	Store LeaveStore
	Pages VisitorPages
	// Unknown counts, by where it comes from, what asks for a link that nobody has. A link
	// that somebody has costs nothing: a mail provider leaves for many from few addresses.
	Unknown *ratelimit.Limiter
	From    func() (string, error) // the organization's name; nil on an install
}

// mostOfALeave is more than either kind of post needs.
const mostOfALeave = 4 << 10

func (h *LeaveHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	leaveHeaders(w)
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	id, key := chi.URLParam(r, "waitlistID"), chi.URLParam(r, "key")
	list, err := h.Store.GetWaitlist(id)
	var who store.WaitlistEntry
	if err == nil {
		who, err = h.Store.Linked(id, key)
	}
	if h.answered(w, r, id, err) {
		return
	}
	page := LeavePage{State: LeaveAsks, List: list.Name}
	if !who.LeftAt.IsZero() {
		page.State, page.Email = LeaveDone, who.Email
	}
	if r.Method != http.MethodPost {
		h.show(w, id, http.StatusOK, page)
		return
	}
	do, ok := posts(w, r)
	switch {
	case !ok:
		h.say(w, http.StatusBadRequest, "This could not be read", "Open the link again and use its button.")
	case do == LeaveJoin:
		if h.answered(w, r, id, h.Store.JoinAgain(id, key)) {
			return
		}
		page.State, page.Email = LeaveBack, who.Email
		h.show(w, id, http.StatusOK, page)
	default:
		if h.answered(w, r, id, h.Store.Leave(id, key, time.Now())) {
			return
		}
		if do == oneClick {
			// No question, no cookie, no other address (RFC 8058 §3.1).
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			if _, err := io.WriteString(w, "Done.\n"); err != nil {
				log.Printf("leave a waitlist: %v", err)
			}
			return
		}
		page.State, page.Email = LeaveDone, who.Email
		h.show(w, id, http.StatusOK, page)
	}
}

// oneClick is what posts says of the post of a mail program.
const oneClick = "one click"

// posts is what a post asks for: LeaveGo or LeaveJoin from our page, or oneClick from a mail
// program, in either way of writing a form. false is anything else, also what is too long.
// Only the body counts, never what the address says.
func posts(w http.ResponseWriter, r *http.Request) (do string, ok bool) {
	// The front door of the hosted service may have read the body already, with the larger
	// limits of a form: so what it gave is measured too.
	if r.ContentLength > mostOfALeave {
		return "", false
	}
	r.Body = http.MaxBytesReader(w, r.Body, mostOfALeave)
	if _, err := readPost(w, r); err != nil {
		return "", false
	}
	long := 0
	for name, values := range r.PostForm {
		for _, v := range values {
			long += len(name) + len(v)
		}
	}
	switch {
	case long > mostOfALeave:
	case r.PostForm.Get("List-Unsubscribe") == "One-Click":
		return oneClick, true
	case r.PostForm.Get(LeaveField) == LeaveGo, r.PostForm.Get(LeaveField) == LeaveJoin:
		return r.PostForm.Get(LeaveField), true
	}
	return "", false
}

// answered answers what the store refused, and says whether it did. What can't be stored is
// never said to be done: a mail program tries again later.
func (h *LeaveHandler) answered(w http.ResponseWriter, r *http.Request, id string, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrNotFound):
		if !h.Unknown.Allow(CountedAs(r)) {
			h.TooMany(w, r)
			return true
		}
		h.Nobody(w, r)
	default:
		log.Printf("leave a waitlist %s: %v", logline.ID(id), err)
		h.Unavailable(w, r)
	}
	return true
}

// Nobody answers a link that nobody has. The front door of the hosted service answers with it
// too, and with the two below, so that a list that is nobody's looks no different.
func (h *LeaveHandler) Nobody(w http.ResponseWriter, r *http.Request) {
	leaveHeaders(w)
	h.show(w, "", http.StatusNotFound, LeavePage{State: LeaveNoOne})
}

// TooMany answers who has asked for too many links that nobody has.
func (h *LeaveHandler) TooMany(w http.ResponseWriter, _ *http.Request) {
	leaveHeaders(w)
	h.say(w, http.StatusTooManyRequests, "Too many tries", "Wait a minute, then open the link again.")
}

// Unavailable answers when nothing could be done: it was not.
func (h *LeaveHandler) Unavailable(w http.ResponseWriter, _ *http.Request) {
	leaveHeaders(w)
	w.Header().Set("Retry-After", auth.RetryAfter)
	h.say(w, http.StatusServiceUnavailable, "That did not work", "Nothing changed. Try again in a moment.")
}

// say sends what went wrong on the page of a form that is gone, which unlike there goes in
// no frame.
func (h *LeaveHandler) say(w http.ResponseWriter, status int, title, text string) {
	err := WritePage(w, h.Pages.Templates["form_gone.html"], "form_gone.html", status,
		map[string]any{"AssetVer": h.Pages.AssetVer, "Icon": "question", "Title": title, "Text": text})
	if err != nil {
		log.Printf("visitor page: %v", err)
		http.Error(w, title+". "+text, status)
	}
}

// leaveHeaders keeps the address, which has the key, with its person.
func leaveHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
}

// show sends the page, or its words alone when it can't be made.
func (h *LeaveHandler) show(w http.ResponseWriter, id string, status int, page LeavePage) {
	page.AssetVer = h.Pages.AssetVer
	if page.State == LeaveNoOne {
		page.Named = h.Pages.goneNamed()
	} else {
		page.Named = h.Pages.named()
	}
	if h.From != nil && page.State != LeaveNoOne {
		from, err := h.From()
		if err != nil {
			log.Printf("leave a waitlist %s: the organization: %v", logline.ID(id), err)
		}
		page.From = from
	}
	if err := WritePage(w, h.Pages.Templates["leave.html"], "leave.html", status, page); err != nil {
		log.Printf("visitor page: %v", err)
		ErrorPage(w, h.Pages.Templates, "500.html", http.StatusInternalServerError, "Something went wrong", h.Pages.AssetVer, "")
	}
}
