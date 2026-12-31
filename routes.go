package main

import (
	"context"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/go-chi/chi/v5"
)

// The route table: the handlers and the address of each.

// serverDeps is everything the route table needs, so that assembling it is a
// function a test can call.
//
// main() used to build the handlers and register all fifty-odd routes inline,
// which meant nothing could execute the real table: no test could catch a
// handler bound to the wrong path, or — the one that matters — a route
// registered outside the RequireAuth group, which is an authentication bypass
// that no existing check would notice.
type serverDeps struct {
	store      *store.Store
	cfg        config.Config
	templates  map[string]*template.Template
	mailer     handler.Notifier // nil when SMTP is unconfigured
	sendMailer *mail.Mailer     // nil when SMTP is unconfigured
	// confirms sends the confirmations of the waitlists, where that is not sendMailer
	// itself: on the hosted service the plan is asked first.
	confirms handler.ConfirmationMailer
	webhook  handler.WebhookSender
	worker   handler.BroadcastNotifier
	// guard says what Twenty's client may call: anything on an install (reach.Guard.Open).
	guard reach.Guard
	// turns is how all call Twenty, one object for the program: on the service the front door's.
	turns *twenty.Turns
	// waitlists is what the pages of the waitlists use, where that is not store: on the
	// hosted service an email that is written is noted in the main database first.
	waitlists handler.WaitlistStore
	// leaving is what the address to leave a waitlist by uses, where that is not store: on the
	// hosted service the main database is told of who goes while an email is on its way.
	leaving handler.LeaveStore
	work    *underway.Work // nil in a test that stops nothing
	// noRounds has an install look for no steps that are due: for a test, which would count, refuse
	// or read in the log what such a look does meanwhile. The program never sets it.
	noRounds bool
	// sending ends what is being sent, as the program must end. nil never does.
	sending context.Context
	// root stands before /admin in the address of every page: empty on a
	// self-hosted install, and what urlsafe.Root made of an organization on hosted.
	root string
	// people is who signs in and what lets them in, where that is not in store: on the
	// hosted service the main database, as one organization asks it. It says that this
	// is the table of one organization of the service, and is nil on an install.
	people *access.Accounts
	// everyone is what everybody who signs in may do, and their agents: roles.Everything()
	// on an install. The hosted service leaves it out, and says it at each request.
	everyone roles.Who
	// limits is what may come in and be made, asked at each request: handler.NoLimits on an
	// install, and what the plan of the organization says on hosted. Whoever makes the program
	// says which: without it nothing may be let in as if there were no limit.
	limits handler.Limits
	// mayTest is handler.AdminHandler.MayTest.
	mayTest func() string
	// judge is handler.AdminHandler.Judge.
	judge func(address string, lookingUp bool) error
	// consents is handler.AdminHandler.Consents.
	consents handler.Consents
	// endedAmong is handler.AdminHandler.EndedAmong.
	endedAmong func(addresses []string) (map[string]handler.Consent, error)
	// member says of an organization of the hosted service what its pages and its agents
	// ask: who the organization is, and what a person may do in it now. nil on an install.
	member organizationMember
	// made is where the new tokens of the whole hosted service wait; nil on an install.
	made *handler.MadeTokens
	// room is how many bytes are free in a folder, which a restore asks before it reads a copy;
	// nil asks the system.
	room func(dir string) (free uint64, err error)
	// rooms is the count of what is being written on the disk, and place counts one more
	// upload of this organization: of the hosted service both, and nil on an install, which
	// counts its own and has no number. whole is the program's work, whose stop ends the
	// downloads; nil is work, which on the hosted service is one organization's.
	rooms *sqlfile.Rooms
	place func() (done func(), ok bool)
	whole *underway.Work
	// from is the name of the organization, on the hosted service, and unknown the limit of
	// its front door on what asks for what nobody has.
	from func() (string, error)
	// named is whether the visitors of an organization see our name. Its zero value is an
	// install, which goes by the switch in store alone.
	named   handler.MadeWith
	unknown *ratelimit.Limiter
	owed    func(root string) (map[string]any, error) // the notice of a missing payment, where Stripe is set up
	// screener is given where what it remembers is to outlive these routes; nil makes
	// one here.
	screener *screen.Screener
	// account is the hosted service's page of whoever is signed in; nil on an install,
	// whose own is the users handler's.
	account func(handler.Base) accountPages
	// organization is the hosted service's pages of this organization and its people; nil
	// on an install.
	organization func(handler.Base) organizationPages
}

