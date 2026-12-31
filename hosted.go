package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/internal/website"
	"github.com/go-chi/chi/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
)

// The front door of the hosted service: one address for many organizations, each with
// routes() and a database of its own (design of phase 2, §3). Who is asking, and whether
// they are a member, is read at each request, before anything of an organization is
// opened. An error there is never "yes", and never "not there".

// What the main database is to the handlers and the route tables.
var (
	_ handler.AuthStore   = (*service.Main)(nil)
	_ auth.SessionStore   = (*access.Accounts)(nil)
	_ handler.TokensStore = organizationStore{}
	_ mcpserver.Store     = organizationStore{}
	_ handler.Limits      = (*ofservice.Limits)(nil)
	_ handler.NotesTries  = (*ofservice.Limits)(nil)
	_ handler.Featured    = (*ofservice.Limits)(nil) // or every plan would have Twenty
	_ organizationMember  = hostedMember{}
	_ ofservice.Till      = (*stripepay.Client)(nil)
	_ handler.OAuthStore  = organizationStore{}
)

// hostedMember is inOrganization with what is asked about its agents.
type hostedMember struct {
	inOrganization
	ofservice.AgentPages
}

// Agents on the hosted service. A token and a connected app belong to one organization.
// What an app asks before and after it is let in is answered here, for the whole service,
// and letting it in by the organization that is chosen.
//
// Registering is open to anybody, so it is slowed by the place it comes from, on a count of
// its own, and of what is registered from one place and let in by nobody so much is kept, and
// so much of all places together, which is far above what is ever waiting honestly.
const (
	registerBurst     = 10
	registerPerMinute = 10
	appsFromOnePlace  = 20
	appsTogether      = 10_000

	// News of Stripe that is open at one moment, of all places and from one, and how long each
	// has for its body, which Stripe sends at once. Who sends slowly from many places can take
	// all of them all the same, and then Stripe's own is answered 503. Nothing is lost by it:
	// Stripe sends again for days, the return from the payment page asks Stripe itself, and the
	// night compares.
	mostNewsOpen   = 64
	mostNewsOfOne  = 4
	newsBodyWithin = 5 * time.Second
)

// askStripe makes the client of Stripe. It is a variable only for the tests, which put in one of
// their own and never ask the real one.
var askStripe = stripepay.Real

// neededStripe is why the service can't run without Stripe's two settings, "" where it can
// (design E31): nobody could cancel, end a plan or give money back. It names nobody and no sum.
func neededStripe(db *service.Main) (string, error) {
	// runs says whether an organization has a subscription that hasn't ended.
	runs := func(id string) (bool, error) {
		stands, err := db.Standing(id)
		return stands.Subscription != "" && stands.State != pay.Ended, err
	}
	here, err := db.Organizations()
	if err != nil {
		return "", err
	}
	paying := 0
	for _, one := range here {
		is, err := runs(one.ID)
		if err != nil {
			return "", err
		}
		if is {
			paying++
		}
	}
	what := "something is still to be ended or paid back at Stripe"
	switch {
	case paying == 1:
		what = "1 organization pays through Stripe here"
	case paying > 1:
		what = fmt.Sprintf("%d organizations pay through Stripe here", paying)
	default:
		noted, err := stillAtStripe(db, runs)
		if err != nil || !noted {
			return "", err
		}
	}
	return what + ", and STRIPE_KEY and STRIPE_WEBHOOK_SECRET are not set: put them back, or try things on a copy " +
		"in a folder without subscriptions (docs/hosted.md)", nil
}

// stillAtStripe says whether something noted is still to be ended or paid back there: of a
// deleted organization, of a second subscription, or of a plan that is being ended.
func stillAtStripe(db *service.Main, runs func(id string) (bool, error)) (bool, error) {
	seconds, err := db.Seconds()
	if err != nil || slices.ContainsFunc(seconds, func(s service.Second) bool { return !s.PaidBack }) {
		return err == nil, err
	}
	deleted, err := db.BeingDeleted()
	if err != nil {
		return false, err
	}
	for _, one := range deleted {
		if is, err := runs(one.ID); err != nil || is {
			return is, err
		}
	}
	missing, err := db.MissingAll()
	if err != nil {
		return false, err
	}
	for _, id := range missing {
		if one, err := db.Missing(id); err != nil || one.Ending {
			return one.Ending, err
		}
	}
	return false, nil
}

// serveHosted is main for the hosted service: with HOSTED_DIR set, there is no data file
// of an install, and nothing of one.
func serveHosted(cfg config.Config) {
	// It holds hundreds of databases open, and what it no longer uses is collected sooner than
	// Go does by itself. Whoever set GOGC decided for themselves (design E12).
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	db, err := service.Open(cfg.Hosted.Dir)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	// Before anything is written: a start that is refused leaves the folder as it was.
	if cfg.Hosted.StripeKey == "" {
		why, err := neededStripe(db)
		if err != nil {
			why = err.Error()
		}
		if why != "" {
			if err := db.Close(); err != nil {
				log.Printf("closing the database: %v", err)
			}
			fmt.Fprintf(os.Stderr, "Error: %s\n", why)
			os.Exit(1)
		}
	}
	work := new(underway.Work)
	db.Work = work
	stopping := listenForStop(work)
	templates, err := parseTemplates()
	if err != nil {
		log.Fatalf("failed to parse templates: %v", err)
	}
	sweepSignIns(work, db.Accounts)
	var till ofservice.Till // no typed nil: without Stripe there is none
	if cfg.Hosted.StripeKey != "" {
		client, err := askStripe(cfg.Hosted.StripeKey, cfg.Hosted.StripeWebhookSecret)
		if err != nil {
			log.Fatalf("failed to set up Stripe: %v", err)
		}
		till = client
	}
	// With Stripe the first look at it says this, once it is known.
	if till == nil {
		if _, err := db.FirstPlan(); errors.Is(err, service.ErrNotOpen) {
			log.Print(`there is no first plan yet, so nobody can sign up: make one with "formward plan set <plan> <setting=value>... first=yes"`)
		} else if err != nil {
			log.Print(err)
		}
	}

	sending, cutSending := context.WithCancel(context.Background())
	defer cutSending()
	d := newDoor(hostedDeps{cfg: cfg, main: db, templates: templates, work: work, sending: sending, limits: orgs.Usual, till: till})
	// Each closing writes a log into its data file.
	defer func() {
		if err := errors.Join(d.orgs.Close(), db.Close()); err != nil {
			log.Printf("closing the databases: %v", err)
		}
	}()
	var files syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &files); err != nil {
		log.Printf("how many files may be open: %v", err)
	} else if said := fewFiles(uint64(files.Cur), orgs.Usual.Most+orgs.Usual.Behind); said != "" {
		log.Print(said)
	}
	d.behind.Start()
	listenAndServe(cfg.ListenAddr, d, work, stopping, cutSending)
}

