package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
)

// The page of Twenty: connecting it, what is connected, and what was missed (twenty_step.go has
// the step of a form).

const (
	// askTime is how long a page waits for Twenty, its turn to ask among it.
	askTime = 30 * time.Second
	// The most that an address and a key are long.
	longestAddress, longestKey = 2000, 8000
)

// twentyData is twenty.html.
type twentyData struct {
	PageData
	mistakes
	Back   string // the id of the form that one came from, or ""
	Closed bool   // Twenty is not in the plan
	Box    map[string]any
	Notice map[string]any
	// Connect says that the form to connect is shown, Again that it asks for a new key alone.
	Connect, Again bool
	Address        string
	Lost           string // why nothing is saved
	// Connected is set where a connection that holds is shown.
	Connected    bool
	Since, Until string
	UsedBy       string
	Asks         Question
	Missed, Try  string
}

// AllActions is where the button at the top leads.
func (d twentyData) AllActions() string {
	if d.Back == "" {
		return d.Root + "/admin/forms"
	}
	return d.Root + "/admin/forms/" + d.Back + afterSection
}

// featuredTwenty says whether the plan has Twenty, as far as it can be read.
func (h *AdminHandler) featuredTwenty() bool {
	of, is := h.Limits.(Featured)
	if !is {
		return true
	}
	has, known := of.Feature(plan.Twenty)
	return has || !known
}

// twentyBox says whether Twenty is closed to the organization, which does not have it in its
// plan, and gives what says so, for whoever may see the plan. A plan that can't be read is neither
// yes nor no, and nothing is said of it.
func (h *AdminHandler) twentyBox(r *http.Request) (box map[string]any, closed bool) {
	box, in, err := h.NotInPlan(r, plan.Twenty)
	if err != nil {
		log.Printf("twenty: plan: %v", err)
	}
	return box, !in && (err == nil || box != nil)
}

// twentyAt is the address of the page of Twenty.
func (h *AdminHandler) twentyAt() string { return h.Root + "/admin/twenty" }

// formNamed is the id where it is that of a form, and "" otherwise.
func (h *AdminHandler) formNamed(id string) string {
	if id == "" {
		return ""
	}
	form, err := h.Store.GetForm(id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("twenty: form %s: %v", logline.ID(id), err)
		}
		return ""
	}
	return form.ID
}

// TwentyPage shows whether Twenty is connected.
func (h *AdminHandler) TwentyPage(w http.ResponseWriter, r *http.Request) {
	data, conn, there, ok := h.twentyView(w, r, h.formNamed(r.URL.Query().Get("form")))
	if !ok {
		return
	}
	switch {
	case data.Closed && there:
		h.shownConnected(&data, conn)
	case data.Closed:
	case !there:
		data.Connect, data.Address = true, cloudOfTwenty
	case !conn.LostAt.IsZero():
		h.keyForm(&data, conn)
	default:
		h.shownConnected(&data, conn)
		n, err := h.Store.Missed(store.StepTwenty)
		switch {
		case err != nil:
			log.Printf("twenty: missed: %v", err)
			data.Degraded = true
		case n == 1:
			data.Missed, data.Try = fmt.Sprintf(missedOne, n), fmt.Sprintf(tryMissedOne, n)
		case n > 1:
			data.Missed, data.Try = fmt.Sprintf(missedMany, n), fmt.Sprintf(tryMissedMany, n)
		}
	}
	h.Render(w, "twenty.html", data)
}

func (h *AdminHandler) twentyView(w http.ResponseWriter, r *http.Request, back string) (data twentyData, conn store.Connection, there, ok bool) {
	conn, there, err := h.Store.Connection(store.StepTwenty)
	if err != nil {
		h.Broke(w, fmt.Errorf("twenty: %w", err))
		return data, conn, false, false
	}
	data = twentyData{PageData: h.Shell(w, r, twentyTitle, "forms"), Back: back}
	data.Box, data.Closed = h.twentyBox(r)
	return data, conn, there, true
}

func (h *AdminHandler) shownConnected(data *twentyData, conn store.Connection) {
	now := h.Limits.Now()
	data.Connected, data.Since = true, DaySince(conn.Since, now)
	if !conn.KeyUntil.IsZero() {
		data.Until = DaySince(conn.KeyUntil, now)
	}
	names, err := h.Store.FormsWithStep(store.StepTwenty)
	if err != nil {
		log.Printf("twenty: forms: %v", err)
		data.Degraded = true
		return
	}
	data.UsedBy = strings.Join(names, ", ")
	data.Asks = disconnectQuestion(names)
}