// organizationPages is what answers for an organization of the hosted service and its
// people. The front door leaves them nil, as it leaves accountPages.
type organizationPages struct {
	settings, rename, leave, newPage, create                   http.HandlerFunc
	members, invitePage, invite, role, remove, again, takeBack http.HandlerFunc
	plan                                                       http.HandlerFunc
	data, prepare, file                                        http.HandlerFunc
	// head is what stands over the pages of settings that both kinds of service have.
	head func(*http.Request) (handler.SettingsHead, error)
	// paying says that Stripe is set up: only then are the pages of paying registered.
	paying                                       bool
	choose, payPage, pay, card, keep, noPage     http.HandlerFunc
	billing, invoice, billCard, receipts, cancel http.HandlerFunc
	fix, press, fixCard                          http.HandlerFunc
	question, delete                             http.HandlerFunc
	extra, stopExtra, keepExtra, extraCard       http.HandlerFunc
}

// accountPages is what answers the page of one's own account on the hosted service. The
// front door, which never passes its gate to them, leaves them nil.
type accountPages struct{ page, password, email, ask, delete http.HandlerFunc }

// stepsEvery is how long between two looks of an install for steps that are due, so that a try
// is made within a minute of its time.
const stepsEvery = 20 * time.Second

// sendersKnown is how many pairs of a form and an IP are remembered, for an install and
// for each organization.
const sendersKnown = 10000

// organizationMember is what the front door knows of an organization and its people.
type organizationMember interface {
	HiddenMore(changesThePlan bool) string
	handler.Team
	handler.Switching
	// Who is what somebody may do in it now, and access.ErrNotFound when they are not in it.
	Who(userID string) (roles.Who, error)
	// What its pages of tokens and of approving an app ask, and whose marks may be read.
	handler.OrganizationTokens
	handler.Approving
	handler.PlanAsked
	// Answering is which of its forms and waitlists answer under their public address.
	Answering() (map[string]bool, error)
	Marks(userID string) (store.Marks, error)
	// People are the email addresses of everybody who is in it now.
	People() ([]string, error)
	// Left are the addresses of those who are out of it and are still to be taken off its forms.
	Left() ([]string, error)
}

// answeringOf is nil for an install, where each form and waitlist has its address.
func answeringOf(member organizationMember) func() (map[string]bool, error) {
	if member == nil {
		return nil
	}
	return member.Answering
}

// hiddenMoreOf is nil for an install, which keeps no text back.
func hiddenMoreOf(member organizationMember) func(changesThePlan bool) string {
	if member == nil {
		return nil
	}
	return member.HiddenMore
}

// marksOf is nil for an install, where each sees every mark as it was written.
func marksOf(member organizationMember) func(userID string) (store.Marks, error) {
	if member == nil {
		return nil
	}
	return member.Marks
}

// organizationStore is what an organization of the hosted service asks where both are
// needed: the people and what lets them in from the main database, everything else from
// its own.
type organizationStore struct {
	*access.Accounts
	*store.Store // whose own people, deeper down, are never reached
}