// sentByOthers says whether another site's page, or a program, sends to an address. Every
// other one takes a form from the service's own pages alone, so that a later one does too.
func sentByOthers(path string) bool {
	return strings.HasPrefix(path, "/f/") || // the form on a visitor's own site
		strings.HasPrefix(path, "/w/") || // and their waitlist
		path == "/mcp" || // a program, which shows a token and no cookie
		path == stripeNews || // Stripe, which proves each of its news
		path == oauth.PathRegister || path == oauth.PathToken // an app, from anywhere, with no cookie
}

// tellsHTTPSAlone has every answer of a service that is reached with https tell the browser to
// come with https alone for a year. The domains below this one are not the service's to decide
// about.
func tellsHTTPSAlone(base string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if !strings.HasPrefix(base, "https://") {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
			next.ServeHTTP(w, r)
		})
	}
}

// fromItsOwnPages refuses what a browser says another site's page sent: a POST made there
// would act here with whatever this browser keeps, or leave it something to keep. One that
// says nothing of where it comes from is let through. base is trusted by name, for a proxy
// that rewrites the host.
func fromItsOwnPages(base string) func(http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	if at, err := url.Parse(base); err == nil && at.Host != "" {
		if err := protection.AddTrustedOrigin(at.Scheme + "://" + at.Host); err != nil {
			log.Printf("BASE_URL is trusted as no origin: %v", err)
		}
	}
	return func(next http.Handler) http.Handler {
		protected := protection.Handler(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if sentByOthers(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			protected.ServeHTTP(w, r)
		})
	}
}

// hostedDeps is what the front door is made of.
type hostedDeps struct {
	cfg       config.Config
	main      *service.Main
	templates map[string]*template.Template
	guard     reach.Guard // how a webhook finds and reaches its address; nil parts are the system's
	work      *underway.Work
	sending   context.Context // ends the emails that a stop can't wait for; nil is none
	limits    orgs.Limits
	now       func() time.Time // for what is open; nil is time.Now
	till      ofservice.Till   // Stripe, nil where it isn't set up
	beyond    time.Duration    // for a body beyond what is kept, once its organization is open; 0 is the usual

	// takeOut writes everything of an organization into a file; nil is takeout.Write. room is how
	// many bytes are free in a folder; nil asks the system.
	takeOut func(ctx context.Context, w io.Writer, main *service.Main, id string, own *store.Store) error
	room    func(dir string) (free uint64, err error)
	// texts fills in the legal texts, the terms first; nil is legalPages.
	texts func(config.Config) ([]legal.Page, error)
}

// door answers for the whole service.
type door struct {
	http.Handler
	orgs   *orgs.Orgs
	behind *ofservice.Background // what goes on when nobody asks; serveHosted starts it
}

// hosting is what the door answers with.
type hosting struct {
	hostedDeps
	orgs     *orgs.Orgs
	visitors handler.VisitorPages
	// unknown limits who sends to addresses that nobody has, and refused who presents
	// tokens that nobody has. Every other limit is an organization's own.
	unknown, refused *ratelimit.Limiter
	// unfinished counts the posts of visitors that are under way, by place, and visitorsKept
	// those that are kept in memory, each as large as one may be. A post keeps its share until
	// it is answered, not only until it is read. That is enough: what comes when all is taken is
	// read with its organization open for no longer than readOpen, so holds no place for long,
	// and nothing kept here waits for a sender. kept counts the bodies of
	// members and agents that each organization has kept, and held how much that is of all.
	unfinished ratelimit.AtOnce
	// rooms is what is being written on the disk, of all organizations. uploading counts the
	// files of freebies that each sends, and uploadingAll those of all.
	rooms                   sqlfile.Rooms
	uploading, uploadingAll ratelimit.AtOnce
	visitorsKept            ratelimit.AtOnce
	kept                    ratelimit.AtOnce
	// newsFrom counts Stripe's news that is open, by place, and newsOpen all of it.
	newsFrom, newsOpen ratelimit.AtOnce
	held               atomic.Int64
	// tests limits the test messages of an organization, whether or not it is open.
	tests    *ratelimit.Limiter
	signIns  handler.AuthHandler // of the whole service, given the root of each request
	accounts *ofservice.Accounts // the pages of the service's own, and its count of wrong passwords
	// senders is kept here, so that it stays while a database is closed.
	senders *screen.Repeats
	// made holds the new tokens of every organization until they are shown.
	made *handler.MadeTokens
	// turns is how every organization calls Twenty, behind the guard: one run at a time and
	// 60 calls a minute for an address and a key, whoever asks.
	turns *twenty.Turns
	// webhook is the one sender of every organization, behind the guard.
	webhook handler.WebhookSender
	// judge says of an address that was typed whether the service may call it.
	judge func(address string, lookingUp bool) error
	// behind is what the service does when nobody asks.
	behind *ofservice.Background
	// exports makes the files with everything of an organization.
	exports *ofservice.Exports
}

// noCounts fills the sidebar of a page that has none.
type noCounts struct{}

func (noCounts) NavCounts(access.FormScope) (store.NavCounts, error) { return store.NavCounts{}, nil }

// testSendsAMinute is how many test messages of its chat addresses an organization may send.
const testSendsAMinute = 10

// legalPages are the legal texts, filled in: who runs the service and who helps from the
// settings, and each number from what keeps to it.
func legalPages(cfg config.Config) ([]legal.Page, error) {
	of, helpers := cfg.Hosted, helpersOf(cfg)
	var since time.Time
	const day = 24 * time.Hour
	return legal.Pages(legal.Values{
		Name: of.Name, Kind: "a " + of.Kind, Address: of.Address, Contact: of.Contact, Site: cfg.BaseURL, Law: of.Law, Currency: of.Currency,
		Helpers: helpers, NoticeDays: legal.NoticeDays, BackupDays: of.KeepBackups, LogDays: of.KeepLogs, VisitDays: of.KeepVisits,
		TriesAgainDays: int(pay.TriesAgain(since).Sub(since) / day), UnpaidEndsDays: int(pay.EndsUnpaid(since).Sub(since) / day),
		SessionDays: int(auth.SessionLife / day), KnownBrowserDays: ofservice.KnownBrowserDays, InviteDays: ofservice.InviteDays,
		ExportDays: ofservice.ExportDays, Counts: of.OpenPanelURL != "", VerifyHours: ofservice.VerifyHours, QuestionHours: ofservice.QuestionHours, UsedLinkMinutes: ofservice.UsedLinkMinutes, MarkDays: service.MisuseDays, LetterDays: service.LetterDays,
	})
}