// keyForm is the page with the field for a new key alone: that the one before was lost, where it
// was, and what Disconnect asks in its box. The page after a mistake is this page too.
func (h *AdminHandler) keyForm(data *twentyData, conn store.Connection) {
	h.shownConnected(data, conn) // for what Disconnect asks
	data.Connect, data.Again, data.Connected = true, true, false
	if !conn.LostAt.IsZero() {
		data.Lost = twenty.KeyLost + lostNotice
	}
}

// twentyAddress is an address as it is stored: without blanks around it and without a path. wrong
// says why it is none.
func (h *AdminHandler) twentyAddress(typed string) (address, wrong string) {
	trimmed := strings.TrimSpace(typed)
	switch {
	case trimmed == "":
		return "", noTwentyAddress
	case len(trimmed) > longestAddress:
		return "", notWebAddress
	case !strings.Contains(trimmed, "://"):
		return "", noHTTPS
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" ||
		strings.ContainsFunc(u.Host, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(".-_[]:", r)
		}) {
		return "", notWebAddress
	}
	if h.Hosted && u.Scheme != "https" {
		return "", noHTTPS
	}
	address = u.Scheme + "://" + strings.ToLower(u.Host)
	if h.Judge != nil && errors.Is(h.Judge(address, true), reach.ErrRefused) {
		return "", insideAddress
	}
	return address, ""
}

// twentyKey is a key without the blanks that came along, and why it is none.
func twentyKey(typed string) (key, wrong string) {
	key = strings.TrimSpace(typed)
	switch {
	case key == "":
		return "", noTwentyKey
	case len(key) > longestKey || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }):
		return "", notAKey
	}
	return key, ""
}

// ConnectTwenty asks Twenty whether the key holds, and saves the two only then.
func (h *AdminHandler) ConnectTwenty(w http.ResponseWriter, r *http.Request) {
	data, conn, there, ok := h.twentyView(w, r, h.formNamed(r.PostFormValue("form")))
	if !ok {
		return
	}
	if data.Closed {
		if there {
			h.shownConnected(&data, conn)
		}
		h.Render(w, "twenty.html", data)
		return
	}
	// The page with the field for a new key alone, and Twenty was disconnected since it was
	// opened: there is no address to stay, so it is the page as it is now.
	if !there && !r.PostForm.Has("address") {
		data.Connect, data.Address = true, cloudOfTwenty
		data.mistakes = mistakes{{"address", goneMeanwhile}} // said at the field that has come
		h.Render(w, "twenty.html", data)
		return
	}
	// The form for a new key has no address: the one that is stored stays.
	if r.PostForm.Has("address") {
		data.Connect = true
	} else {
		h.keyForm(&data, conn)
	}
	data.Address = r.PostFormValue("address")
	typed := data.Address
	if data.Again {
		typed = conn.Address
	}
	address, badAddress := h.twentyAddress(typed)
	key, badKey := twentyKey(r.PostFormValue("key"))
	switch {
	case badAddress != "" && data.Again:
		data.mistakes = mistakes{{"key", badAddress}}
	case badAddress != "":
		data.mistakes = mistakes{{"address", badAddress}}
	case badKey != "":
		data.mistakes = mistakes{{"key", badKey}}
	default:
		field, words := "key", ""
		// Each look at an address counts as a test, where those are limited.
		if h.MayTest != nil {
			words = h.MayTest()
		}
		if words == "" {
			field, words = h.checkTwenty(r.Context(), address, key)
		}
		if words != "" {
			if data.Again {
				field = "key"
			}
			data.mistakes = mistakes{{field, words}}
		}
	}
	if len(data.mistakes) > 0 {
		h.Render(w, "twenty.html", data)
		return
	}
	err := h.Store.Connect(store.Connection{Kind: store.StepTwenty, Address: address, Key: key,
		KeyUntil: twenty.Until(key), Since: h.Limits.Now()})
	if err != nil {
		log.Printf("twenty: %v", err)
		data.Notice = map[string]any{"Kind": "error", "Text": notSaved}
		h.send(w, "twenty.html", "base", http.StatusInternalServerError, data)
		return
	}
	h.tell(w, "success", connectedNow)
	http.Redirect(w, r, h.connectedAt(data.Back), http.StatusFound)
}

