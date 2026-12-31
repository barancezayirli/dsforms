package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// NavCounter supplies the sidebar badge counts, and is the only thing the shell
// needs from storage.
//
// One method rather than a store handle: Base is embedded into every admin
// handler, so a *store.Store here was a second, wider route to the database from
// handlers that had already declared the narrow one they use.
type NavCounter interface {
	NavCounts(forms access.FormScope) (store.NavCounts, error)
}

// Base is the state every admin handler needs, and every admin handler embeds
// it.
//
// These fields were previously repeated field-for-field in each handler. The
// sidebar shell needs several more values on every page (nav badge counts, the
// database card, the version chip), and copying those into every handler — and
// into every per-page data struct — is how they drift apart.
type Base struct {
	// Marks says whose each mark of a message is to whoever is userID, on the hosted
	// service: nil on an install, where each reads a mark as it was written.
	Marks func(userID string) (store.Marks, error)

	Nav       NavCounter
	SecretKey string
	BaseURL   string
	DBPath    string
	Version   string
	AssetVer  string // content hash appended to /static URLs for cache busting

	// Journal is the database's actual journal mode, read once at startup.
	//
	// It used to be the string literal "WAL", rendered on every admin page as
	// fact. SQLite silently falls back to `delete` journaling on filesystems
	// without shared-memory support — a network mount, some container volumes —
	// and the sidebar would go on claiming WAL. That is the same defect as the
	// hardcoded "ok" that /healthz used to return, on the page an operator reads
	// while deciding whether a restore is safe.
	//
	// Read at startup rather than per request: it is a property of the file, it
	// costs a query, and the sidebar renders on every page. Empty renders as
	// unknown rather than as a guess.
	Journal   string
	Templates map[string]*template.Template

	// Root is what stands before /admin in every address of these pages: empty on
	// a self-hosted install, and what urlsafe.Root made of an organization on
	// hosted. Never anything a request brought.
	Root string

	// Hosted says that these are the pages of one organization of the hosted service,
	// which have nothing of what belongs to an install's owner: Users, Backups, the
	// account and the database.
	Hosted bool

	// Team is who else is in the organization, for the words of a refusal. An install has
	// none.
	Team Team

	// Plan is what the plan of the organization is asked, on the hosted service: nil on
	// an install, which has no limit.
	Plan PlanAsked

	// Answering are the ids of the forms and waitlists of the organization that answer
	// under their public address, on the hosted service: nil on an install.
	Answering func() (map[string]bool, error)

	// Switching fills the menu that changes between organizations. An install has none.
	Switching Switching

	// Owed is the notice that every page of the organization has for its owners while a
	// payment is missing, nil where none is. It is given the root of the organization. Only
	// the hosted service with payments sets it.
	Owed func(root string) (map[string]any, error)

	// Everyone is what everybody who signs in may do, whatever their role:
	// roles.Everything() on a self-hosted install. On the hosted service it is left out, and
	// the role that the front door read for the request decides.
	Everyone roles.Who
}

type suspendedKey struct{}

// WithSuspended says of a request that it is for a page of a suspended organization, which has this name:
// its pages that are still answered stand by themselves. Only the hosted service's front door says it.
func WithSuspended(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, suspendedKey{}, name)
}

// suspendedName is the name that WithSuspended gave the request, "" for one of an organization that is
// open.
func suspendedName(r *http.Request) string {
	name, _ := r.Context().Value(suspendedKey{}).(string)
	return name
}

// Switching is where somebody can go from the organization they are in.
type Switching interface {
	// Places is the organizations of the person and the invites that wait for them.
	Places(userID string) ([]MenuPlace, error)
}

// Can says whether whoever sent this request may do this. Every route and every button
// asks it.
func (b *Base) Can(r *http.Request, a roles.Action) bool { return b.who(r).Can(a) }

// who is whoever sent this request.
func (b *Base) who(r *http.Request) roles.Who {
	if b.Everyone == (roles.Who{}) {
		return roles.From(r.Context())
	}
	return b.Everyone
}

