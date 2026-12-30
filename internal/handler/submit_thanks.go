package handler

import (
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/go-chi/chi/v5"
)

// The page of thanks of a form, with its freebie where the visitor has the key of one, and the
// file of it.

// ThanksStore is what that page needs from storage.
type ThanksStore interface {
	GetForm(id string) (store.Form, error)
	Freebie(form string) (store.Freebie, error)
	Gift(form, key string) (store.Gift, error)
	GiftOf(submissionID string) (store.Gift, error)
	Runs(submissionID string) ([]store.Run, error)
	HasByAnother(submissionID string, now time.Time) (bool, error)
	FreebieFile(f store.Freebie, into io.Writer) error
}

// ThanksHandler shows it.
type ThanksHandler struct {
	// Work is the whole program's: its stop ends the downloads.
	Work   *underway.Work
	Store  ThanksStore
	Pages  VisitorPages
	Limits Limits
	// Plan is what the plan is asked, on the hosted service: nil on an install.
	Plan PlanAsked
	// Mails says that there is a mail server.
	Mails bool
}

// The words of the page.
const (
	cameThrough = "Thanks, that came through"
	hereItIs    = "Here is your freebie."
)

// thanksPage is what thanks.html shows.
type thanksPage struct {
	AssetVer, Icon, Title, Text string
	Words                       []Piece
	Gift                        *giftShown
	MadeWith                    bool // our name stands below
}

// giftShown is the freebie on that page.
type giftShown struct {
	Icon, Name, Says, To, Button, ButtonIcon string
	Away                                     bool // the button leads off this site
}

// giftCard is the freebie as the page shows it, with file where a file is fetched.
func giftCard(f store.Freebie, file string) *giftShown {
	if f.Link == "" {
		return &giftShown{Icon: "file", Name: f.Name, Says: freebie.Size(f.Size), To: file, Button: "Download", ButtonIcon: "download-simple"}
	}
	name := f.Name
	if name == "" {
		name = linkSays(f.Link)
	}
	return &giftShown{Icon: "link", Name: name, Says: linkSays(f.Link), To: f.Link, Button: "Open", ButtonIcon: "arrow-up-right", Away: true}
}

// thanksPath is the address of the page of thanks of a form, with the key of a freebie or none.
func thanksPath(form, key string) string {
	at := "/f/" + url.PathEscape(form) + "/thanks"
	if key != "" {
		at += "/" + url.PathEscape(key)
	}
	return at
}

// thanks sends the page. It may stand in a frame of a website, and is kept by nobody.
func (p VisitorPages) thanks(w http.ResponseWriter, status int, page thanksPage) {
	page.AssetVer, page.MadeWith = p.AssetVer, p.named()
	w.Header().Set("Cache-Control", "no-store")
	if err := writeVisitorPage(w, p.Templates, "thanks.html", status, page); err != nil {
		log.Printf("visitor page: %v", err)
		ErrorPage(w, p.Templates, "500.html", http.StatusInternalServerError, "Something went wrong", p.AssetVer, "")
	}
}

// What a visitor is told at an address of a page of thanks that gives none.

// ThanksGone answers for a form that is not there, whether it ever was or not.
func (p VisitorPages) ThanksGone(w http.ResponseWriter, _ *http.Request) {
	p.page(w, http.StatusNotFound, "question", "This page is not there", "Go back to the website and fill in the form there.")
}

// ThanksClosed answers for the page of thanks, and its file, of a form that is closed.
func (p VisitorPages) ThanksClosed(w http.ResponseWriter, _ *http.Request) {
	p.page(w, http.StatusForbidden, "prohibit", "This form is closed", "It does not accept messages right now.")
}

// ThanksUnavailable answers where it can't be told whose the form is.
func (p VisitorPages) ThanksUnavailable(w http.ResponseWriter, _ *http.Request) {
	p.page(w, http.StatusServiceUnavailable, "warning", "This page can't be shown right now", "Try again in a moment.")
}

// ThanksTooMany answers whoever asks too often for what is not there.
func (p VisitorPages) ThanksTooMany(w http.ResponseWriter, _ *http.Request) {
	p.page(w, http.StatusTooManyRequests, "warning", "This was asked for too often", "Try again in a moment.")
}

// plain is the page for whoever gets nothing: held, trapped, waiting, with a key that nobody
// has, or with none.
func (p VisitorPages) plain(w http.ResponseWriter) {
	p.thanks(w, http.StatusOK, thanksPage{Icon: "check-circle", Title: cameThrough, Text: "You can close this page."})
}

// What has become of what a key opens.
type opened int

const (
	nothingGiven opened = iota // the plain page
	runOut                     // 30 days are over
	takenBack                  // removed, or one that nobody is given
	given
)

// open is what the key of a request opens of its form.
func (h *ThanksHandler) open(form, key string) (is opened, g store.Gift, f store.Freebie, err error) {
	if key == "" {
		return nothingGiven, g, f, nil
	}
	g, err = h.Store.Gift(form, key)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nothingGiven, g, f, nil
	case err != nil:
		return 0, g, f, err
	case !h.Limits.Now().Before(g.Until):
		return runOut, g, f, nil
	}
	f, err = h.Store.Freebie(form)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return takenBack, g, f, nil
	case err != nil:
		return 0, g, f, err
	case !f.Gives(g):
		return takenBack, g, f, nil
	}
	return given, g, f, nil
}

