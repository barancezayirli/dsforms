package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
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

// deliver sends whatever a form is configured for and reports whether the email
// went. Both sends are attempted independently: they are separate promises to
// the operator, and a dead SMTP server must not also cost them the webhook.
//
// It is shared by the accept path and the restore path so those two cannot
// drift — they already had, when a stray return in the restore copy made a
// failed email skip the withheld webhook. The return value exists for the
// restore path, which records delivery in the notified column and must only do
// so when the email actually arrived.
//
// Callers run this in a goroutine (via safe.Do): nothing here may block the
// response.
func deliver(ctx string, n Notifier, wh WebhookSender, form store.Form, sub store.Submission) (emailed bool) {
	if emails(n, form) {
		if err := n.SendNotification(form, sub); err != nil {
			log.Printf("%s: email failed for submission %s: %v", ctx, sub.ID, err)
		} else {
			emailed = true
		}
	}
	if chats(wh, form) {
		if err := wh.Send(form, sub); err != nil {
			log.Printf("%s: webhook failed for submission %s: %v", ctx, sub.ID, err)
		}
	}
	return emailed
}

// SubmitStore is what the public submit endpoint needs from storage.
//
// This is the surface reachable from an unauthenticated request, so it is the
// one worth keeping smallest. It cannot enumerate forms, read a submission
// back, or touch users at all: it resolves the one form named in the URL, reads
// the rules, bumps a matched rule's hit counter, and writes a submission row.
//
// IncrementRuleHits is the one write here that is not a submission, and it is
// reachable without authentication — worth knowing when reading what public
// traffic can change.
type SubmitStore interface {
	CreateHeldSubmission(sub store.Submission, score, threshold int, signals []store.SpamSignal) error
	CreateSubmission(sub store.Submission) error
	GetForm(id string) (store.Form, error)
	IncrementRuleHits(id string) error
	ListFilterRules() ([]screen.Rule, error)
}

// SubmitHandler handles form submissions via POST /f/{formID}.
type SubmitHandler struct {
	Store    SubmitStore
	Notifier Notifier
	Webhook  WebhookSender
	BaseURL  string
	Screener *screen.Screener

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
	"_honeypot": true,
	"_redirect": true,
	"_subject":  true,
}