// routes builds the handlers and the full route table.
//
// It starts the rate-limiter cleanup goroutines and the digest timer, which are
// part of what a running server is; it does not listen. Everything before this
// — migrations, the CLI, the background purges — stays in main().
func routes(d serverDeps) *chi.Mux {
	hosted := d.people != nil
	people := d.people
	if !hosted {
		people = d.store.Accounts
	}
	var tokens handler.TokensStore = d.store
	if hosted {
		tokens = organizationStore{people, d.store}
	}
	// An organization's database is on a computer that is nobody's of theirs.
	journal := ""
	if !hosted {
		journal = journalMode(d.store.DB())
	}

	// One screener for an install, or for an organization: it carries the repeat-IP
	// tally, which is the only state the hold/accept decision keeps.
	if d.limits == nil {
		// Whoever makes the program says what may come in. A start without it is a
		// program that would let everything in, or nothing.
		panic("routes: no limits were given")
	}
	screener := d.screener
	if screener == nil {
		screener = screen.New(sendersKnown)
	}

	submitHandler := &handler.SubmitHandler{
		Store:            d.store,
		Sent:             firstGift(d.store),
		Limits:           d.limits,
		Notifier:         d.mailer,
		Webhook:          d.webhook,
		BaseURL:          d.cfg.BaseURL,
		Screener:         screener,
		DefaultThreshold: d.cfg.SpamThreshold,
		Work:             d.work,
	}

	limiter := ratelimit.Running(d.cfg.RateBurst, d.cfg.RatePerMinute, time.Now, d.work)

	loginGuard := ratelimit.NewLoginGuard(handler.SignInTries, handler.SignInLockout, time.Now)
	loginGuard.StartCleanup(d.work, 30*time.Minute, 30*time.Minute)

	// Every admin handler shares the same secret, templates and shell state, so
	// they share one Base rather than repeating the same field list in every
	// handler, where the copies could drift apart.
	//
	// Base carries no store handle. It needs the nav badge counts and nothing
	// else, and holding the whole store here would have handed every embedding
	// handler a second, unrestricted route to the database beside the narrow one
	// it declares.
	base := handler.Base{
		Nav:       d.store,
		SecretKey: d.cfg.SecretKey,
		BaseURL:   d.cfg.BaseURL,
		DBPath:    d.cfg.DBPath,
		Journal:   journal,
		Version:   version,
		AssetVer:  assetVersion(),
		Templates: d.templates,
		Root:      d.root,
		Hosted:    hosted,
		Everyone:  d.everyone,
		Marks:     marksOf(d.member),
	}
	if d.member != nil {
		base.Team, base.Switching, base.Plan = d.member, d.member, d.member
		base.Answering = answeringOf(d.member)
	}
	base.Owed = d.owed

	// public is base for what answers outside the pages of the app, whose error
	// pages name no organization.
	public := base
	public.Root = ""

	authHandler := &handler.AuthHandler{Base: base, Store: people, LoginGuard: loginGuard}
	overviewHandler := &handler.OverviewHandler{
		Base:          base,
		Store:         d.store,
		Limiter:       limiter,
		RateBurst:     d.cfg.RateBurst,
		RatePerMinute: d.cfg.RatePerMinute,
	}
	searchHandler := &handler.SearchHandler{Base: base, Store: d.store}
	quarantineHandler := &handler.QuarantineHandler{
		Base:             base,
		Store:            d.store,
		Limits:           d.limits,
		Notifier:         d.mailer,
		Webhook:          d.webhook,
		Work:             d.work,
		RetentionDays:    int(quarantineRetention / (24 * time.Hour)),
		DefaultThreshold: d.cfg.SpamThreshold,
		Consents:         d.consents,
	}
	// One object counts all calls to Twenty, those of the pages and those of the steps.
	turns := d.turns
	if turns == nil { // an install, whose routes are made once
		turns = &twenty.Turns{Guard: d.guard}
	}
	adminHandler := &handler.AdminHandler{Turns: turns, Base: base, Store: d.store, Limits: d.limits, Webhook: d.webhook, DefaultThreshold: d.cfg.SpamThreshold,
		MayTest: d.mayTest, Consents: d.consents, EndedAmong: d.endedAmong, Mailer: d.mailer, Judge: d.judge, Work: d.work,
		RetentionDays: int(quarantineRetention / (24 * time.Hour)),
		Unhurried:     uploadTime,
		SetAside:      func(file io.Reader) (*store.Aside, error) { return store.PutAsideFreebie(d.store, file) }}
	rooms, whole := d.rooms, d.whole
	if rooms == nil {
		rooms = &sqlfile.Rooms{}
	}
	if whole == nil {
		whole = d.work
	}
	folder, err := store.Folder(d.store)
	if err != nil {
		log.Printf("routes: where the database lies: %v", err)
	}
	adminHandler.Uploads = handler.Uploads{Folder: folder, Rooms: rooms, Free: d.room, Place: d.place}
	usersHandler := &handler.UsersHandler{Base: base, Store: d.store}
	var account accountPages
	if d.account != nil {
		account = d.account(base)
	}
	var organization organizationPages
	if d.organization != nil {
		organization = d.organization(base)
	}
	// Reachable whether or not MCP is switched on: an operator should be able to
	// prepare a token before turning the endpoint on, and to revoke one after
	// turning it off. The page says which it is.
	tokensHandler := &handler.TokensHandler{
		Base:         base,
		Store:        tokens,
		TTLDays:      d.cfg.MCPTokenTTLDays,
		MCPEnabled:   d.cfg.MCPEnabled,
		OAuthEnabled: d.cfg.MCPOAuth,
		Made:         d.made,
	}
	if d.member != nil {
		tokensHandler.Of = d.member
	}
	backupHandler := &handler.BackupHandler{Room: d.room, Rooms: rooms, Base: base, Store: d.store, Counts: d.store}
	usageData := &handler.UsageDataHandler{Base: base, Store: d.store}

	// What visitors see and are sent names us as the switch stands then.
	named := d.named
	if named.Kept == nil {
		named.Kept = d.store
	}
	visitors := handler.VisitorPages{Templates: base.Templates, AssetVer: base.AssetVer, Named: named.Shown, Hosted: named.InForce != nil}
	submitHandler.Pages = visitors
	// Who writes and where people can write to them: the foot of each email to a waitlist.
	foot := letter.Foot(d.from, d.store.Postal)
	waitlistSubmitHandler := &handler.WaitlistSubmitHandler{
		Foot:    foot,
		Store:   d.store,
		Limits:  d.limits,
		BaseURL: d.cfg.BaseURL,
		Pages:   visitors,
		Work:    d.work,
	}
	if counts, is := d.limits.(handler.CountsSends); is {
		waitlistSubmitHandler.Failed = counts.SendFailed
	}
	switch {
	case d.confirms != nil:
		waitlistSubmitHandler.Mailer = handler.Signed(d.confirms, named.Sign)
	case d.sendMailer != nil:
		waitlistSubmitHandler.Mailer = handler.Signed(d.sendMailer, named.Sign)
	}
	// On an install an address that somebody typed gets a few of these emails a day, whoever
	// sends them by this mailer. The mailer of a plan counts its own. It is wrapped before anyone
	// is given the mailer, so that a waitlist step counts too.
	if !hosted {
		waitlistSubmitHandler.Mailer = handler.FewADay(waitlistSubmitHandler.Mailer, ratelimit.NewDaily(3, time.Now, d.work))
	}
	// What follows a submit, for both ways a message comes into an inbox.
	runner := handler.NewStepRunner(d.mailer, d.webhook, handler.Doing{
		Waitlists: handler.WaitlistDoer{Store: d.store, Mail: waitlistSubmitHandler.Mailer, Site: d.cfg.BaseURL, Foot: foot},
		Twenty:    handler.TwentyDoer{Of: d.store, Turns: turns}}, d.store, d.limits, d.work, hosted)
	runner.Until = d.sending
	submitHandler.Runner, quarantineHandler.Runner, adminHandler.Runner = runner, runner, runner
	handler.SendsFreebies(runner, waitlistSubmitHandler.Mailer, d.store, d.cfg.BaseURL, hosted)
	adminHandler.Letters, adminHandler.Sign = waitlistSubmitHandler.Mailer, named.Sign
	// On the hosted service the rounds behind see to what is left (hosted.Background), and on
	// an install this one does, at once after a start and then again and again.
	if !hosted && d.work != nil && !d.noRounds {
		d.work.Whenever("", stepsEvery, nil, func() {
			if err := runner.Due(time.Now()); err != nil {
				log.Printf("steps that are due: %v", err)
			}
		})
		// The confirmations of sign-ups that are owed, apart from the steps: a slow mail server
		// holds up neither. What was being handed over when the program ended may have
		// arrived, and is not sent again.
		// None goes until that is written.
		owed := &handler.Confirmations{Store: d.store, Mail: waitlistSubmitHandler.Mailer, Work: d.work, Site: d.cfg.BaseURL, Foot: foot, Until: d.sending, Rounds: true}
		waitlistSubmitHandler.Owed = owed
		settled := false
		d.work.Whenever("", stepsEvery, nil, func() {
			if !settled {
				if err := d.store.SettleConfirmations(); err != nil {
					log.Printf("confirmations that were being sent: %v", err)
					return
				}
				settled = true
			}
			owed.All(d.work.Stopped)
		})
	}

	var leaving handler.LeaveStore = d.store
	if d.leaving != nil {
		leaving = d.leaving
	}
	var waitlists handler.WaitlistStore = d.store
	if d.waitlists != nil {
		waitlists = d.waitlists
	}
	waitlistHandler := &handler.WaitlistHandler{Base: base, Store: waitlists, Limits: d.limits, Broadcaster: d.worker, Tries: broadcaster.Tries(d.cfg.BroadcastMaxAttempts), NoMail: d.sendMailer == nil}

	// Daily quarantine digest. Opt-in via DIGEST_TO, and silently inert without
	// SMTP — the only background timer this redesign adds.
	if d.sendMailer != nil && d.cfg.DigestTo != "" {
		digest := &handler.Digest{
			Store:     d.store,
			Mailer:    d.sendMailer,
			To:        d.cfg.DigestTo,
			BaseURL:   d.cfg.BaseURL,
			Root:      d.root,
			Retention: int(quarantineRetention / (24 * time.Hour)),
			Work:      d.work,
		}
		digest.Start(time.Local)
		zone, refused := zoneInForce(time.Local)
		if refused != "" {
			log.Printf("TZ is %q, which can't be loaded: %s is used in its place", refused, zone)
		}
		log.Printf("quarantine digest enabled to %s (daily at 08:00, %s)", d.cfg.DigestTo, zone)
	} else if d.cfg.DigestTo != "" {
		// Otherwise an operator who sets DIGEST_TO waits days for a mail that
		// was never going to arrive, with nothing in the log to explain it.
		log.Printf("quarantine digest disabled: DIGEST_TO is set but SMTP is not configured")
	}

	r := newRouterFor(d.work, databaseAnswers(d.work, d.store), d.templates, d.root, d.root != "")
	success := *adminHandler
	success.Base = public
	limit := func(refuse http.HandlerFunc) chi.Middlewares { return chi.Middlewares{limited(limiter, refuse)} }
	// Links of nobody are counted apart, so that they use up none of what sign-ups have.
	unknownLinks := d.unknown
	if unknownLinks == nil {
		unknownLinks = ratelimit.Running(d.cfg.RateBurst, d.cfg.RatePerMinute, time.Now, d.work)
	}
	// Looking at a ready-made form has a limit of its own, so that it takes nothing from sending.
	looks := ratelimit.Running(lookBurst, looksPerMinute, time.Now, d.work)
	ready := &handler.ReadyFormHandler{Store: d.store, Pages: visitors}
	thanks := &handler.ThanksHandler{Store: d.store, Pages: visitors, Limits: d.limits, Plan: base.Plan, Mails: d.mailer != nil, Work: whole}
	downloads := posted{do: thanks.File}
	if !hosted { // there the front door counts them, of all organizations together
		downloads.through = fewAtOnce(visitors.ThanksTooMany)
	}
	mountVisitors(r, visitors, posted{limit(submitHandler.TooMany), submitHandler.Handle},
		posted{limit(waitlistSubmitHandler.TooMany), waitlistSubmitHandler.Handle},
		(&handler.LeaveHandler{Store: leaving, Pages: visitors, Unknown: unknownLinks, From: d.from}).ServeHTTP,
		posted{chi.Middlewares{limited(looks, visitors.ReadyTooMany)}, ready.Handle},
		thanksRoutes{posted{do: thanks.Page}, downloads, posted{do: thanks.File}},
		staticHandler(d.member != nil), success)
	mountMCP(r, d, public, runner)

	// The pages of the app, whose addresses start at /admin on an install and
	// below the root of their organization on hosted. What is above stands
	// without one: it is not the app's.
	readable := handler.ReadableForm(d.templates, base.AssetVer, d.root, readsItsOwnBody(d.root))
	app := func(r chi.Router) {
		appRoutes(r, signInGate{
			home: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, d.root+"/admin", http.StatusFound)
			},
			loginPage:   authHandler.LoginPage,
			loginSubmit: authHandler.LoginSubmit,
			logout:      authHandler.Logout,
			readable:    readable,
			leaving:     auth.RequireAuth(people, d.root, http.HandlerFunc(authHandler.Logout)),
			signedIn:    requireSignIn(people, d.root, base),
			base:        base,
		}, pageHandlers{
			overview:   overviewHandler,
			admin:      adminHandler,
			search:     searchHandler,
			quarantine: quarantineHandler,
			waitlist:   waitlistHandler,
			users:      usersHandler,
			tokens:     tokensHandler,
			backup:     backupHandler,
			branding:   &handler.BrandingHandler{Base: base, Store: d.store, Head: organization.head},
			usageData:  usageData,
			account:    account,

			organization: organization,
		}, hosted)
	}
	if d.root == "" {
		r.Group(app)
	} else {
		r.Route(d.root, app)
	}
	return r
}