// DBStatus fills the sidebar's database card.
type DBStatus struct {
	Name    string
	Size    string
	Journal string
}

// PageData is the shell state every page rendered through base.html needs.
// Page-specific data structs embed it.
type PageData struct {
	Title       string
	Bar         string // what the header says, where that is not the title
	Active      string // which sidebar item is current
	Crumb       string // the small line above the title in the header
	Query       string // current search term, so the header input keeps it
	Version     string
	AssetVer    string
	CurrentUser access.User
	Flash       *FlashData
	// Retype is what was typed for a tag that the notice refuses.
	Retype string
	// AtTags says that a tag was just put on or taken off, so that the page begins at the tags.
	AtTags bool
	// Released is the box of what "Not spam" left to wait, in place of a Flash.
	Released map[string]any
	// Owed is the notice of a payment that is missing, for owners on the hosted service.
	Owed map[string]any
	// ByItself says that the page has no menu, as everything that the menu leads to is closed. Shut
	// is the name of the suspended organization where the page says so and leads back, "" where not.
	ByItself bool
	Shut     string
	Nav      store.NavCounts
	DB       DBStatus

	// Degraded means some of the data on this page could not be loaded, so the
	// page can say so instead of presenting the gaps as facts.
	//
	// Each individual log-and-continue is defensible — one dead panel should not
	// 500 a whole screen — but together they render a fully-formed dashboard
	// reading zero everywhere, pixel-identical to a fresh install.
	//
	// Every handler that degrades a value sets this, and Shell sets it when its
	// own NavCounts query fails. TestNoStructShadowsAnEmbeddedField is what keeps
	// it connected: declaring a field of this name on a struct that embeds
	// PageData silently disconnects the banner, because Go promotes the shallower
	// field and html/template resolves the same way.
	//
	// Fragment responses do not go through base.html, so they render the
	// "degraded-notice" define directly.
	Degraded bool

	// Behind says that a box lies over the page, so that nothing under it can be reached.
	Behind bool

	// FocusElsewhere is set by a page that puts the focus on something of its
	// own after an action. Without it the notice of what happened takes it.
	FocusElsewhere bool

	// Root is Base.Root, for the links of the page.
	Root   string
	Hosted bool // as Base.Hosted

	// Who is whoever looks at the page.
	Who roles.Who

	// Places is the menu that changes between organizations; an install has none.
	Places []MenuPlace
}

// OpenPlace is the organization that the page is of.
func (p PageData) OpenPlace() MenuPlace {
	for _, one := range p.Places {
		if one.Open {
			return one
		}
	}
	return MenuPlace{}
}

// Can is Base.Can for a template: {{if .Can "delete"}}.
func (p PageData) Can(a roles.Action) bool { return p.Who.Can(a) }

// navGroups maps a sidebar item to the group heading above it. The header
// breadcrumb shows that group over the page title, so deriving it here keeps the
// two in step instead of asking every call site to remember which group its page
// belongs to.
var navGroups = map[string]string{
	"home":       "Overview",
	"forms":      "Collect",
	"waitlists":  "Collect",
	"quarantine": "Moderate",
	"rules":      "Moderate",
	"users":      "System",
	"tokens":     "System",
	"skills":     "System",
	"account":    "System",
	"backups":    "System",
	"settings":   "System",

	"organization": "System",
	"members":      "System",
	"plan":         "System",
}

// lookHeader is what start.js sends where a page that waits asks for itself, to see whether it
// is to be loaded anew. No other site can have a browser send it.
const lookHeader = "X-Formward-Look"

// OnlyLooks says that nobody reads the answer to r but the script. What is said or noted once
// is shown and left then, for the page that is loaded anew.
func OnlyLooks(r *http.Request) bool { return r.Header.Get(lookHeader) != "" }