// helpersOf are the companies that help to run the service, as the settings name them.
func helpersOf(cfg config.Config) []legal.Helper {
	helpers := make([]legal.Helper, len(cfg.Hosted.Helpers))
	for i, one := range cfg.Hosted.Helpers {
		helpers[i] = legal.Helper(one)
	}
	return helpers
}

// newDoor opens no organization yet, and doesn't listen.
func newDoor(d hostedDeps) *door {
	d.main.Work = d.work
	d.main.Agents.Work, d.main.Key = d.work, []byte(d.cfg.SecretKey)
	asOnTheService(d.templates)
	// What visitors and members type is theirs: the log of the service has none of it.
	d.work.HideWords()
	limit := func(burst, perMinute int) *ratelimit.Limiter {
		return ratelimit.Running(burst, perMinute, time.Now, d.work)
	}
	var root string // the pages of the whole service are below no organization's
	base := handler.Base{Nav: noCounts{}, SecretKey: d.cfg.SecretKey, BaseURL: d.cfg.BaseURL, Version: version,
		AssetVer: assetVersion(), Templates: d.templates, Root: root, Hosted: true}

	// Whoever signs up chooses the address a webhook calls.
	d.guard.Own = d.cfg.Hosted.Own

	// The settings were checked at the start, so what is left to go wrong is in the program.
	if d.texts == nil {
		d.texts = legalPages
	}
	pages, err := d.texts(d.cfg)
	if err != nil {
		panic(err)
	}
	clock := d.now
	if clock == nil {
		clock = time.Now
	}
	// What OpenPanel is told: from here on, so that no step of this start is missed.
	options := ofservice.Options{Store: d.main, Work: d.work, Templates: d.templates, AssetVer: base.AssetVer,
		SecretKey: d.cfg.SecretKey, BaseURL: d.cfg.BaseURL, Terms: pages[0].Version, Texts: pages, Now: d.now, Contact: d.cfg.Hosted.Contact, Sells: d.till != nil}
	var h *hosting
	counting := countsSteps(d, clock, &options)
	options.Make = func(id string) error { return h.orgs.Make(id) }
	options.Left = func(ids []string) { h.behind.Left(ids) }
	options.Open = func(ctx context.Context, id string, do func(*orgs.Org) error) error { return h.orgs.Use(ctx, id, do) }
	if m := newMailer(d.cfg, d.sending, ""); m != nil {
		m.ReplyTo = d.cfg.Hosted.Contact // of the service's own emails; an organization's have no such head
		options.Mailer = m
	}
	// Wrong passwords are counted once for the whole service: every organization's
	// address leads to the same accounts.
	options.Agents = func(userID string) ([]access.OAuthGrant, error) { return h.serviceAgents(userID) }
	accounts := ofservice.New(options)

	if d.beyond == 0 {
		d.beyond = readOpen
	}
	h = &hosting{
		hostedDeps:   d,
		visitors:     handler.VisitorPages{Templates: d.templates, AssetVer: base.AssetVer},
		unknown:      limit(d.cfg.RateBurst, d.cfg.RatePerMinute),
		refused:      limit(mcpRateBurst, mcpRatePerMinute),
		unfinished:   ratelimit.AtOnce{Most: unfinishedFromOnePlace},
		visitorsKept: ratelimit.AtOnce{Most: heldAhead / maxBody},
		uploading:    ratelimit.AtOnce{Most: uploadsOfOneOrganization},
		uploadingAll: ratelimit.AtOnce{Most: uploadsOfAllOrganizations},
		kept:         ratelimit.AtOnce{Most: keptForOne},
		newsFrom:     ratelimit.AtOnce{Most: mostNewsOfOne},
		newsOpen:     ratelimit.AtOnce{Most: mostNewsOpen},
		signIns:      handler.AuthHandler{Base: base, Store: d.main, Service: accounts},
		accounts:     accounts,
		senders:      screen.NewRepeats(sendersKnown, d.now),
		made:         handler.NewMadeTokens(),
		webhook:      webhook.NewGuardedSender(d.guard),
		turns:        &twenty.Turns{Guard: d.guard},
		judge:        judgeBy(d.guard),
	}
	h.tests = ratelimit.Running(testSendsAMinute, testSendsAMinute, clock, d.work)
	h.orgs = orgs.New(orgs.Options{Dir: d.cfg.Hosted.Dir, Limits: d.limits, Now: d.now, Work: d.work, IDs: h.ids, Ready: h.ready,
		ToMake: h.toMake, Made: d.main.DatabaseMadeLater})
	h.exports = ofservice.NewExports(ofservice.ExportOptions{Main: d.main, Orgs: h.orgs, Work: d.work, Dir: d.cfg.Hosted.Dir,
		Accounts: h.accounts, TakeOut: d.takeOut, Room: d.room, Rooms: &h.rooms})
	h.behind = ofservice.NewBackground(ofservice.BackgroundOptions{Main: d.main, Orgs: h.orgs, Work: d.work, Now: d.now,
		// As long as a night may take: the others of the night are done long before.
		ComparingFor: time.Hour,
		Webhook:      h.webhook, Turns: h.turns, Accounts: h.accounts, Site: d.cfg.BaseURL, Exports: h.exports, Till: d.till, Until: d.sending, Texts: pages, Helpers: helpersOf(d.cfg),
		// Who left is off the forms at once, and at night where that failed or was cut off.
		Nightly: []ofservice.Nightly{{Name: "who left", Do: func(_ context.Context, o *orgs.Org) error {
			return ofservice.SettleLeavers(d.main, o.ID, o.Store)
		}}},
		Emails: func(organization string) ofservice.Emails {
			root, ok := urlsafe.Root(organization)
			if m := newMailer(d.cfg, d.sending, root); ok && m != nil {
				return m
			}
			return nil
		}})

	r := newRouterFor(d.work, databaseAnswers(d.work, d.main), d.templates, root, true, tellsHTTPSAlone(d.cfg.BaseURL), handler.CountByPlace, fromItsOwnPages(d.cfg.BaseURL))
	var success handler.AdminHandler
	success.Base = base
	mountVisitors(r, h.visitors, posted{do: h.visitor("formID", false)}, posted{do: h.visitor("waitlistID", true)},
		h.leaving(&handler.LeaveHandler{Pages: h.visitors}),
		// The ready-made form is loaded by customers' pages, and is no page to be found by itself.
		posted{through: chi.Middlewares{noIndex}, do: h.whose("formID", h.visitors.ReadyClosed, h.visitors.ReadyClosed, h.visitors.ReadyUnavailable, h.visitors.ReadyTooMany)},
		h.thanks(), staticHandler(true), success)
	accounts.Routes(r, handler.ReadableForm(d.templates, base.AssetVer, root, readsItsOwnBody(root)))
	if d.till != nil {
		handler.Open(r, "Stripe, which proves each of its news").Post("/stripe/news", h.stripeTells) // written out: the browser tests read the addresses
	}
	if d.cfg.MCPEnabled {
		handler.Open(r, agentsAsk).Handle("/mcp", h.agents())
		if d.cfg.MCPOAuth {
			h.apps(r)
		}
	}
	// What was given under another setting of SERVICE_OWNER ends here, before anything is answered.
	if err := h.endAgentsOfBefore(); err != nil {
		panic(err)
	}
	if d.cfg.Hosted.Owner != "" {
		h.mountOwner(r, r.NotFoundHandler())
	}
	// The sign-in pages, and whatever somebody who is not signed in is answered: at the
	// addresses of old links, and below an organization, where members are handed on.
	paying := pageHandlers{organization: organizationPages{paying: d.till != nil}}
	// At "/" whoever is not signed in gets the website, and whoever is the app.
	site := website.Site{Templates: d.templates, AssetVer: base.AssetVer, BaseURL: d.cfg.BaseURL, Legal: pages, Counts: d.cfg.Hosted.OpenPanelURL != ""}
	if d.till != nil {
		site.ForSale = func() (handler.ForSale, error) { return ofservice.ForSale(d.main) }
	}
	countsVisits(&site, counting, d.cfg.BaseURL)
	site.Routes(r)
	// Written out: the browser tests read the addresses. An install sends one a week, and tries again a day later.
	fewReports := rateLimitMiddleware(limit(reportsAtOnce, reportsAMinute))
	handler.Open(r.With(fewReports), "an install whose owner turned it on").Post("/usage/weekly", counting.TakeReport)
	r.Group(func(r chi.Router) {
		gate := h.gate(h.leadOn)
		gate.home = h.websiteOr(site.Home, gate.home)
		handler.Open(r, signingIn).Head("/", gate.home)
		appRoutes(r, gate, paying, true)
	})
	r.Route("/o/{org}", func(r chi.Router) {
		r.Use(h.members)
		appRoutes(r, h.gate(h.notThere), paying, true)
	})
	return &door{Handler: r, orgs: h.orgs, behind: h.behind}
}