// Why a route asks nothing of a role.
const (
	forVisitors = "a visitor of a site, who signs in to nothing"
	publicFile  = "a file that everybody may have"
	signingIn   = "signing in and out, which is one's own"
	ownAccount  = "one's own account"
)

// actionOf is what the table says of a route, asked with its handler: the action somebody has
// to be allowed, or why there is none to ask for, such as a public page or one's own account.
// It is false for a handler whose route says neither.
func actionOf(h http.Handler) (action roles.Action, none string, ok bool) {
	asks, ok := h.(handler.Asks)
	return asks.Action, asks.None, ok
}

// signInGate is how somebody gets to the pages of the app: the sign-in, the sign-out, and what
// stands before every other page.
type signInGate struct {
	home, loginPage, loginSubmit, logout http.HandlerFunc
	readable, leaving, signedIn          func(http.Handler) http.Handler
	base                                 handler.Base // what answers whoever a role keeps out
}

// pageHandlers answer the pages behind the sign-in. The front door of the hosted service
// lets nobody past its own gate and gives none: a method of a nil one is never called.
type pageHandlers struct {
	overview   *handler.OverviewHandler
	admin      *handler.AdminHandler
	search     *handler.SearchHandler
	quarantine *handler.QuarantineHandler
	waitlist   *handler.WaitlistHandler
	users      *handler.UsersHandler
	tokens     *handler.TokensHandler
	backup     *handler.BackupHandler
	branding   *handler.BrandingHandler
	usageData  *handler.UsageDataHandler // an install's alone
	account    accountPages

	organization organizationPages
}

