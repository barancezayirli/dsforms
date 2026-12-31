package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/screen"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Notifier sends notifications for form submissions.
type Notifier interface {
	SendNotification(form store.Form, sub store.Submission) error
}

// WebhookSender sends webhook notifications.
type WebhookSender interface {
	Send(form store.Form, sub store.Submission) error
}

func emails(n Notifier, form store.Form) bool { return form.EmailTo != "" && n != nil }

func chats(wh WebhookSender, form store.Form) bool { return form.WebhookURL != "" && wh != nil }

// The kinds of what goes out about a message, as underway counts them.
const (
	emailKind   = "email"
	webhookKind = "webhook"
)

// cutOff says that a send was ended by a stop.
func cutOff(err error) bool { return errors.Is(err, context.Canceled) }

// logUnsent logs why something was not sent. A send that a stop ended is counted
// instead: its error names the address, and the stop says how many it left.
func logUnsent(work *underway.Work, kind string, err error, format string, args ...any) {
	if cutOff(err) {
		work.GiveUp(kind)
		return
	}
	log.Printf(format, args...)
}

// SubmitStore is what the public submit endpoint needs from storage.
//
// This is the surface reachable from an unauthenticated request, so it is the
// one worth keeping smallest. It cannot enumerate forms, read a submission
// back, or touch users at all: it resolves the one form named in the URL, reads
// the rules, and writes a submission row.
//
// With that row a matched rule's hit counter goes up: the one thing besides the
// message that public traffic can change, without authentication.
type SubmitStore interface {
	GetForm(id string) (store.Form, error)
	Accepting(form string) (fields.Rules, string, error)
	ListFilterRules() ([]screen.Rule, error)
	TakeHeldSubmission(sub store.Submission, score, threshold int, signals []store.SpamSignal, a store.Allowance) (store.Outcome, error)
	runs.Data
	TakeSubmission(sub store.Submission, a store.Allowance) (store.Outcome, error)
	// Freebie and GiftOf say whether the form gives something, and what a message got of it.
	Freebie(form string) (store.Freebie, error)
	GiftOf(submissionID string) (store.Gift, error)
}

// SubmitHandler handles form submissions via POST /f/{formID}.
type SubmitHandler struct {
	// Sent says what the first try of a filled-in form got (store.GiftOfSent); nil says nothing.
	Sent     func(form, key string, data map[string]string) (store.Gift, error)
	Store    SubmitStore
	Limits   Limits
	Notifier Notifier
	Webhook  WebhookSender
	BaseURL  string
	Screener *screen.Screener
	Pages    VisitorPages
	Work     *underway.Work // counts what goes out

	// DefaultThreshold is the instance-wide spam threshold from config. A form
	// may override it; zero falls back to screen.DefaultThreshold.
	DefaultThreshold int

	// Runner does the steps of a message. nil is one that goes by Notifier and Webhook.
	Runner *runs.Runner
	own    runners
}

// effectiveThreshold resolves the score at which this form holds a submission:
// the form's own setting, else the instance default, else the package default.
// Zero means "unset" at every level — a literal threshold of zero would hold
// every submission ever received.
func (h *SubmitHandler) effectiveThreshold(form store.Form) int {
	if form.SpamThreshold > 0 {
		return form.SpamThreshold
	}
	if h.DefaultThreshold > 0 {
		return h.DefaultThreshold
	}
	return screen.DefaultThreshold
}

// internalFields lists form field names that are never stored in submission data. Saving a
// form's fields refuses them by the same list.
var internalFields = fields.Own