func (h *hosting) ids() ([]string, error) {
	all, err := h.main.Organizations()
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(all))
	for i, one := range all {
		ids[i] = one.ID
	}
	return ids, nil
}

// toMake says whether an organization's database is still to be made.
func (h *hosting) toMake(id string) (bool, error) {
	o, err := h.main.Organization(id)
	if errors.Is(err, service.ErrNotFound) {
		return false, nil
	}
	return o.DatabaseToMake, err
}

// ready makes what answers for an organization whose database was just opened.
func (h *hosting) ready(o *orgs.Org) error {
	root, ok := urlsafe.Root(o.ID)
	if !ok {
		return errors.New("no organization has such an id")
	}
	cfg := h.cfg
	d := serverDeps{rooms: &h.rooms, room: h.room, place: h.placeFor(o.ID), whole: h.work, store: o.Store, people: h.main.For(o.ID), cfg: cfg, templates: h.templates, webhook: h.webhook, turns: h.turns, work: o.Work, root: root,
		screener: h.senders.For(o.ID), member: hostedMember{inOrganization{h.main, o.ID}, ofservice.AgentPages{Main: h.main, ID: o.ID, Contact: cfg.Hosted.Contact, Clock: h.now, Sells: h.till != nil}},
		made: h.made,
		account: func(base handler.Base) accountPages {
			page := &handler.UsersHandler{Base: base, Store: h.main, Tries: h.accounts, Agents: h.serviceAgents}
			return accountPages{page: h.accounts.AccountPage(page), password: page.UpdatePassword, email: h.accounts.ChangeEmail(page),
				ask: h.accounts.AskDelete(page.ShowDeleting), delete: h.accounts.Delete(page.ShowDeleting)}
		},
		organization: func(base handler.Base) organizationPages {
			page := &ofservice.Organization{Base: base, ID: o.ID, Accounts: h.accounts, Main: h.main, Store: o.Store, Exports: h.exports, Behind: h.behind}
			return organizationPages{paying: h.till != nil, choose: page.ChoosePlan, payPage: page.PayPage, pay: page.Pay, card: page.Card, keep: page.Keep, noPage: page.NotFound,
				extra: page.Extra, stopExtra: page.StopExtra, keepExtra: page.KeepExtra, extraCard: page.ExtraCard,
				billing: page.Billing, fix: page.Fix, press: page.Press, fixCard: page.FixCard, invoice: page.Invoice, billCard: page.BillCard, receipts: page.SendReceipts, cancel: page.Cancel,
				settings: page.Settings, rename: page.Rename, leave: page.Leave, newPage: page.NewPage, create: page.Create,
				members: page.Members, invitePage: page.InvitePage, invite: page.SendInvite, role: page.SetRole, remove: page.Remove,
				again: page.InviteAgain, takeBack: page.InviteBack, plan: page.Plan,
				data: page.Data, prepare: page.Prepare, file: page.File, question: page.Question, delete: page.Delete,
				head: page.SettingsHead}
		},
		limits:   h.behind.Limits(o),
		judge:    h.judge,
		unknown:  h.unknown,
		from:     h.behind.From(o.ID),
		named:    h.behind.MadeWith(o),
		consents: h.accounts.Consents(h.behind, o.ID),
		// The list of what follows a submit asks of all its addresses at once.
		endedAmong: h.accounts.EndedAmong(h.behind, o.ID),
		mayTest: func() string {
			if h.tests.Allow(o.ID) {
				return ""
			}
			return ofservice.TooManyTries
		}}
	if h.till != nil {
		d.owed = h.behind.Owed(o.ID)
	}
	if m := newMailer(cfg, h.sending, root); m != nil {
		// What goes out about a message or a sign-up goes by the plan, asked before each.
		planned := h.behind.Mail(o.ID, m)
		d.mailer, d.confirms, d.sendMailer = planned, planned, m
	}
	worker := newWorker(cfg, o.Store, o.Work, d.sendMailer)
	worker.Organization = d.from
	h.behind.StartSender(o, worker)
	d.worker, d.waitlists, d.leaving = worker, h.behind.Waitlists(o.ID, o.Store), h.behind.Leaving(o.ID, o.Store)
	d.sending = h.sending
	o.Serves = routes(d)
	return nil
}