// Handle processes a form submission.
// Flow:
//  1. Look up form by ID → 404 if missing
//  2. Parse form body
//  3. Resolve the redirect once, before anything else can exit (see
//     redirectTarget), then honeypot: if _honeypot non-empty → silently
//     succeed without saving
//  4. Filter internal fields, build data map
//  5. Validate: data map must have ≥1 key → else 400
//  6. Validate: an "email" field, if present, must be a well-formed address → else 400
//  7. (redirect already resolved at step 3) extract client IP
//  8. Filter rules: allow → accept and skip scoring; block → hold on arrival
//  9. Otherwise score, plus repeat-IP; at or above the effective threshold → hold
//  10. Held submissions are stored with their breakdown and notify nobody
//  11. Otherwise save, send email and webhook notifications async
//  12. Respond (JSON or redirect) — identical whether held or accepted
//
// The honeypot is checked before the filter rules, not after as the design
// handoff specified: allow rules match on the submitted email field, which is
// attacker-controlled, so consulting them first would let a bot bypass the
// honeypot by naming an allowlisted address.
func (h *SubmitHandler) Handle(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "formID")
	form, err := h.Store.GetForm(formID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "form not found", http.StatusNotFound)
			return
		}
		log.Printf("submit: failed to get form %s: %v", formID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if err := r.ParseForm(); err != nil {
		log.Printf("submit: form %s parse error: %v", formID, err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	// Resolved once, above the honeypot branch, so every way out of this handler
	// uses the same vetted destination. Computing it per branch is what let the
	// honeypot path keep returning the raw value.
	ip := ExtractIP(r)
	redirectURL := redirectTarget(r, "submit: form "+formID, form.Redirect, h.BaseURL, ip)

	// Honeypot — drop without storing, but leave a trace.
	//
	// This is the one drop left in this handler; everything else is now held for
	// review. It stays a drop because the honeypot catches the highest-volume
	// bot traffic and quarantining it would bury the queue it exists to keep
	// reviewable. The log line is the compromise: password managers and autofill
	// extensions are a known benign trigger, so when someone reports that they
	// submitted and never heard back, there is something to correlate against.
	// Field values are never logged, here or anywhere else in this file.
	if r.FormValue("_honeypot") != "" {
		log.Printf("submit: dropped submission for form %s from %s (honeypot)", formID, ip)
		respondSuccess(w, r, formID, redirectURL)
		return
	}

	// Build data map, filtering internal fields.
	data := make(map[string]string)
	for key, values := range r.PostForm {
		if internalFields[key] || len(values) == 0 {
			continue
		}
		data[key] = values[0]
	}

	// Both rejections below are logged for the same reason the honeypot drop is:
	// a site posting via fetch and checking only for a network error shows the
	// visitor a success message while the submission is gone. Without a log line
	// "I submitted and never heard back" has nothing to correlate against.
	// Field values are not logged, only the reason.
	if len(data) == 0 {
		log.Printf("submit: rejected submission for form %s from %s (no form data)", formID, ExtractIP(r))
		http.Error(w, "no form data", http.StatusBadRequest)
		return
	}

	if !h.Screener.SenderOK(data) {
		log.Printf("submit: rejected submission for form %s from %s (invalid or ambiguous email field)", formID, ExtractIP(r))
		http.Error(w, "invalid email", http.StatusBadRequest)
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
		IP:        ip,
		Rules:     rules,
		Threshold: h.effectiveThreshold(form),
	})
	// The threshold comes back from the verdict, not from the local: Decide
	// clamps, and persisting the unclamped value would record a bar the
	// submission was never judged against.
	score, signals, held, threshold := v.Score, v.Signals, v.Hold, v.Threshold

	// Counting the hit is a database write, so it stays out of the decision:
	// screening is pure and this is a side effect of having made it.
	if v.Matched {
		if v.MatchedRuleID == "" {
			// A rule decided this and we cannot say which. Loud, because the
			// silent version loses the operator's "N blocked" count.
			log.Printf("submit: form %s: a filter rule matched with no ID; hit not counted", formID)
		} else {
			h.countRuleHit(v.MatchedRuleID)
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
			formID, ip, score, threshold, len(signals))

		sub := store.Submission{
			ID:        uuid.New().String(),
			FormID:    formID,
			Data:      data,
			IP:        ip,
			CreatedAt: time.Now().UTC().Truncate(time.Second),
		}
		storeSignals := make([]store.SpamSignal, 0, len(signals))
		for _, sig := range signals {
			storeSignals = append(storeSignals, store.SpamSignal{
				Check: sig.Check, Field: sig.Field, Match: sig.Match, Weight: sig.Weight,
			})
		}
		if err := h.Store.CreateHeldSubmission(sub, score, threshold, storeSignals); err != nil {
			// Never report success for a submission we failed to store. Logging
			// and returning 302 would destroy it — reintroducing precisely the
			// silent loss this quarantine exists to end, one branch away from
			// the code that ends it.
			//
			// A 500 leaks nothing to a bot: the accepted path below returns the
			// same status under the same database conditions, so the response
			// cannot be used to tell "held" from "accepted".
			log.Printf("submit: form %s: holding submission %s failed: %v", formID, sub.ID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		respondSuccess(w, r, formID, redirectURL)
		return
	}

	rawData, err := json.Marshal(data)
	if err != nil {
		log.Printf("submit: failed to marshal data: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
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
	}
	if err := h.Store.CreateSubmission(sub); err != nil {
		log.Printf("submit: failed to save submission: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	ctx := "submit: form " + formID
	go safe.Do(ctx, func() { deliver(ctx, h.Notifier, h.Webhook, form, sub) })

	respondSuccess(w, r, formID, redirectURL)
}

// countRuleHit records that a filter rule matched, for the "N blocked" column
// in the rules screen. A failure here must not affect the submission.
func (h *SubmitHandler) countRuleHit(id string) {
	if err := h.Store.IncrementRuleHits(id); err != nil {
		log.Printf("submit: incrementing hits for rule %s: %v", id, err)
	}
}

// respondSuccess writes a successful submission response — JSON if the client
// asked for it, otherwise a redirect. Shared by the honeypot, spam-drop, and
// normal-success paths so they cannot drift apart.
func respondSuccess(w http.ResponseWriter, r *http.Request, formID, redirectURL string) {
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]bool{"success": true}); err != nil {
			log.Printf("submit: form %s failed to write JSON response: %v", formID, err)
		}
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
		log.Printf("%s: refused off-origin _redirect to %s from %s; set this form's "+
			"Redirect to that origin to allow it", ctx, urlsafe.Origin(requested), ip)
	}
	return target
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