// Shell builds the shell state for one request.
//
// Named Shell rather than Page because Base is embedded into every admin
// handler and BackupHandler already has a Page method — an embedded method
// with that name would be silently shadowed by it.
//
// Reading the flash consumes it: flash.Get clears the cookie on a successfully
// validated one. Calling Shell twice does not double-consume — the second call
// re-reads the unmodified request — but calling it on a path that then redirects
// instead of rendering silently eats the operator's message. Call it on paths
// that render.
//
// A failure to read the nav counts is logged rather than returned — a sidebar
// badge is not worth turning a working page into a 500 — and sets Degraded, so
// the page says the counts are unreliable instead of showing zeroes as though
// they were the answer.
//
// The database card is different: dbStatus swallows a failed stat silently and
// does not set Degraded, on the reasoning recorded there.
func (b *Base) Shell(w http.ResponseWriter, r *http.Request, title, active string) PageData {
	user, _ := auth.UserFromContext(r.Context())
	var flashType, flashMsg string
	if OnlyLooks(r) {
		flashType, flashMsg = flash.Peek(r, b.SecretKey)
		w.Header().Set("Cache-Control", "no-store") // not what the page loaded anew is made of
	} else {
		flashType, flashMsg = flash.Get(r, w, b.SecretKey, b.Root)
	}

	data := PageData{
		Title:       title,
		Active:      active,
		Crumb:       navGroups[active],
		Query:       r.URL.Query().Get("q"),
		Version:     b.Version,
		AssetVer:    b.AssetVer,
		CurrentUser: user,
		Flash:       newFlash(flashType, flashMsg),
		DB:          b.dbStatus(),
		Root:        b.Root,
		Hosted:      b.Hosted,
		Who:         b.who(r),
	}

	if data.Flash != nil && data.Flash.Type == refusedTag {
		var said string
		said, data.Retype, _ = strings.Cut(flashMsg, "\n")
		data.Flash = newFlash("error", said)
	}

	if data.Flash != nil && data.Flash.Type == changedTag {
		data.AtTags, data.Flash = true, nil
	}

	if data.Flash != nil && data.Flash.Type == waitingNotice {
		box, whole := b.releasedBox(r, data.Flash.Message)
		if box != nil {
			box["Focus"] = true
		}
		data.Released, data.Flash = box, nil
		data.Degraded = data.Degraded || !whole
	}

	// What else the pages of an organization have leads to what is closed while it is suspended.
	if name := suspendedName(r); name != "" {
		data.ByItself, data.Shut = true, name
		return data
	}

	// The page that puts it right says it all itself.
	if b.Owed != nil && b.Can(r, roles.ChangePlan) && r.URL.Path != b.Root+"/admin/plan/fix" {
		owed, err := b.Owed(b.Root)
		if err != nil {
			log.Printf("page: the payment that is missing: %v", err)
			data.Degraded = true
		}
		data.Owed = owed
	}

	if !isNil(b.Switching) {
		places, err := b.Switching.Places(user.ID)
		if err != nil {
			log.Printf("page: the menu of organizations: %v", err)
			data.Degraded = true
		}
		data.Places = places
	}

	if isNil(b.Nav) {
		// Unwired rather than failed, but the operator sees the same thing: a
		// sidebar reading zero everywhere. Nav is an interface, so it is nil
		// whenever a Base literal simply omits the field — which compiles — and
		// silence here would render that as an empty queue.
		log.Printf("page: no nav counter wired")
		data.Degraded = true
		return data
	}
	counts, err := b.Nav.NavCounts(access.AllForms())
	if err != nil {
		// A zeroed badge is indistinguishable from an empty queue, so the
		// failure is recorded rather than only logged.
		log.Printf("page: nav counts: %v", err)
		data.Degraded = true
		return data
	}
	data.Nav = counts
	return data
}

// tell leaves a notice for the next page of the same organization.
func (b *Base) tell(w http.ResponseWriter, kind, message string) {
	flash.Set(w, b.SecretKey, b.Root, kind, message)
}

// isNil reports whether an interface holds nothing usable.
//
// `b.Nav == nil` is false for a non-nil interface holding a nil pointer — the
// classic Go trap — so a Base wired with a (*store.Store)(nil) sailed past the
// guard and panicked inside NavCounts on the first request. AGENTS.md §4: never
// panic during a request. Unreachable from main, which exits if the store cannot
// open, but the guard exists precisely for the wiring nobody checked.
func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