// judgeBy is handler.AdminHandler.Judge for the guard of the service. Without looking up, a name
// is one that nothing is found for, which is taken as it is.
func judgeBy(g reach.Guard) func(string, bool) error {
	return func(address string, lookingUp bool) error {
		by := g
		if !lookingUp {
			by.Lookup = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("not looked up") }
		}
		return by.Judge(address)
	}
}

// inOrganization is what the main database says of one organization and its people, read
// each time it is asked.
type inOrganization struct {
	main *service.Main
	id   string
}

func (o inOrganization) Who(userID string) (roles.Who, error) {
	return ofservice.Who(o.main, o.id, userID)
}

func (o inOrganization) Organization() (string, []string, error) {
	organization, err := o.main.Organization(o.id)
	if err != nil {
		return "", nil, err
	}
	members, err := o.main.Members(o.id)
	if err != nil {
		return "", nil, err
	}
	var helpers []string
	for _, one := range members {
		if roles.As(one.Role).Can(roles.People) {
			helpers = append(helpers, one.Email)
		}
	}
	return organization.Name, helpers, nil
}

// Places is the menu that changes between organizations, as somebody sees it here.
func (o inOrganization) Places(userID string) ([]handler.MenuPlace, error) {
	return ofservice.Places(o.main, o.id, userID)
}

// handOn gives a request to another router, which reads its address from the start.
func handOn(to http.Handler, w http.ResponseWriter, r *http.Request) {
	to.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, (*chi.Context)(nil))))
}

// serve has an organization answer. When its database can't be opened, the log names it and
// failed answers instead, or gone where it is being deleted. Whoever sends something and leaves
// at once has it kept all the same: once it is read, their going ends nothing before the
// organization answers, and the wait for a place is as long as anybody's. What body follows
// has, if it has not all come by then, readOpen from the moment the organization is open. nil
// is nothing to limit.
func (h *hosting) serve(w http.ResponseWriter, r *http.Request, id string, body *coming, gone, failed func()) {
	until := r.Context()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		until = context.WithoutCancel(until)
	}
	if err := h.orgs.Use(until, id, func(o *orgs.Org) error {
		if body != nil && !body.over {
			readUntil(w, time.Now().Add(h.beyond))
		}
		handOn(o.Serves, w, r)
		return nil
	}); err != nil {
		// One that was deleted since the door is answered as at the door.
		if _, e := h.main.Organization(id); errors.Is(e, service.ErrNotFound) {
			gone()
			return
		}
		log.Print(err)
		failed()
	}
}

// stripeTells hands Stripe's news on, so much of it at one moment and each with so long for its
// body: whoever sends some and doesn't end keeps nobody else's out, and costs little. Stripe
// sends again what finds no place, of which nothing is read.
func (h *hosting) stripeTells(w http.ResponseWriter, r *http.Request) {
	busy := func() { http.Error(w, "try again", http.StatusServiceUnavailable) }
	one, ok := h.newsFrom.Take(handler.CountedAs(r))
	if !ok {
		busy()
		return
	}
	defer one()
	all, ok := h.newsOpen.Take("")
	if !ok {
		busy()
		return
	}
	defer all()
	readUntil(w, time.Now().Add(newsBodyWithin))
	h.behind.TakeNews(w, r)
}

// visitor hands a post to the organization whose form or waitlist it is for.
func (h *hosting) visitor(param string, waitlist bool) http.HandlerFunc {
	return h.whose(param,
		func(w http.ResponseWriter, r *http.Request) { h.visitors.Closed(w, r, waitlist) },
		func(w http.ResponseWriter, r *http.Request) { h.visitors.Gone(w, r, waitlist) },
		func(w http.ResponseWriter, r *http.Request) { h.visitors.Unavailable(w, r, waitlist) },
		func(w http.ResponseWriter, r *http.Request) { h.visitors.TooManyPosts(w, r, waitlist) })
}

// leaving is visitor for the link to leave a waitlist, answered as its own handler answers.
func (h *hosting) leaving(page *handler.LeaveHandler) http.HandlerFunc {
	return h.whose("waitlistID", nil, page.Nobody, page.Unavailable, page.TooMany)
}

// whose hands what a visitor asks on to the organization that the address in param is of. closed
// answers for one that is suspended; nil is what goes on also then.
func (h *hosting) whose(param string, closed, gone, unavailable, tooMany http.HandlerFunc) http.HandlerFunc {
	return h.whoseWithin(nil, param, closed, gone, unavailable, tooMany)
}

// noIndex asks search engines to keep an answer out of what they list.
func noIndex(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex")
		next.ServeHTTP(w, r)
	})
}

// whoseWithin is whose with so many at once of one organization, counted once it is known whose
// the address is; nil counts none.
func (h *hosting) whoseWithin(ofOne *ratelimit.AtOnce, param string, closed, gone, unavailable, tooMany http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var suspended bool
		id, err := h.main.OrganizationAt(chi.URLParam(r, param), &suspended)
		switch {
		case errors.Is(err, service.ErrNotFound):
			if !h.unknown.Allow(handler.CountedAs(r)) {
				tooMany(w, r)
				return
			}
			gone(w, r)
		case err != nil:
			log.Printf("front door: %v", err)
			unavailable(w, r)
		default:
			if closed != nil && suspended {
				closed(w, r)
				return
			}
			if ofOne != nil {
				over, ok := ofOne.Take(id)
				if !ok {
					tooMany(w, r)
					return
				}
				defer over()
			}
			// What sends nothing takes no place of the posts, however long its answer takes.
			if !hasBody(r) {
				h.serve(w, r, id, nil, func() { gone(w, r) }, func() { unavailable(w, r) })
				return
			}
			done, ok := h.unfinished.Take(handler.CountedAs(r))
			if !ok {
				tooMany(w, r)
				return
			}
			body := follow(r)
			if free, ok := h.visitorsKept.Take(""); ok {
				defer free()
				r = handler.ReadAhead(w, r)
				done()
			} else {
				defer done() // it is unfinished until the organization has read it
			}
			h.serve(w, r, id, body, func() { gone(w, r) }, func() { unavailable(w, r) })
		}
	}
}