// form is the form of a request. Where there is none to show, it has answered.
func (h *ThanksHandler) form(w http.ResponseWriter, r *http.Request) (id string, ok bool) {
	id = chi.URLParam(r, "formID")
	_, err := h.Store.GetForm(id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.Pages.ThanksGone(w, r)
	case err != nil:
		log.Printf("thanks page: %s: %v", logline.ID(id), err)
		h.Pages.ThanksUnavailable(w, r)
	default:
		return id, true
	}
	return "", false
}

// Page shows the page of thanks.
func (h *ThanksHandler) Page(w http.ResponseWriter, r *http.Request) {
	id, ok := h.form(w, r)
	if !ok {
		return
	}
	key := chi.URLParam(r, "key")
	is, g, f, err := h.open(id, key)
	if err != nil {
		// Never as gone: it may be there.
		log.Printf("thanks page: %s: %v", logline.ID(id), err)
		h.Pages.ThanksUnavailable(w, r)
		return
	}
	switch is {
	case nothingGiven:
		h.Pages.plain(w)
	case runOut:
		h.Pages.thanks(w, http.StatusOK, thanksPage{Icon: "warning", Title: "This link has run out", Text: "Fill in the form again to get it."})
	case takenBack:
		h.Pages.thanks(w, http.StatusOK, thanksPage{Icon: "prohibit", Title: "This is no longer given"})
	case given:
		page := thanksPage{Icon: "check-circle", Title: cameThrough, Text: hereItIs, Gift: giftCard(f, thanksPath(id, key)+"/file")}
		if h.emailed(g) {
			page.Words = []Piece{{Text: " We also send it to "}, {Text: g.Email, Strong: true}, {Text: "."}}
		}
		h.Pages.thanks(w, http.StatusOK, page)
	}
}

// emailed says whether an email with the freebie is on its way or went out, on the page after
// sending. Where that can't be told, nothing is said of one.
func (h *ThanksHandler) emailed(g store.Gift) bool {
	if !h.Mails || g.Email == "" {
		return false
	}
	// The key of an email goes with it to whoever it is sent on to, so its page names nobody
	// (design E69).
	page, err := h.Store.GiftOf(g.SubmissionID)
	if logged("thanks page: the key of the page", err) || page.Key != g.Key {
		return false
	}
	if !isNil(h.Plan) {
		room, err := h.Plan.Room(plan.Emails)
		if logged("thanks page: emails", err) || room.Full() {
			return false
		}
	}
	all, err := h.Store.Runs(g.SubmissionID)
	if logged("thanks page: the email", err) {
		return false
	}
	for _, run := range all {
		if run.StepID == string(store.StepFreebie) {
			// One that was left out for an earlier email has it by that one, unless that one
			// came to nothing since.
			if run.Why == store.WhyHasIt {
				has, err := h.Store.HasByAnother(g.SubmissionID, h.Limits.Now())
				return !logged("thanks page: the earlier email", err) && has
			}
			return run.State == store.RunWaits || run.State == store.RunIsDone
		}
	}
	return false
}

// longestDownload is how long one may take in all. A slow phone has the largest file in less.
// One of which nothing is taken is ended long before (stop.go).
const longestDownload = time.Hour

var errCut = errors.New("the download is ended")

// bounded says between two pieces of a download whether it goes on, and ends it at a stop, also
// while a piece waits for its reader. over is for when the download is.
func (h *ThanksHandler) bounded(w http.ResponseWriter) (until func() error, over func()) {
	began := time.Now()
	until = func() error {
		if h.Work.Stopped() || time.Since(began) >= longestDownload {
			return errCut
		}
		return nil
	}
	done, gone := make(chan struct{}), make(chan struct{})
	takeBack := h.Work.AtStop("download", func() {
		defer close(gone)
		// Again and again: each new piece sets a deadline of its own.
		to := http.NewResponseController(w)
		for {
			if err := to.SetWriteDeadline(time.Now()); err != nil {
				return
			}
			select {
			case <-done:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	})
	return until, func() {
		close(done)
		if !takeBack() {
			<-gone // the response is not to be touched once the request is over
		}
	}
}

// File gives the file of a freebie to whoever has a key that works.
func (h *ThanksHandler) File(w http.ResponseWriter, r *http.Request) {
	id, ok := h.form(w, r)
	if !ok {
		return
	}
	is, _, f, err := h.open(id, chi.URLParam(r, "key"))
	if err == nil && is == given && f.Link == "" {
		until, over := h.bounded(w)
		defer over()
		write := h.Store.FreebieFile
		if r.Method == http.MethodHead {
			write = firstPiece(write)
		}
		err = sendFile(w, f, write, until)
		if err == nil {
			return
		}
	}
	if err != nil && !errors.Is(err, errProgram) {
		log.Printf("thanks page: the file of %s: %v", logline.ID(id), err)
		h.Pages.ThanksUnavailable(w, r)
		return
	}
	h.Pages.page(w, http.StatusNotFound, "question", "There is no file here", "Fill in the form again to get it.")
}

// errAsked ends the reading of a file that is only asked about.
var errAsked = errors.New("only asked about")

// firstPiece reads of a file what tells the heads of its answer, and no more: whoever asks with
// HEAD is told them, and no file is read through for that.
func firstPiece(read func(store.Freebie, io.Writer) error) func(store.Freebie, io.Writer) error {
	return func(f store.Freebie, into io.Writer) error {
		err := read(f, askedAbout{into})
		if errors.Is(err, errAsked) {
			return nil
		}
		return err
	}
}

// askedAbout takes one piece of a file.
type askedAbout struct{ into io.Writer }

func (a askedAbout) Write(p []byte) (int, error) {
	n, err := a.into.Write(p)
	if err == nil {
		err = errAsked
	}
	return n, err
}