// Handle processes a form submission.
// Flow:
//  1. Look up form by ID → 404 if missing
//  2. Read the fields, however they were sent (see readPost)
//  3. Resolve the redirect once, before anything else can exit (see
//     redirectTarget)
//  4. Filter internal fields and the trap, and keep what the form accepts → else 422 where a
//     chosen field is not as it has to be (see accept). Only that goes on
//  5. Validate: an "email" field, if it isn't empty, must be a well-formed
//     address, and there is at most one → else 400. An empty one is then left out
//  6. Validate: data map must have ≥1 key → else 400
//  7. Honeypot: if the form's trap is filled in → succeed without judging or saving
//  8. Filter rules: allow → accept and skip scoring; block → hold on arrival
//  9. Otherwise score, plus repeat-IP; at or above the effective threshold → hold
//  10. Held submissions are stored with their breakdown and notify nobody
//  11. Otherwise save. Over the limit of its month it waits, and nothing is sent of it.
//     Else send email and webhook notifications async
//  12. Respond (JSON or redirect) — identical whether held, waiting or accepted
//
// The honeypot is checked after what a post is checked for, so that it changes no
// answer, and before the filter rules, not after as the design
// handoff specified: allow rules match on the submitted email field, which is
// attacker-controlled, so consulting them first would let a bot bypass the
// honeypot by naming an allowlisted address.
func (h *SubmitHandler) Handle(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "formID")
	form, err := h.Store.GetForm(formID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.Pages.refuse(w, r, aMessage, formGone)
			return
		}
		log.Printf("submit: failed to get form %s: %v", logline.ID(formID), err)
		h.Pages.failed(w, r, aMessage, err)
		return
	}

	files, err := readPost(w, r)
	if err != nil {
		log.Printf("submit: form %s parse error: %v", formID, err)
		h.Pages.unread(w, r, aMessage, err)
		return
	}

	// Resolved once, above the honeypot branch, so every way out of this handler
	// uses the same vetted destination. Computing it per branch is what let the
	// honeypot path keep returning the raw value.
	ip := ExtractIP(r)
	redirectURL := redirectTarget(r, "submit: form "+formID, form.Redirect, h.BaseURL, ip)

	next := h.nextFor(r, form)
	elsewhere := redirectURL != urlsafe.DefaultRedirect
	// Without a page of their own they land on the form's, which knows whose it is.
	if !elsewhere {
		redirectURL = thanksPath(formID, "")
	}
	got, ok := h.accept(w, r, form, files)
	if !ok {
		return
	}
	data := got.data

	// Both rejections below are logged for the same reason the honeypot drop is:
	// a site posting via fetch and checking only for a network error shows the
	// visitor a success message while the submission is gone. Without a log line
	// "I submitted and never heard back" has nothing to correlate against.
	// Field values are not logged, only the reason.
	if !h.Screener.SenderOK(data, got.files) || !h.Screener.DropEmptyAddress(data, got.posted) {
		log.Printf("submit: rejected submission for form %s from %s (invalid or ambiguous email field)", formID, logline.Address(ExtractIP(r)))
		h.Pages.refuse(w, r, aMessage, badAddress)
		return
	}

	if len(data) == 0 {
		log.Printf("submit: rejected submission for form %s from %s (no form data)", formID, logline.Address(ExtractIP(r)))
		h.Pages.refuse(w, r, aMessage, noFields)
		return
	}

	// Where the form gives something, every message is told of a page of thanks, so that
	// none can be told from another. The page has the freebie for the key of one that was
	// let in.
	gives := h.gives(formID)
	taken := func(key string) {
		if !gives {
			respondTaken(w, r, redirectURL, next, "")
			return
		}
		to := thanksPath(formID, key)
		if !elsewhere {
			respondTaken(w, r, to, next, h.BaseURL+to)
			return
		}
		respondTaken(w, r, redirectURL, next, h.BaseURL+to)
	}

	// Honeypot — drop without storing.
	//
	// This is the one drop left in this handler; everything else is now held for
	// review. It stays a drop because the honeypot catches the highest-volume
	// bot traffic and quarantining it would bury the queue it exists to keep
	// reviewable.
	if trapped(r, files, got.trap, "submit: dropped submission for form "+formID) {
		taken("")
		return
	}

	// Operator overrides beat the scorer in both directions. A failure to read
	// them is not fatal: fall through to scoring rather than refusing the
	// submission, since losing real mail is the worse error.
	rules, err := h.Store.ListFilterRules()
	if err != nil {
		log.Printf("submit: form %s: reading filter rules: %v", formID, err)
	}
	key := sentKey(r)
	in := screen.Input{
		Try:       tryOf(key, data),
		FormID:    formID,
		Fields:    data,
		Files:     got.named,
		Apart:     got.apart,
		Sender:    got.at,
		IP:        ip,
		Rules:     rules,
		Threshold: h.effectiveThreshold(form),
	}
	v := h.Screener.Decide(in)
	// The threshold comes back from the verdict, not from the local: Decide
	// clamps, and persisting the unclamped value would record a bar the
	// submission was never judged against.
	score, signals, held, threshold := v.Score, v.Signals, v.Hold, v.Threshold

	// The hit is counted by the store, with the message, so screening stays
	// pure.
	ruleID := ""
	if v.Matched {
		ruleID = v.MatchedRuleID
		if ruleID == "" {
			// A rule decided this and we cannot say which. Loud, because the
			// silent version loses the operator's "N blocked" count.
			log.Printf("submit: form %s: a filter rule matched with no ID; hit not counted", formID)
		}
	}

	if held {
		// Held, not dropped. The response below is indistinguishable from
		// success so a bot learns nothing, but the submission is now
		// recoverable: the pre-quarantine scorer used to bin it with no record at all, and
		// a false positive was unrecoverable.
		//
		// Field values are never logged — the reason is diagnosable without
		// copying submission content, or a spam payload, into the log.
		log.Printf("submit: held submission for form %s from %s (score=%d threshold=%d signals=%d)",
			formID, logline.Address(ip), score, threshold, len(signals))

		sub := store.Submission{
			SentKey:        key,
			ID:             uuid.New().String(),
			FormID:         formID,
			Data:           data,
			IP:             ip,
			CreatedAt:      time.Now().UTC().Truncate(time.Second),
			RuleID:         ruleID,
			LandsElsewhere: elsewhere,
		}
		storeSignals := make([]store.SpamSignal, 0, len(signals))
		for _, sig := range signals {
			storeSignals = append(storeSignals, store.SpamSignal{
				Check: sig.Check, Field: sig.Field, Match: sig.Match, Weight: sig.Weight,
			})
		}
		kept, err := h.Store.TakeHeldSubmission(sub, score, threshold, storeSignals, h.Limits.Allowance())
		if errors.Is(err, store.ErrNotFound) { // it went since the look above
			h.Pages.refuse(w, r, aMessage, formGone)
			return
		}
		if err != nil {
			// Never report success for a submission we failed to store. Logging
			// and returning 302 would destroy it — reintroducing precisely the
			// silent loss this quarantine exists to end, one branch away from
			// the code that ends it.
			//
			// A 500 leaks nothing to a bot: the accepted path below returns the
			// same status under the same database conditions, so the response
			// cannot be used to tell "held" from "accepted".
			log.Printf("submit: form %s: holding submission %s failed: %v", formID, sub.ID, err)
			h.Pages.failed(w, r, aMessage, err)
			return
		}
		h.Screener.Taken(in, v, kept == store.Again)
		h.Limits.Counted()
		again := ""
		if gives && kept == store.Again {
			again = h.keyOfSent(formID, key, data)
		}
		taken(again)
		return
	}

	rawData, err := json.Marshal(data)
	if err != nil {
		log.Printf("submit: failed to marshal data: %v", err)
		h.Pages.failed(w, r, aMessage, err)
		return
	}

	// Stamp CreatedAt here rather than leaving it to the column default: this
	// struct is what the notification goroutine hands to the mailer and webhook,
	// and a zero time.Time renders as "01 Jan 0001" in the email Date header.
	// Truncated to the second because that is the resolution the row stores, so
	// the email and the admin UI report the identical timestamp.
	sub := store.Submission{
		SentKey: key,
		ID:      uuid.New().String(),
		FormID:  formID,
		RawData: string(rawData),
		Data:    data,
		IP:      ip,
		// The score this submission actually got, and the bar it was judged
		// against. Both were computed a few lines up and then thrown away, so the
		// reader rendered the column default and every accepted submission
		// claimed "score 0" — including ones that scored just under the
		// threshold, which is exactly when an operator wants to know.
		SpamScore:     score,
		HeldThreshold: threshold,
		CreatedAt:     time.Now().UTC().Truncate(time.Second),
		RuleID:        ruleID,

		LandsElsewhere: elsewhere,
	}
	defer noteTries(h.Limits)()
	// Kept for this request from before it can be seen, and given up where it waits for room.
	defer h.runner().Arriving(sub.ID)()
	where, err := h.Store.TakeSubmission(sub, h.Limits.Allowance())
	if errors.Is(err, store.ErrNotFound) { // it went since the look above
		h.Pages.refuse(w, r, aMessage, formGone)
		return
	}
	if err != nil {
		log.Printf("submit: failed to save submission: %v", err)
		h.Pages.failed(w, r, aMessage, err)
		return
	}
	h.Screener.Taken(in, v, where == store.Again)
	h.Limits.Counted()

	given := ""
	if gives && where == store.InInbox {
		given = h.keyOf(sub.ID)
	}
	// Who sends the same words with the same key is who sent it: what the first try got is theirs.
	if gives && where == store.Again {
		given = h.keyOfSent(formID, key, data)
	}
	taken(given)
	if told, ok := h.Limits.(FirstMessages); ok && where != store.Again {
		told.Arrived(sub.ID)
	}

	// After the answer, which waits for no step. One that waits for room has none yet: it
	// gets them when it is let in.
	if where == store.InInbox {
		h.runner().Message(sub.ID)
	}
}