// So many files of freebies are taken at once, as each lies on the disk while it comes.
const uploadsOfOneOrganization, uploadsOfAllOrganizations = 2, 8

// placeFor counts one more upload of an organization, unless it or all have their number.
func (h *hosting) placeFor(id string) func() (func(), bool) {
	return func() (func(), bool) {
		own, ok := h.uploading.Take(id)
		if !ok {
			return nil, false
		}
		one, ok := h.uploadingAll.Take("")
		if !ok {
			own()
			return nil, false
		}
		return func() {
			one()
			own()
		}, true
	}
}

// So that the forms of one organization don't take every place of a download.
const downloadsOfOneOrganization = 16

// thanks asks the organization of a form for its page of thanks.
func (h *hosting) thanks() thanksRoutes {
	whose := posted{do: h.whose("formID", h.visitors.ThanksClosed, h.visitors.ThanksGone, h.visitors.ThanksUnavailable, h.visitors.ThanksTooMany)}
	file := posted{do: h.whoseWithin(&ratelimit.AtOnce{Most: downloadsOfOneOrganization}, "formID", h.visitors.ThanksClosed, h.visitors.ThanksGone, h.visitors.ThanksUnavailable, h.visitors.ThanksTooMany)}
	file.through = fewAtOnce(h.visitors.ThanksTooMany)
	return thanksRoutes{whose, file, whose}
}

// notThere is the answer to whoever asks for what is not theirs: the same as for what
// never was, and naming no organization.
func (h *hosting) notThere(w http.ResponseWriter, r *http.Request) {
	h.signIns.NotFound(w, r)
}

// trouble is the answer when it can't be told who is asking, or the organization can't
// be opened.
func (h *hosting) trouble(w http.ResponseWriter) {
	w.Header().Set("Retry-After", auth.RetryAfter)
	handler.ErrorPage(w, h.templates, "500.html", http.StatusServiceUnavailable, "Something went wrong", h.signIns.AssetVer, "")
}

// inOneOrder writes the methods of a "405" in one order. The router takes them from a
// map, so that what is answered for two organizations would differ by chance.
type inOneOrder struct{ http.ResponseWriter }

func (o inOneOrder) WriteHeader(status int) {
	slices.Sort(o.Header()["Allow"])
	o.ResponseWriter.WriteHeader(status)
}

// Unwrap lets the limit on a body reach the connection.
func (o inOneOrder) Unwrap() http.ResponseWriter { return o.ResponseWriter }

// members hands the request of a member on to their organization. Whoever is signed out
// goes on to the gate, and so does everybody who signs in or out.
func (h *hosting) members(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "org")
		root, ok := urlsafe.Root(id)
		if !ok {
			h.notThere(w, r)
			return
		}
		token, signedIn := auth.GetSessionToken(r)
		if !signedIn || r.URL.Path == root+"/admin/login" || r.URL.Path == root+"/admin/logout" {
			next.ServeHTTP(inOneOrder{w}, r)
			return
		}
		userID, err := h.main.GetSession(token)
		if errors.Is(err, service.ErrNotFound) {
			next.ServeHTTP(inOneOrder{w}, r)
			return
		}
		var who roles.Who
		var suspended bool // read with the membership, and handed on to the page
		if err == nil {
			var role service.Role
			role, err = h.main.Role(id, userID, &suspended)
			who = roles.As(roles.Role(role))
			if errors.Is(err, service.ErrNotFound) {
				// An account that was deleted a moment ago has no session any more: that is for
				// the sign-in, and no missing page.
				if _, still := h.main.GetSession(token); errors.Is(still, service.ErrNotFound) {
					next.ServeHTTP(inOneOrder{w}, r)
					return
				}
				// Leaving, pressed twice or by who was never in, leads on as leaving does, and says
				// nothing: one that is there and one that never was are answered alike.
				// An owner whose first press deleted it reads that it is.
				if r.Method == http.MethodPost && r.URL.Path == root+"/admin/organization/delete" && h.accounts.ReadsDeleted(w, r, id, userID) {
					return
				}
				if r.Method == http.MethodPost && (r.URL.Path == root+"/admin/organization/leave" || r.URL.Path == root+"/admin/organization/delete") {
					root := h.accounts.LedOnFrom(w, userID) // of another one, or none
					http.Redirect(w, r, root+"/admin", http.StatusSeeOther)
					return
				}
				h.notThere(w, r)
				return
			}
		}
		if err != nil {
			log.Printf("front door: can't check who is asking: %v", err)
			h.trouble(w)
			return
		}
		// Where an old link leads. It lets nobody in, so a failure keeps nobody out.
		h.main.SetLastUsedLater(id, userID)
		if h.asksTerms(w, r, root, userID) {
			return
		}
		ctx := roles.With(r.Context(), who)
		if suspended {
			if !goesOnSuspended(r, root, who) {
				h.accounts.ShutPage(r.Context(), w, id, userID)
				return
			}
			// What goes on is shown without the menu, and says whose it is.
			of, err := h.main.Organization(id)
			if err != nil {
				log.Printf("front door: organization %s: %v", id, err)
				h.trouble(w)
				return
			}
			ctx = handler.WithSuspended(ctx, of.Name)
		}
		// An upload takes its time, and reads it itself.
		var body *coming
		if !readsItsOwnBody(root)(r.URL.Path) {
			body = follow(r)
			defer h.keep(r, id, maxBody)()
		}
		h.serve(w, r.WithContext(ctx), id, body, func() {
			if r.Method == http.MethodPost && r.URL.Path == root+"/admin/organization/delete" && h.accounts.ReadsDeleted(w, r, id, userID) {
				return
			}
			h.notThere(w, r)
		}, func() { h.trouble(w) })
	})
}

// goesOnSuspended says of a request of a member whether it is answered for a suspended organization as for
// any other (design E6): what is about a person, and taking everything along, leaving, deleting it or single
// forms, and beginning another. Whoever may not take it along or delete is told that it is suspended.
func goesOnSuspended(r *http.Request, root string, who roles.Who) bool {
	path, ok := strings.CutPrefix(r.URL.Path, root+"/admin/")
	switch {
	case !ok:
		return false
	case path == "account" || strings.HasPrefix(path, "account/"), path == "organizations/new":
		return true
	case path == "organization/leave":
		return r.Method == http.MethodPost
	case path == "organization/data" || path == "organization/data/file":
		return who.Can(roles.TakeAll)
	case path == "organization/delete":
		return who.Can(roles.DeleteOrganization)
	case path == "organization/forms":
		return r.Method == http.MethodGet && who.Can(roles.Forms)
	}
	// The button of that list: one form, and nothing else of it.
	if form, ok := strings.CutPrefix(path, "forms/"); ok {
		id, ok := strings.CutSuffix(form, "/delete")
		return ok && id != "" && !strings.Contains(id, "/") && r.Method == http.MethodPost && who.Can(roles.Forms)
	}
	return false
}