// connectedAt is where one goes on after connecting: to what goes where of the form that one came
// from, to its step where it has one, or else to the page of Twenty.
func (h *AdminHandler) connectedAt(form string) string {
	if form == "" {
		return h.twentyAt()
	}
	at := h.Root + "/admin/forms/" + form + afterSection
	all, err := h.Store.Steps(form)
	if err != nil {
		log.Printf("twenty: steps of %s: %v", logline.ID(form), err)
		return at
	}
	for _, one := range all {
		if one.Kind == store.StepTwenty {
			return at + "/" + one.ID
		}
	}
	return at + "/new/" + string(store.StepTwenty) + "?connected=1"
}

// twentyFailed is what a page says of a call to Twenty that failed: of a right that the key lacks,
// and of an address that is not called, the words that a run keeps. A key that does not hold is
// each caller's own to say.
func twentyFailed(what string, err error) (words string) {
	var slow twenty.SlowDown
	if errors.As(err, &slow) {
		return slowedDown
	}
	if errors.Is(err, twenty.ErrMayNot) || errors.Is(err, reach.ErrRefused) {
		return twenty.Said(err) + "."
	}
	log.Printf("twenty: %s: %v", what, err)
	return twentyAway
}

// checkTwenty says why an address and a key are not saved, and at which field. Nothing is written
// to Twenty.
func (h *AdminHandler) checkTwenty(ctx context.Context, address, key string) (field, words string) {
	ctx, done := context.WithTimeout(ctx, askTime)
	defer done()
	rights, err := h.Turns.Client(address, key, h.Limits.Now).Check(ctx)
	var slow twenty.SlowDown
	switch {
	case errors.Is(err, twenty.ErrLost):
		return "key", keyNotTaken
	case errors.As(err, &slow), errors.Is(err, twenty.ErrMayNot):
		return "key", twentyFailed("connect", err)
	case errors.Is(err, reach.ErrRefused):
		return "address", twentyFailed("connect", err)
	case err != nil:
		log.Printf("twenty: connect: %v", err)
		return "address", noTwentyThere
	}
	if version, old := twenty.TooOld(rights.Version); old {
		return "address", fmt.Sprintf(tooOld, version, twenty.Oldest)
	}
	if len(rights.Unread) > 0 {
		return "key", fmt.Sprintf(mayNotSee, sqlfile.List(rights.Unread))
	}
	return "", ""
}

// DisconnectTwenty takes the key away, once it is asked about. The steps stay.
func (h *AdminHandler) DisconnectTwenty(w http.ResponseWriter, r *http.Request) {
	if Unasked(r) {
		names, err := h.Store.FormsWithStep(store.StepTwenty)
		if err != nil {
			h.Broke(w, fmt.Errorf("disconnect twenty: %w", err))
			return
		}
		data := AskData{PageData: h.Shell(w, r, disconnectTitle, "forms"), Question: disconnectQuestion(names),
			Below: "twenty/disconnect", Back: "twenty"}
		h.Render(w, "ask.html", data)
		return
	}
	if err := h.Store.Disconnect(store.StepTwenty); err != nil {
		log.Printf("twenty: %v", err)
		h.tell(w, "error", notSaved)
	} else {
		h.tell(w, "success", disconnected)
	}
	http.Redirect(w, r, h.twentyAt(), http.StatusFound)
}

// disconnectQuestion is what is asked before the key goes, naming the forms that save people.
func disconnectQuestion(forms []string) Question {
	text := disconnectAsks
	if len(forms) > 0 {
		text += fmt.Sprintf(disconnectKeeps, strings.Join(forms, ", "))
	}
	return Question{Title: disconnectTitle, Text: text, Yes: "Disconnect"}
}

// TryAllAgain tries every run of Twenty that failed, once each.
func (h *AdminHandler) TryAllAgain(w http.ResponseWriter, r *http.Request) {
	defer http.Redirect(w, r, h.twentyAt(), http.StatusFound)
	conn, there, err := h.Store.Connection(store.StepTwenty)
	if err != nil {
		log.Printf("twenty: %v", err)
		h.tell(w, "error", notTriedAway)
		return
	}
	if !there || !conn.LostAt.IsZero() || !h.featuredTwenty() {
		return // the page says what stands in the way
	}
	// Noted before they wait again, so that a start after a stop finds them.
	defer noteTries(h.Limits)()
	n, err := h.Store.TryMissed(store.StepTwenty)
	switch {
	case err != nil:
		log.Printf("twenty: %v", err)
		h.tell(w, "error", notTriedAway)
	case n == 0:
		h.tell(w, "success", noneToTry)
	default:
		h.tell(w, "success", triesNow)
		if err := h.Runner.Due(h.Limits.Now()); err != nil {
			log.Printf("twenty: steps that are due: %v", err) // the next look does them
		}
	}
}
