package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/screen"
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

// delivers says whether deliver sends anything for a form.
func delivers(n Notifier, wh WebhookSender, form store.Form) bool {
	return emails(n, form) || chats(wh, form)
}

// Outbound is one thing that goes out about a message.
type Outbound struct {
	Kind string // as underway counts it
	Send func()
}

// The kinds of what goes out about a message.
const (
	emailKind   = "email"
	webhookKind = "webhook"
)

// deliveries are what a form has go out about a message that was just accepted: its
// email and its webhook. Nothing here may block the response: a caller has them sent in
// the background. owe keeps the email owed where it can't be said whether it may go out.
func deliveries(work *underway.Work, ctx string, n Notifier, wh WebhookSender, form store.Form, sub store.Submission, owe func(id string) error) (out []Outbound) {
	for _, w := range ways(n, wh, form) {
		if w.wanted {
			send := func() {
				switch err := w.send(form, sub); {
				case err == nil, errors.Is(err, ErrLeftOut):
				case errors.Is(err, ErrHeldBack):
					if err := HeldBack(err, Waiting{ID: sub.ID, Came: sub.CreatedAt}, func() error { return owe(sub.ID) }); err != nil {
						log.Printf("%s: %v", ctx, err)
					}
				default:
					logUnsent(work, w.kind, err, "%s: %s failed for submission %s: %s", ctx, w.called, sub.ID, work.Cleaned(err))
				}
			}
			// Where the log has none of what a panic said, it has at least which message it was.
			if work.Hides() {
				plain := send
				send = func() { work.Do("the "+w.called+" of submission "+sub.ID, plain) }
			}
			out = append(out, Outbound{w.kind, send})
		}
	}
	return out
}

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
	OweEmail(id string) error
	TakeSubmission(sub store.Submission, a store.Allowance) (store.Outcome, error)
}

// SubmitHandler handles form submissions via POST /f/{formID}.
type SubmitHandler struct {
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

// internalFields lists form field names that are never stored in submission data.
//
// _subject is here without being implemented anywhere, deliberately. The README
// advertised it as a custom notification subject for five months and nothing
// ever read it, so live forms may still be posting one — it must not suddenly
// start showing up as an ordinary submission field, in the admin or in a CSV
// export.
//
// It stays unimplemented on purpose. The notification goes to the form's owner,
// and the value would come from an anonymous submitter, so honouring it hands a
// stranger the subject line of mail arriving in the operator's inbox: "Your
// account has been suspended", from their own forms product. That is a
// phishing primitive, not a feature.
var internalFields = map[string]bool{
	store.UsualTrap: true, // never a field, also where the trap has another name
	"_redirect":     true,
	"_subject":      true,
}

// Handle processes a form submission.
// Flow:
//  1. Look up form by ID → 404 if missing
//  2. Read the fields, sent either way (see readPost)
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

	got, ok := h.accept(w, r, formID, files)
	if !ok {
		return
	}
	data, files := got.data, got.files

	// Both rejections below are logged for the same reason the honeypot drop is:
	// a site posting via fetch and checking only for a network error shows the
	// visitor a success message while the submission is gone. Without a log line
	// "I submitted and never heard back" has nothing to correlate against.
	// Field values are not logged, only the reason.
	if !h.Screener.SenderOK(data, files) || !h.Screener.DropEmptyAddress(data, got.posted) {
		log.Printf("submit: rejected submission for form %s from %s (invalid or ambiguous email field)", formID, logline.Address(ExtractIP(r)))
		h.Pages.refuse(w, r, aMessage, badAddress)
		return
	}

	if len(data) == 0 {
		log.Printf("submit: rejected submission for form %s from %s (no form data)", formID, logline.Address(ExtractIP(r)))
		h.Pages.refuse(w, r, aMessage, noFields)
		return
	}

	// Honeypot — drop without storing.
	//
	// This is the one drop left in this handler; everything else is now held for
	// review. It stays a drop because the honeypot catches the highest-volume
	// bot traffic and quarantining it would bury the queue it exists to keep
	// reviewable.
	if trapped(r, got.trap, "submit: dropped submission for form "+formID) {
		respondSuccess(w, r, redirectURL)
		return
	}

	// Operator overrides beat the scorer in both directions. A failure to read
	// them is not fatal: fall through to scoring rather than refusing the
	// submission, since losing real mail is the worse error.
	rules, err := h.Store.ListFilterRules()
	if err != nil {
		log.Printf("submit: form %s: reading filter rules: %v", formID, err)
	}
	v := h.Screener.Decide(screen.Input{
		FormID:    formID,
		Fields:    data,
		Files:     files,
		IP:        ip,
		Rules:     rules,
		Threshold: h.effectiveThreshold(form),
	})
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
			ID:        uuid.New().String(),
			FormID:    formID,
			Data:      data,
			IP:        ip,
			CreatedAt: time.Now().UTC().Truncate(time.Second),
			RuleID:    ruleID,
		}
		storeSignals := make([]store.SpamSignal, 0, len(signals))
		for _, sig := range signals {
			storeSignals = append(storeSignals, store.SpamSignal{
				Check: sig.Check, Field: sig.Field, Match: sig.Match, Weight: sig.Weight,
			})
		}
		if _, err := h.Store.TakeHeldSubmission(sub, score, threshold, storeSignals, h.Limits.Allowance()); err != nil {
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
		h.Limits.Counted()
		respondSuccess(w, r, redirectURL)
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
	}
	where, err := h.Store.TakeSubmission(sub, h.Limits.Allowance())
	if err != nil {
		log.Printf("submit: failed to save submission: %v", err)
		h.Pages.failed(w, r, aMessage, err)
		return
	}
	h.Limits.Counted()

	// One that waits sends nothing: not sent is not lost, it is sent when it is let in.
	if where == store.InInbox {
		for _, out := range deliveries(h.Work, "submit: form "+formID, h.Notifier, h.Webhook, form, sub, h.Store.OweEmail) {
			h.Work.Go(out.Kind, out.Send)
		}
	}

	respondSuccess(w, r, redirectURL)
}

// trapped says that the field people don't see, named trap, is filled in. It is asked after
// every check of a post, so that the field changes no answer, and before anything
// is judged, counted or stored. It leaves a trace, under ctx: password managers
// are known to fill such a field, and then somebody never hears back.
func trapped(r *http.Request, trap, ctx string) bool {
	if r.FormValue(trap) == "" {
		return false
	}
	log.Printf("%s from %s (honeypot)", ctx, logline.Address(ExtractIP(r)))
	return true
}

// respondSuccess writes a successful submission response — JSON if the client
// asked for it, otherwise a redirect. Shared by the honeypot, spam-drop, and
// normal-success paths so they cannot drift apart.
func respondSuccess(w http.ResponseWriter, r *http.Request, redirectURL string) {
	if wantsJSON(r) {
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