// gate is the sign-in of the whole service, at the root that the request names: "" at an
// address from before there were organizations. Past it stands beyond alone.
func (h *hosting) gate(beyond http.HandlerFunc) signInGate {
	rootOf := func(r *http.Request) string {
		root, _ := urlsafe.Root(chi.URLParam(r, "org")) // "" for an old link
		return root
	}
	at := func(r *http.Request) *handler.AuthHandler {
		a := h.signIns
		a.Root = rootOf(r)
		return &a
	}
	// each makes a middleware for the root of the request it serves.
	each := func(make func(r *http.Request, next http.Handler) http.Handler) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { make(r, next).ServeHTTP(w, r) })
		}
	}
	logout := func(w http.ResponseWriter, r *http.Request) { at(r).Logout(w, r) }
	return signInGate{
		base: h.signIns.Base,
		home: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, at(r).Root+"/admin", http.StatusFound)
		},
		loginPage:   func(w http.ResponseWriter, r *http.Request) { at(r).LoginPage(w, r) },
		loginSubmit: func(w http.ResponseWriter, r *http.Request) { at(r).LoginSubmit(w, r) },
		logout:      logout,
		readable: each(func(r *http.Request, next http.Handler) http.Handler {
			root := rootOf(r)
			return handler.ReadableForm(h.templates, h.signIns.AssetVer, root, readsItsOwnBody(root))(next)
		}),
		leaving: each(func(r *http.Request, next http.Handler) http.Handler {
			return auth.RequireAuth(h.main, rootOf(r), http.HandlerFunc(logout))(next)
		}),
		signedIn: each(func(r *http.Request, _ http.Handler) http.Handler {
			return requireSignIn(h.main, rootOf(r), at(r).Base)(beyond)
		}),
	}
}

// websiteOr answers with the website for whoever is not signed in, and with app for whoever
// is. A sign-in that can't be checked is neither.
func (h *hosting) websiteOr(website, app http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := auth.GetSessionToken(r)
		if !ok {
			website(w, r)
			return
		}
		switch _, err := h.main.GetSession(token); {
		case errors.Is(err, service.ErrNotFound):
			website(w, r)
		case err != nil:
			log.Printf("front door: can't check who is asking: %v", err)
			h.trouble(w)
		default:
			app(w, r)
		}
	}
}

// lastUsedFor is the organization that leadOn leads to: the one used last, and for the page
// before a payment the one used last of those whose plan they may change.
func (h *hosting) lastUsedFor(r *http.Request, userID string) (string, error) {
	var payers []roles.Role
	if strings.HasPrefix(r.URL.Path, h.signIns.Root+"/admin/plan/choose/") {
		payers = slices.DeleteFunc(slices.Clone(roles.All), func(role roles.Role) bool {
			return !roles.As(role).Can(roles.ChangePlan)
		})
	}
	return h.main.LastUsed(userID, payers...)
}

// leadOn sends an old link, from a bookmark or an email, on to the organization used
// last. Nothing is done at one: which organization it would be done in is a guess.
func (h *hosting) leadOn(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if ok && h.asksTerms(w, r, h.signIns.Root, user.ID) {
		return
	}
	// The one thing that is done outside an organization: naming one.
	if ok && r.Method == http.MethodPost && r.URL.Path == h.signIns.Root+"/admin/organizations/new" {
		handler.ReadableForm(h.templates, h.signIns.AssetVer, "", readsItsOwnBody(""))(http.HandlerFunc(h.accounts.CreateFirst)).ServeHTTP(w, r)
		return
	}
	// One's account is of no organization either. Whoever is in none deletes it here.
	deleting := r.URL.Path == h.signIns.Root+"/admin/account/delete"
	if ok && deleting && r.Method == http.MethodPost {
		handler.ReadableForm(h.templates, h.signIns.AssetVer, "", readsItsOwnBody(""))(h.accounts.Delete(h.accounts.BareQuestion)).ServeHTTP(w, r)
		return
	}
	if !ok || r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.notThere(w, r)
		return
	}
	id, err := h.lastUsedFor(r, user.ID)
	if errors.Is(err, service.ErrNotFound) {
		if deleting {
			h.accounts.AskDelete(h.accounts.BareQuestion)(w, r)
			return
		}
		h.accounts.NoOrganization(w, r)
		return
	}
	if err != nil {
		log.Printf("front door: %v", err)
		h.trouble(w)
		return
	}
	root, ok := urlsafe.Root(id)
	if !ok {
		h.notThere(w, r)
		return
	}
	http.Redirect(w, r, root+r.URL.RequestURI(), http.StatusFound)
}

// agents answers /mcp: the token says which organization it is in. Whoever has none that
// is known is answered as an install answers them, and opens nothing.
func (h *hosting) agents() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		why := mcpauth.ErrInvalidToken
		if f := strings.Fields(r.Header.Get("Authorization")); len(f) == 2 && strings.EqualFold(f[0], "bearer") {
			id, _, err := h.main.OrganizationOfToken(f[1])
			switch {
			case err == nil:
				// The token stays: opened again, it works again.
				switch is, err := ofservice.IsSuspended(h.main, id); {
				case err != nil:
					log.Printf("mcp: organization %s: %v", id, err)
					w.Header().Set("Retry-After", auth.RetryAfter)
					http.Error(w, errTokensUnread.Error(), http.StatusServiceUnavailable)
					return
				case is:
					http.Error(w, "the organization is suspended", http.StatusForbidden)
					return
				}
				body := follow(r)
				defer h.keep(r, id, mcpserver.MaxRequestBody)()
				unread := func() {
					w.Header().Set("Retry-After", auth.RetryAfter)
					http.Error(w, errTokensUnread.Error(), http.StatusServiceUnavailable)
				}
				h.serve(w, r, id, body, unread, unread)
				return
			case !errors.Is(err, service.ErrNotFound):
				log.Printf("mcp: verifying a token: %v", err)
				why = errTokensUnread
			}
		}
		// The organization checks the token again, for itself. This refuses alone.
		refuse := func(context.Context, string, *http.Request) (*mcpauth.TokenInfo, error) { return nil, why }
		chain := append(chi.Middlewares{rateLimitMiddleware(h.refused)}, bearerOnly(resourceMetadata(h.cfg), refuse)...)
		chain.Handler(http.NotFoundHandler()).ServeHTTP(w, r)
	}
}