// gives says whether whoever is let in by the form now gets something. One that can't be read
// gives nothing to the answer: no message fails for it.
func (h *SubmitHandler) gives(formID string) bool {
	f, err := h.Store.Freebie(formID)
	if errors.Is(err, store.ErrNotFound) {
		return false
	}
	if err != nil {
		log.Printf("submit: form %s: what it gives: %v", logline.ID(formID), err)
		return false
	}
	// A copy that was put back can have a program, which nobody is given.
	return !f.Empty() && (f.Link != "" || !freebie.Program(f.Name, nil)) && h.Limits.Allowance().Freebie()
}

// keyOfSent is the key of what the first try of a filled-in form got, "" for nothing.
func (h *SubmitHandler) keyOfSent(form, key string, data map[string]string) string {
	if h.Sent == nil {
		return ""
	}
	g, err := h.Sent(form, key, data)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("submit: form %s: the gift of a first try: %v", logline.ID(form), err)
	}
	return g.Key
}

// keyOf is the key of what one message got, "" for nothing.
func (h *SubmitHandler) keyOf(submissionID string) string {
	g, err := h.Store.GiftOf(submissionID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("submit: the gift of a message: %v", err)
	}
	return g.Key
}

func (h *SubmitHandler) runner() *runs.Runner {
	return h.own.of(h.Runner, func() *runs.Runner {
		return NewRunner(h.Notifier, h.Webhook, h.Store, h.Limits, h.Work, h.Work.Hides())
	})
}