// dbStatus describes the database file for the sidebar card.
func (b *Base) dbStatus() DBStatus {
	status := DBStatus{Name: "formward.db", Journal: b.Journal}
	if b.DBPath == "" {
		return status
	}
	status.Name = filepath.Base(b.DBPath)

	info, err := os.Stat(b.DBPath)
	if err != nil {
		// An in-memory database in tests, or a path we cannot stat. Say nothing
		// rather than something wrong.
		return status
	}

	// The write-ahead log counts. In WAL mode a commit lands in <database>-wal
	// and stays there until a checkpoint folds it into the main file, so on a
	// young database the main file is not the database. Measured on a running
	// instance after 40 submissions: main file 4,096 bytes, WAL 2,084,752. This
	// card read "4.0 KB". It exists for an operator asking whether their data is
	// still there, and it was answering no.
	//
	// What this reports is disk footprint, and it is an upper bound rather than
	// the size of the data. Two reasons, both measured rather than assumed:
	//
	//   - SQLite's automatic checkpoint reuses the WAL instead of truncating it,
	//     so the file stays at its high-water mark. After a PASSIVE checkpoint
	//     moved every frame (busy=0 log=449 checkpointed=449), a 4,165,352-byte
	//     WAL was still 4,165,352 bytes beside a 606 KB database. Only
	//     wal_checkpoint(TRUNCATE) zeroes it, and this codebase issues that only
	//     during a restore.
	//   - A WAL holds superseded page images, so `Download snapshot` legitimately
	//     produces a much smaller file: VACUUM INTO writes a compacted copy.
	//
	// That asymmetry is deliberate. Over-reporting disk use is the mild error;
	// under-reporting is the one that tells an operator their submissions are
	// gone, which is what this replaces. Reporting the compacted size instead
	// would mean a VACUUM on every page render.
	//
	// A missing -wal contributes zero rather than suppressing the figure, so a
	// non-WAL database still reports its size.
	//
	// -shm is not counted because it is a reconstructable shared-memory index
	// rather than data — it is rebuilt on open and carries nothing a restore
	// would need. Its fixed ~32 KB would also read as 36 KB for an empty
	// database.
	total := info.Size()
	if wal, err := os.Stat(b.DBPath + sqlfile.Log); err == nil {
		total += wal.Size()
	}

	status.Size = humanBytes(total)
	return status
}

// HumanBytes is a size as a person reads it, for the pages and emails of other packages.
func HumanBytes(n int64) string { return humanBytes(n) }

// humanBytes formats a file size for display. Deliberately coarse — the sidebar
// card is a glance, not a metric.
func humanBytes(n int64) string {
	const unit = 1024
	// The suffixes this can name. Indexing it was previously unguarded, and
	// humanBytes(1<<50) panicked with "index out of range [4] with length 4" —
	// in a function called on every admin page render. A petabyte SQLite file is
	// not a real scenario, but an unguarded index in a request path is worth two
	// lines regardless: the failure mode is a 500 on every page, not a wrong
	// number on one.
	const suffixes = "KMGT"
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for size := n / unit; size >= unit && exp < len(suffixes)-1; size /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), suffixes[exp])
}

// Icon is the mark of a notice that has another one than its kind gives.
func (f *FlashData) Icon() string {
	switch f.Type {
	case refusedNotice:
		return "warning"
	case waitingNotice:
		return clockIcon
	}
	return ""
}

// Kind is the kind of notice a message is shown as.
func (f *FlashData) Kind() string {
	if f.Type == "error" {
		return "error"
	}
	return "info"
}

// WritePage makes a page whole before any of it is sent, so that one that breaks
// half way never goes out half made. It writes nothing when it returns an error.
func WritePage(w http.ResponseWriter, tmpl *template.Template, name string, status int, data any) error {
	return writePage(w, tmpl, name, status, data, func() {})
}