// apps mounts what apps sign in with. Who is asked about their password is asked at root.
func (h *hosting) apps(r chi.Router) {
	limit := func(burst, perMinute int) func(http.Handler) http.Handler {
		return rateLimitMiddleware(ratelimit.Running(burst, perMinute, time.Now, h.work))
	}
	pages := &handler.OAuthHandler{
		Base:    h.signIns.Base,
		Store:   organizationStore{h.main.Accounts, nil}, // which lists no organization's forms
		Consent: oauth.NewConsentSigner(h.cfg.SecretKey, time.Now),
		Keep:    keepApps(h.main.Accounts),
	}
	pages.MountForApps(r, limit(registerBurst, registerPerMinute), limit(mcpRateBurst, mcpRatePerMinute))

	r.Group(func(r chi.Router) {
		r.Use(handler.ReadableForm(h.templates, h.signIns.AssetVer, "", readsItsOwnBody("")))
		r.Use(h.keepingTheQuestion, requireSignIn(h.main, "", h.signIns.Base))
		asking := handler.Open(r, "approving an app, asked of the organization that is chosen")
		asking.Get(oauth.PathAuthorize, h.approving(pages))
		asking.Post(oauth.PathAuthorize, h.approving(pages))
	})
	log.Printf("MCP OAuth enabled: clients sign in at %s%s", h.cfg.BaseURL, oauth.PathAuthorize)
}

// keepApps keeps an app that registers from a place, among those of accounts.
func keepApps(accounts *access.Accounts) func(place, name string, redirectURIs, grantTypes []string) (access.OAuthClient, error) {
	return func(place, name string, redirectURIs, grantTypes []string) (access.OAuthClient, error) {
		c, err := access.RegisterFrom(accounts, place, name, redirectURIs, grantTypes, appsFromOnePlace, appsTogether)
		if errors.Is(err, access.ErrPlaceFull) {
			return c, handler.ErrTooOften
		}
		return c, err
	}
}

// keepingTheQuestion notes the question of an app that somebody signed out was asked, or with
// a session that has ended, who may have to make an account first. Whoever is signed in is
// not noted: they would be led to it a second time.
func (h *hosting) keepingTheQuestion(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			err := service.ErrNotFound
			if token, ok := auth.GetSessionToken(r); ok {
				_, err = h.main.GetSession(token)
			}
			if errors.Is(err, service.ErrNotFound) {
				h.accounts.KeepQuestion(w, r.URL.RequestURI())
			}
		}
		next.ServeHTTP(w, r)
	})
}

// approving hands the question whether an app may in to the organization that is chosen,
// which is one the person is in. One that they are not in opens nothing.
func (h *hosting) approving(pages *handler.OAuthHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, _ := auth.UserFromContext(r.Context())
		if h.asksTerms(w, r, h.signIns.Root, user.ID) {
			return
		}
		// The organization is chosen on the page. An app may have a parameter of its own
		// by that name in its question, which is ignored (RFC 6749, 3.1).
		var sent url.Values
		body := follow(r)
		if r.Method == http.MethodPost {
			if err := r.ParseForm(); err != nil {
				pages.Refuse(w)
				return
			}
			sent = r.PostForm
		}
		all, err := h.choices(user.ID)
		if err != nil {
			log.Printf("front door: approving: %v", err)
			h.trouble(w)
			return
		}
		// Whoever is in none names their first, and is led back to the question from there.
		if len(all) == 0 {
			to := h.signIns.Root + "/admin"
			if r.Method == http.MethodGet {
				to += "?next=" + url.QueryEscape(r.URL.RequestURI())
			}
			http.Redirect(w, r, to, http.StatusSeeOther)
			return
		}
		h.accounts.ForgetQuestion(w, r)
		is := func(id string) bool {
			return slices.ContainsFunc(all, func(one handler.Choice) bool { return one.ID == id })
		}
		var chosen string
		switch asked := sent["organization"]; {
		case len(asked) == 1 && is(asked[0]):
			chosen = asked[0]
		case len(asked) == 0 && r.Method != http.MethodPost:
			// Of the open ones, so that a suspended one keeps no app from the others. Where none
			// is open, it is the one used last, and its page says so.
			chosen, err = h.main.LastUsedOpen(user.ID)
			if errors.Is(err, service.ErrNotFound) {
				chosen, err = h.main.LastUsed(user.ID)
			}
			if err != nil && !errors.Is(err, service.ErrNotFound) {
				log.Printf("front door: approving: %v", err)
				h.trouble(w)
				return
			}
			if !is(chosen) {
				chosen = all[0].ID
			}
		default:
			pages.Refuse(w)
			return
		}
		switch is, err := ofservice.IsSuspended(h.main, chosen); {
		case err != nil:
			log.Printf("front door: approving: %v", err)
			h.trouble(w)
			return
		case is:
			h.accounts.ShutPage(r.Context(), w, chosen, user.ID)
			return
		}
		who, err := inOrganization{h.main, chosen}.Who(user.ID)
		switch {
		case errors.Is(err, service.ErrNotFound):
			pages.Refuse(w)
		case err != nil:
			log.Printf("front door: can't check who is asking: %v", err)
			h.trouble(w)
		default:
			ctx := handler.WithChoice(roles.With(r.Context(), who), all, chosen)
			h.serve(w, r.WithContext(ctx), chosen, body, func() { h.notThere(w, r) }, func() { h.trouble(w) })
		}
	}
}

// choices are the organizations somebody is in, by name.
func (h *hosting) choices(userID string) ([]handler.Choice, error) {
	of, err := h.main.MembershipsOf(userID)
	if err != nil {
		return nil, err
	}
	var all []handler.Choice
	for _, one := range of {
		organization, err := h.main.Organization(one.Organization)
		if err != nil {
			return nil, err
		}
		all = append(all, handler.Choice{ID: one.Organization, Name: organization.Name})
	}
	slices.SortFunc(all, func(a, b handler.Choice) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return all, nil
}

// fewFiles is the line of the log for a limit of open files that is too low.
func fewFiles(files uint64, most int) string {
	// Design E12: under 3,500 open files with 500 organizations open.
	need := uint64(most) * 7
	if files >= need {
		return ""
	}
	return fmt.Sprintf("this program may have %d files open, too few for %d organizations at once: allow %d", files, most, need)
}