// appRoutes is the table of the app. The hosted service has no page of what belongs to
// the owner of an install: the people, the account and the database.
func appRoutes(r chi.Router, g signInGate, p pageHandlers, hosted bool) {
	// Named as routes() names them, so that whatever reads the table from this source
	// finds the handler behind each address.
	overviewHandler, adminHandler, searchHandler, quarantineHandler := p.overview, p.admin, p.search, p.quarantine
	waitlistHandler, usersHandler, tokensHandler, backupHandler := p.waitlist, p.users, p.tokens, p.backup
	brandingHandler, usageDataHandler := p.branding, p.usageData

	handler.Open(r, signingIn).Get("/", g.home)
	handler.Open(r, signingIn).Get("/admin/login", g.loginPage)
	handler.Open(r.With(g.readable), signingIn).Post("/admin/login", g.loginSubmit)

	// The header goes before the sign-in is looked at: signing out of a sign-in
	// that has ended already leaves as little behind. Whoever signs out while the
	// sign-in can't be checked is signed out in this browser all the same: Logout
	// clears the cookie and says when the session may still be open.
	handler.Open(r.With(emptiesBrowserCache, g.leaving, g.readable), signingIn).Post("/admin/logout", g.logout)

	r.Group(func(r chi.Router) {
		r.Use(g.signedIn)
		may := func(a roles.Action) handler.Routes { return g.base.Asking(r, a, g.readable) }
		may(roles.Read).Get("/admin", overviewHandler.Page)
		may(roles.Read).Get("/admin/forms", adminHandler.Dashboard)
		may(roles.Forms).Get("/admin/forms/new", adminHandler.NewFormPage)
		may(roles.Forms).Post("/admin/forms/new", adminHandler.CreateForm)
		may(roles.Forms).Get("/admin/forms/{id}/edit", adminHandler.EditFormPage)
		may(roles.Forms).Post("/admin/forms/{id}/edit", adminHandler.EditForm)
		may(roles.Forms).Get("/admin/forms/{id}/connect", adminHandler.ConnectPage)
		may(roles.Forms).Get("/admin/forms/{id}/fields", adminHandler.FieldsPage)
		may(roles.Forms).Post("/admin/forms/{id}/fields", adminHandler.SaveFields)
		may(roles.Forms).Get("/admin/forms/{id}/spam", adminHandler.SpamPage)
		may(roles.Forms).Post("/admin/forms/{id}/spam", adminHandler.SaveSpam)
		may(roles.Forms).Get("/admin/forms/{id}/after", adminHandler.AfterPage)
		may(roles.Forms).Get("/admin/forms/{id}/after/new", adminHandler.NewStepKinds)
		may(roles.Forms).Get("/admin/forms/{id}/after/new/{kind}", adminHandler.NewStep)
		may(roles.Forms).Post("/admin/forms/{id}/after/new/{kind}", adminHandler.CreateStep)
		may(roles.Forms).Get("/admin/forms/{id}/after/{step}", adminHandler.StepPageOf)
		may(roles.Forms).Post("/admin/forms/{id}/after/{step}", adminHandler.SaveStepPage)
		may(roles.Forms).Post("/admin/forms/{id}/after/{step}/on", adminHandler.SwitchStep)
		may(roles.Forms).Post("/admin/forms/{id}/after/{step}/move", adminHandler.MoveStep)
		may(roles.Forms).Post("/admin/forms/{id}/after/{step}/remove", adminHandler.RemoveStep)
		// Whoever may read the form sees what waits for a person; whoever may change it turns it on.
		may(roles.Read).Get("/admin/forms/{id}/after/{step}/turn-on", adminHandler.WaitingStep)
		may(roles.Forms).Post("/admin/forms/{id}/after/{step}/turn-on", adminHandler.TurnOnStep)
		may(roles.Forms).Get("/admin/forms/{id}/freebie", adminHandler.FreebiePage)
		may(roles.Forms).Post("/admin/forms/{id}/freebie", adminHandler.SaveFreebie)
		may(roles.Forms).Post("/admin/forms/{id}/freebie/remove", adminHandler.RemoveFreebie)
		may(roles.Forms).Post("/admin/forms/{id}/freebie/turn-on", adminHandler.TurnOnLink)
		may(roles.Forms).Post("/admin/forms/{id}/freebie/turn-down", adminHandler.TurnDownLink)
		may(roles.Forms).Get("/admin/forms/{id}/freebie/email", adminHandler.FreebieEmail)
		may(roles.Forms).Get("/admin/forms/{id}/freebie/recipients", adminHandler.FreebiePeople)
		may(roles.Forms).Post("/admin/forms/{id}/freebie/recipients/{message}/again", adminHandler.FreebieAgain)
		may(roles.Forms).Get("/admin/forms/{id}/ready", adminHandler.ReadyPage)
		may(roles.Forms).Post("/admin/forms/{id}/ready", adminHandler.SaveReady)
		may(roles.Forms).Post("/admin/forms/{id}/delete", adminHandler.DeleteForm)
		may(roles.Forms).Get("/admin/twenty", adminHandler.TwentyPage)
		may(roles.Forms).Post("/admin/twenty", adminHandler.ConnectTwenty)
		may(roles.Forms).Post("/admin/twenty/again", adminHandler.TryAllAgain)
		may(roles.Forms).Post("/admin/twenty/disconnect", adminHandler.DisconnectTwenty)
		may(roles.Read).Get("/admin/forms/{id}", adminHandler.FormDetail)
		may(roles.Mark).Post("/admin/forms/{id}/read-all", adminHandler.MarkAllRead)
		may(roles.Delete).Post("/admin/forms/{id}/submissions/bulk-delete", adminHandler.BulkDeleteSubmissions)
		if hosted {
			may(roles.Forms).Post("/admin/forms/{id}/send-link", adminHandler.SendLink)
			may(roles.Forms).Post("/admin/forms/{id}/after/{step}/send-link", adminHandler.SendStepLink)
		}
		may(roles.Export).Get("/admin/forms/{id}/export", adminHandler.ExportCSV)
		may(roles.Read).Get("/admin/forms/{formID}/submissions/{subID}", adminHandler.SubmissionDetail)
		may(roles.Mark).Post("/admin/forms/{formID}/submissions/{subID}/runs/{runID}/again", adminHandler.TryAgain)
		may(roles.Mark).Post("/admin/submissions/{id}/tag", adminHandler.TagSubmission)
		may(roles.Delete).Post("/admin/submissions/{id}/delete", adminHandler.DeleteSubmission)
		may(roles.Read).Get("/admin/search", searchHandler.Page)
		may(roles.Read).Get("/admin/quarantine", quarantineHandler.Page)
		may(roles.Mark).Post("/admin/quarantine/{id}/restore", quarantineHandler.Restore)
		may(roles.Mark).Post("/admin/quarantine/{id}/report", quarantineHandler.Report)
		may(roles.Delete).Post("/admin/quarantine/delete", quarantineHandler.Delete)
		may(roles.Mark).Post("/admin/quarantine/picked", quarantineHandler.Picked)
		may(roles.Delete).Post("/admin/quarantine/empty", quarantineHandler.Empty)
		may(roles.Rules).Get("/admin/rules", quarantineHandler.RulesPage)
		may(roles.Rules).Post("/admin/rules", quarantineHandler.AddRule)
		may(roles.Rules).Post("/admin/rules/{id}/delete", quarantineHandler.DeleteRule)
		may(roles.Read).Get("/admin/waitlists", waitlistHandler.List)
		may(roles.Waitlists).Get("/admin/waitlists/new", waitlistHandler.NewPage)
		may(roles.Waitlists).Post("/admin/waitlists/new", waitlistHandler.Create)
		may(roles.Waitlists).Get("/admin/waitlists/{id}/edit", waitlistHandler.EditPage)
		may(roles.Waitlists).Post("/admin/waitlists/{id}/edit", waitlistHandler.Edit)
		may(roles.Waitlists).Post("/admin/waitlists/{id}/delete", waitlistHandler.Delete)
		may(roles.Read).Get("/admin/waitlists/{id}", waitlistHandler.Detail)
		may(roles.Export).Get("/admin/waitlists/{id}/export", waitlistHandler.ExportCSV)
		may(roles.Delete).Post("/admin/waitlists/{id}/entries/{entryID}/delete", waitlistHandler.DeleteEntry)
		may(roles.Send).Get("/admin/waitlists/{id}/broadcast", waitlistHandler.BroadcastPage)
		may(roles.Send).Post("/admin/waitlists/{id}/broadcast", waitlistHandler.CreateBroadcast)
		may(roles.Send).Get("/admin/waitlists/{id}/broadcasts/{bid}", waitlistHandler.BroadcastDetail)
		may(roles.Name).Get("/admin/settings/branding", brandingHandler.Page)
		may(roles.Name).Post("/admin/settings/branding", brandingHandler.Save)
		if !hosted {
			may(roles.Owners).Get("/admin/settings/usage", usageDataHandler.Page) // what an owner alone decides
			may(roles.Owners).Post("/admin/settings/usage", usageDataHandler.Save)
		}
		may(roles.OwnTokens).Get("/admin/skills", tokensHandler.SkillsPage)
		may(roles.OwnTokens).Get("/admin/skills/{file}", tokensHandler.SkillFile)
		may(roles.OwnTokens).Get("/admin/tokens", tokensHandler.Page)
		may(roles.OwnTokens).Get("/admin/tokens/new", tokensHandler.NewPage)
		may(roles.OwnTokens).Post("/admin/tokens", tokensHandler.Create)
		may(roles.OwnTokens).Post("/admin/tokens/{id}/delete", tokensHandler.Delete)
		may(roles.OwnTokens).Post("/admin/tokens/grants/{id}/delete", tokensHandler.RevokeGrant)
		if hosted {
			o := p.organization
			may(roles.Read).Get("/admin/organization", o.settings)
			may(roles.Name).Post("/admin/organization", o.rename)
			may(roles.Read).Post("/admin/organization/leave", o.leave)
			may(roles.TakeAll).Get("/admin/organization/data", o.data)
			may(roles.TakeAll).Post("/admin/organization/data", o.prepare)
			may(roles.TakeAll).Get("/admin/organization/data/file", o.file)
			may(roles.DeleteOrganization).Get("/admin/organization/delete", o.question)
			may(roles.DeleteOrganization).Post("/admin/organization/delete", o.delete)
			may(roles.Forms).Get("/admin/organization/forms", adminHandler.SuspendedForms)
			may(roles.Read).Get("/admin/organizations/new", o.newPage)
			may(roles.Read).Post("/admin/organizations/new", o.create)
			may(roles.People).Get("/admin/members", o.members)
			may(roles.People).Get("/admin/members/invite", o.invitePage)
			may(roles.People).Post("/admin/members/invite", o.invite)
			may(roles.People).Post("/admin/members/{id}/role", o.role)
			may(roles.People).Post("/admin/members/{id}/remove", o.remove)
			may(roles.People).Post("/admin/members/invites/{id}/again", o.again)
			may(roles.People).Post("/admin/members/invites/{id}/back", o.takeBack)
			may(roles.SeePlan).Get("/admin/plan", o.plan)
			if o.paying {
				may(roles.ChangePlan).Get("/admin/plan/choose", o.choose)
				may(roles.ChangePlan).Get("/admin/plan/choose/{plan}", o.payPage)
				may(roles.ChangePlan).Post("/admin/plan/choose/{plan}", o.pay)
				may(roles.ChangePlan).Post("/admin/plan/choose/{plan}/card", o.card)
				may(roles.ChangePlan).Post("/admin/plan/keep", o.keep)
				may(roles.ChangePlan).Get("/admin/plan/extras/{extra}", o.extra)
				may(roles.ChangePlan).Post("/admin/plan/extras/{extra}", o.extra)
				may(roles.ChangePlan).Post("/admin/plan/extras/{extra}/card", o.extraCard)
				may(roles.ChangePlan).Post("/admin/plan/extras/{extra}/stop", o.stopExtra)
				may(roles.ChangePlan).Post("/admin/plan/extras/{extra}/keep", o.keepExtra)
				may(roles.ChangePlan).Get("/admin/plan/payment", o.billing)
				may(roles.ChangePlan).Get("/admin/plan/invoices/{invoice}", o.invoice)
				may(roles.ChangePlan).Post("/admin/plan/card", o.billCard)
				may(roles.ChangePlan).Post("/admin/plan/receipts", o.receipts)
				may(roles.ChangePlan).Post("/admin/plan/cancel", o.cancel)
				may(roles.ChangePlan).Get("/admin/plan/fix", o.fix)
				may(roles.ChangePlan).Post("/admin/plan/fix", o.press)
				may(roles.ChangePlan).Post("/admin/plan/fix/card", o.fixCard)
				// Whatever else is below is asked the same, also what never was.
				may(roles.ChangePlan).Handle("/admin/plan/*", o.noPage)
			}
			handler.Open(r.With(g.readable), ownAccount).Get("/admin/account", p.account.page)
			handler.Open(r.With(g.readable), ownAccount).Post("/admin/account/password", p.account.password)
			handler.Open(r.With(g.readable), ownAccount).Post("/admin/account/email", p.account.email)
			handler.Open(r.With(g.readable), ownAccount).Get("/admin/account/delete", p.account.ask)
			handler.Open(r.With(g.readable), ownAccount).Post("/admin/account/delete", p.account.delete)
			return
		}
		may(roles.People).Get("/admin/users", usersHandler.ListUsers)
		may(roles.People).Get("/admin/users/new", usersHandler.NewUserPage)
		may(roles.People).Post("/admin/users/new", usersHandler.CreateUser)
		may(roles.People).Post("/admin/users/{id}/delete", usersHandler.DeleteUser)
		handler.Open(r.With(g.readable), ownAccount).Get("/admin/account", usersHandler.AccountPage)
		handler.Open(r.With(g.readable), ownAccount).Post("/admin/account/password", usersHandler.UpdatePassword)
		may(roles.Owners).Get("/admin/backups", backupHandler.Page)
		may(roles.Owners).Get("/admin/backups/export", backupHandler.Export)
		g.base.Asking(r.With(noHurry), roles.Owners, g.readable).Post("/admin/backups/import", backupHandler.Import)
	})
}

// zoneInForce says which time zone local is, by its name or, where it has none,
// by how far from UTC it is now. refused is what TZ asks for and was not loaded:
// Go then takes UTC and says nothing.
func zoneInForce(local *time.Location) (zone, refused string) {
	if zone = local.String(); zone == "Local" {
		zone = "UTC" + time.Now().In(local).Format("-07:00")
	}
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); zone == "UTC" && tz != "" && tz != "UTC" {
		refused = tz
	}
	return zone, refused
}

// firstGift says what the first try of a filled-in form got.
func firstGift(s *store.Store) func(string, string, map[string]string) (store.Gift, error) {
	return func(form, key string, data map[string]string) (store.Gift, error) {
		return store.GiftOfSent(s, form, key, data, time.Now())
	}
}