// writePage is WritePage, which calls made once the page is, before it is sent.
func writePage(w http.ResponseWriter, tmpl *template.Template, name string, status int, data any, made func()) error {
	if tmpl == nil {
		return fmt.Errorf("no template %q", name)
	}
	var page bytes.Buffer
	if err := tmpl.ExecuteTemplate(&page, name, data); err != nil {
		return fmt.Errorf("make page %s: %w", name, err)
	}
	made()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(page.Bytes()); err != nil {
		log.Printf("write page %s: %v", name, err) // the browser has gone
	}
	return nil
}

// Addressed is w for the address, as it was typed, which every router asks first. What goes
// wrong at an address for visitors says no name of ours: that is every address but the admin's
// own (urlsafe.Admins), and every one that nobody knows, which the router says with AtVisitors.
func Addressed(w http.ResponseWriter, address string, service bool) http.ResponseWriter {
	if urlsafe.Admins(address, service) {
		return w
	}
	return AtVisitors(w)
}

// AtVisitors is w for what a visitor gets.
func AtVisitors(w http.ResponseWriter) http.ResponseWriter { return atVisitors{w} }

// atVisitors answers at an address for visitors.
type atVisitors struct{ http.ResponseWriter }

func (a atVisitors) Unwrap() http.ResponseWriter { return a.ResponseWriter }

// forAVisitor finds what Addressed said of w, under whatever wrapped it since.
func forAVisitor(w http.ResponseWriter) bool {
	for {
		if _, ok := w.(atVisitors); ok {
			return true
		}
		under, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = under.Unwrap()
	}
}

// ErrorPage answers with one of the pages for what went wrong (404.html,
// 500.html), and with a few plain words when that page can't be made either.
func ErrorPage(w http.ResponseWriter, templates map[string]*template.Template, name string, status int, words, assetVer, root string) {
	data := map[string]any{"AssetVer": assetVer, "Root": root, "Visitor": forAVisitor(w)}
	if err := WritePage(w, templates[name], name, status, data); err != nil {
		log.Printf("error page: %v", err)
		http.Error(w, words, status)
	}
}

// found hands on the record that was read for an address, and answers when it is
// gone or can't be read. what names the record, for the log.
func found[T any](b *Base, w http.ResponseWriter, r *http.Request, what string, record T, err error) (T, bool) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		b.NotFound(w, r)
	case err != nil:
		b.Broke(w, fmt.Errorf("get %s: %w", what, err))
	default:
		return record, true
	}
	var none T
	return none, false
}

// NotFound answers a request for something that is not there, or no longer is.
func (b *Base) NotFound(w http.ResponseWriter, r *http.Request) {
	ErrorPage(w, b.Templates, "404.html", http.StatusNotFound, "Page not found", b.AssetVer, b.Root)
}

// NotFoundSaying is NotFound with a sentence of its own, where whoever asked can be told more.
func (b *Base) NotFoundSaying(w http.ResponseWriter, text string) {
	data := map[string]any{"AssetVer": b.AssetVer, "Root": b.Root, "Text": text}
	if err := WritePage(w, b.Templates["404.html"], "404.html", http.StatusNotFound, data); err != nil {
		log.Printf("error page: %v", err)
		http.Error(w, text, http.StatusNotFound)
	}
}

// Broke answers when a page can't be made. The reason is logged, not shown. A busy
// database is no fault: what was asked for may well be there a moment later.
func (b *Base) Broke(w http.ResponseWriter, err error) {
	log.Print(err)
	status, words := http.StatusInternalServerError, "internal error"
	if dbconn.Busy(err) {
		status, words = http.StatusServiceUnavailable, "busy, try again"
		w.Header().Set("Retry-After", auth.RetryAfter)
	}
	ErrorPage(w, b.Templates, "500.html", status, words, b.AssetVer, b.Root)
}

// send makes one template of a page's file and sends it, whole or not at all.
// Every page and every piece for the side panel goes through here.
func (b *Base) send(w http.ResponseWriter, file, name string, status int, data any) {
	if err := WritePage(w, b.Templates[file], name, status, data); err != nil {
		b.Broke(w, fmt.Errorf("%s: %w", file, err))
	}
}