// trapped says that the field people don't see, named trap, is filled in. It is asked after
// every check of a post, so that the field changes no answer, and before anything
// is judged, counted or stored. It leaves a trace, under ctx: password managers
// are known to fill such a field, and then somebody never hears back.
func trapped(r *http.Request, files sentFiles, trap, ctx string) bool {
	// Any value of it springs it, but for the false of a box in JSON that nobody ticked.
	if files.unticked[trap] || !slices.ContainsFunc(sentAs(r, trap), func(value string) bool { return value != "" }) {
		return false
	}
	log.Printf("%s from %s (honeypot)", ctx, logline.Address(ExtractIP(r)))
	return true
}

// respondSuccess writes a successful submission response — JSON if the client
// asked for it, otherwise a redirect. Shared by the honeypot, spam-drop, and
// normal-success paths so they cannot drift apart. thanks is the whole address of the page
// of thanks of a form that gives something, for a program to lead to, "" for none.
func respondSuccess(w http.ResponseWriter, r *http.Request, redirectURL string, thanks ...string) {
	if wantsJSON(r) {
		if len(thanks) > 0 && thanks[0] != "" {
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, struct {
				Success bool   `json:"success"`
				Thanks  string `json:"thanks"`
			}{true, thanks[0]})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
		return
	}
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// redirectTarget resolves where to send the browser, refusing a _redirect that
// names an origin no operator vouched for.
//
// This is the only place in the package that reads the _redirect field, and
// TestNoRawRedirectFieldRead keeps it that way. The previous version,
// determineRedirect, returned the submitted value verbatim from four call sites
// — two in this file and two in waitlist_submit.go — and a fix applied at four
// call sites is a fix that misses one. Two of those four were honeypot branches,
// the likeliest to be missed: they read as drops rather than as redirects.
//
// ctx is a log prefix such as "submit: form abc123". A refusal is logged once,
// with the origin only: a redirect URL can carry a token or an address in its
// query, and submission-adjacent values do not go into logs here. The message
// names the remedy, because the operator's next question is why their
// thank-you page stopped working.
func redirectTarget(r *http.Request, ctx, configured, baseURL, ip string) string {
	requested := r.FormValue("_redirect")
	target, refused := urlsafe.Redirect(requested, configured, baseURL)
	if refused {
		log.Printf("%s: refused off-origin _redirect to %q from %s; set this form's "+
			"Redirect to that origin to allow it", ctx, urlsafe.Origin(requested), logline.Address(ip))
	}
	return target
}

// sentKey is the digest of the key of a filled-in ready-made form, "" where a post has none.
func sentKey(r *http.Request) string {
	key := strings.TrimSpace(r.PostForm.Get(fields.SentKey))
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// tryOf names a try of a filled-in form with these words, "" for a post without a key.
func tryOf(key string, data map[string]string) string {
	if key == "" {
		return ""
	}
	words, err := json.Marshal(data)
	if err != nil {
		// It counts as a message of its own, and the taking of it says what is wrong.
		log.Printf("submit: naming a try: %v", err)
		return ""
	}
	sum := sha256.Sum256(words)
	return key + hex.EncodeToString(sum[:])
}

// nextFor is where the ready-made form sends the page that it stands on, once the message is
// taken: the page of the owner's own, as a whole address, or "" for the thank-you of the form.
func (h *SubmitHandler) nextFor(r *http.Request, form store.Form) string {
	if form.Redirect == "" || !fromReadyForm(r) {
		return ""
	}
	// Read as a browser reads it that was sent to the form's address. Neither address goes into a line: what
	// can't be read of one may be somebody's.
	from, err := url.Parse(h.BaseURL + "/f/" + url.PathEscape(form.ID))
	var to *url.URL
	if err == nil {
		to, err = from.Parse(form.Redirect)
	}
	if err != nil {
		log.Printf("submit: form %s: the next page can't be read", form.ID)
		return ""
	}
	return to.String()
}

// respondTaken is respondSuccess, which tells the ready-made form where to lead.
func respondTaken(w http.ResponseWriter, r *http.Request, redirectURL, next, thanks string) {
	if next != "" {
		w.Header().Set(nextHeader, next)
	}
	respondSuccess(w, r, redirectURL, thanks)
}

type countedByPlace struct{}

// CountByPlace marks the requests of the hosted service, whose limits count whoever asks by
// their place (ratelimit.Place). An install counts each address by itself.
func CountByPlace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), countedByPlace{}, true)))
	})
}

// CountedAs is who a request counts as wherever something is counted by where it comes from.
func CountedAs(r *http.Request) string {
	if r.Context().Value(countedByPlace{}) != nil {
		return ratelimit.Place(ExtractIP(r))
	}
	return ExtractIP(r)
}

// ExtractIP returns the client IP address from the request.
// Priority: X-Forwarded-For (first IP) > X-Real-IP > RemoteAddr (port stripped).
func ExtractIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.SplitN(xff, ",", 2)
		return strings.TrimSpace(parts[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