// show sends one page without the menu.
func (b *Base) show(w http.ResponseWriter, file string, status int, data any) {
	b.send(w, file, file, status, data)
}

// Render sends a page with the menu around it.
func (b *Base) Render(w http.ResponseWriter, file string, data any) {
	b.send(w, file, "base", http.StatusOK, data)
}

// mistake is what stops something from being saved, and the field it is about.
type mistake struct{ Field, Text string }

// ofRules are what internal/setup says is wrong, as a page shows it.
func ofRules(found []setup.Mistake) (wrong mistakes) {
	for _, one := range found {
		wrong = append(wrong, mistake(one))
	}
	return wrong
}

// Mistake and Mistakes are those two for the pages of the hosted service.
type (
	Mistake  = mistake
	Mistakes = mistakes
)

// mistakes are all of them, in the order the fields stand on the page. A page
// shows each at its field with the field part, and puts the focus on the first.
type mistakes []mistake

// At is the mistake to show at a field, or nothing.
func (m mistakes) At(field string) string {
	for _, one := range m {
		if one.Field == field {
			return one.Text
		}
	}
	return ""
}

// First says whether the focus belongs on a field.
func (m mistakes) First(field string) bool { return len(m) > 0 && m[0].Field == field }

// FirstOrNone says whether the focus belongs on a field: nothing is wrong, or
// the first mistake is there.
func (m mistakes) FirstOrNone(field string) bool { return len(m) == 0 || m.First(field) }

// unsaved is what settings say of a change that was not made.
type unsaved struct {
	// NotSaved says that the save itself failed.
	NotSaved string
	// Unread says that what is stored can't be read now.
	Unread bool
}

// refused answers a change of settings that was refused, or that failed: the
// page with everything typed, around what is stored. get reads that; when it
// can't, fallback stands for it and the page is told. A save that failed, which
// notSaved says, answers 500. What is gone answers 404.
func refused[T any](b *Base, w http.ResponseWriter, r *http.Request, file, notSaved string,
	get func() (T, error), fallback T, page func(saved T, not unsaved) any) {
	saved, err := get()
	not := unsaved{NotSaved: notSaved}
	switch {
	case errors.Is(err, store.ErrNotFound):
		b.NotFound(w, r)
		return
	case err != nil:
		log.Printf("settings: read what is saved: %v", err)
		saved, not.Unread = fallback, true
	}
	status := http.StatusOK
	if notSaved != "" {
		status = http.StatusInternalServerError
	}
	b.send(w, file, "base", status, page(saved, not))
}

// notSaved is what a page says when the save itself failed.
const notSaved = "Your changes were not saved. Try again."

// loggedUser is how a line of the log names who is signed in: by their id on the hosted
// service, whose log has nobody's address, and by their name on an install.
func (b *Base) loggedUser(u access.User) string {
	if b.Hosted {
		return u.ID
	}
	return logline.Name(u.Username)
}

// Addresses says which forms and waitlists of a page answer under their public address. On
// the hosted service one that came back from a copy after its address was given to somebody
// else has none: a snippet with it would send a site's visitors there.
type Addresses struct {
	ids map[string]bool // those that do; nil on an install, where each has its own
	// Unknown says that it could not be asked, and then no address is shown.
	Unknown bool
}

// Has says whether the address of the form or waitlist id is its own.
func (a Addresses) Has(id string) bool { return !a.Unknown && (a.ids == nil || a.ids[id]) }

// Missing is what a page says of a form or a waitlist whose address it does not show.
func (a Addresses) Missing(of string) string {
	if a.Unknown {
		return "The address of this " + of + " can't be shown right now."
	}
	return "This " + of + " has no address any more. A new " + of + " gets a new one."
}

// addresses asks once, for all that a page shows.
func (b *Base) addresses() Addresses {
	if b.Answering == nil {
		return Addresses{}
	}
	ids, err := b.Answering()
	if err != nil {
		log.Printf("which forms and waitlists have an address: %v", err)
		return Addresses{Unknown: true}
	}
	return Addresses{ids: ids}
}
