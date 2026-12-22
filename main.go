package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/cli"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/oauth"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/go-chi/chi/v5"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
)

// Compile-time checks that the concrete types satisfy the interfaces their
// consumers declare. Wiring below would catch a mismatch anyway, but only at the
// point of use and with a worse message; pinning it here also documents which
// interfaces each type is expected to serve.
//
// A new consumer interface belongs here, unless its consumer pins it itself —
// broadcaster.Store is asserted in broadcaster.go, next to the interface.
var (
	_ handler.Notifier           = (*mail.Mailer)(nil)
	_ handler.ConfirmationMailer = (*mail.Mailer)(nil)
	_ handler.DigestMailer       = (*mail.Mailer)(nil)
	_ broadcaster.Mailer         = (*mail.Mailer)(nil)

	_ handler.WebhookSender     = (*webhook.Sender)(nil)
	_ handler.BroadcastNotifier = (*broadcaster.Worker)(nil)
	_ auth.SessionStore         = (*store.Store)(nil)

	// One store, one narrow view per handler. Each declares only the methods it
	// calls, so what a handler *can* reach is what it does reach; before this,
	// every handler held *store.Store and could reach all of it.
	//
	// Asserted here rather than left to the wiring because a store method
	// renamed out from under an interface should fail with "does not implement",
	// naming the method, not with a struct-literal error forty lines further on.
	_ handler.NavCounter          = (*store.Store)(nil)
	_ handler.AdminStore          = (*store.Store)(nil)
	_ handler.QuarantineStore     = (*store.Store)(nil)
	_ handler.WaitlistStore       = (*store.Store)(nil)
	_ handler.UsersStore          = (*store.Store)(nil)
	_ handler.SubmitStore         = (*store.Store)(nil)
	_ handler.OverviewStore       = (*store.Store)(nil)
	_ handler.AuthStore           = (*store.Store)(nil)
	_ handler.BackupStore         = (*store.Store)(nil)
	_ handler.WaitlistSubmitStore = (*store.Store)(nil)
	_ handler.SearchStore         = (*store.Store)(nil)
	_ handler.DigestStore         = (*store.Store)(nil)
	_ handler.TokensStore         = (*store.Store)(nil)
	_ handler.OAuthStore          = (*store.Store)(nil)

	// backup.Restore copies an upload into the database in service; it names the
	// methods that takes rather than importing store at all.
	//
	// handler.BackupStore is an alias for this type, so the assertion above is
	// redundant to the compiler. It is kept deliberately: this block is the list
	// TestEveryStorageFieldIsWired reads to decide which fields a handler literal
	// must set, and dropping the alias from it silently stopped BackupHandler's
	// own Store field being required — verified by removing the wiring and
	// watching the test pass.
	_ backup.Store = (*store.Store)(nil)
)

// journalMode reports the database's actual journal mode for the sidebar card.
//
// The card used to render the literal "WAL". SQLite silently falls back to
// `delete` journaling on filesystems without shared-memory support, so the claim
// could be false on exactly the deployments where it matters — and it is shown
// on the page an operator reads while deciding whether a restore is safe.
//
// Read once: it is a property of the file, and the sidebar renders on every
// page. An unreadable answer returns empty, which renders as nothing rather than
// as a guess.
func journalMode(db *sql.DB) string {
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		log.Printf("journal mode: %v", err)
		return ""
	}
	return strings.ToUpper(mode)
}

//go:embed templates/*
var templateFS embed.FS

// staticFS carries the vendored stylesheet, the interaction script, and the
// Inter variable font. They are embedded rather than fetched from a CDN for two
// reasons: Formward ships as a single binary with no runtime network dependency,
// and the Content-Security-Policy set in newRouter is `default-src 'self'` with
// no font-src, so a remote font would be blocked by our own header.
//
//go:embed static/*
var staticFS embed.FS

// quarantineRetention is how long a held submission stays reviewable before it
// is deleted. It is passed to the handlers as RetentionDays, so the figure the
// UI states tracks this constant automatically.
const quarantineRetention = 30 * 24 * time.Hour

// version is stamped at build time with -ldflags "-X main.version=…" and shown
// in the sidebar. It stays "dev" for a plain `go build`.
var version = "dev"

// parseTemplates parses base.html once and clones it per page.
//
// The clone is needed because every page defines a block named "content" and
// html/template keeps one shared namespace per template set — parsing them all
// into one set would leave the last page's "content" defined for every page.
// The icon sprite is parsed into the base set so each clone inherits it.
func parseTemplates() (map[string]*template.Template, error) {
	// One map, defined in internal/handler, shared with the test harness. Two
	// copies is how the golden page tests end up rendering a template set that
	// is not the one that ships.
	funcMap := handler.TemplateFuncs()

	partials := make([]string, 0, len(handler.TemplatePartials))
	for _, p := range handler.TemplatePartials {
		partials = append(partials, "templates/"+p)
	}

	baseTmpl, err := template.New("base").Funcs(funcMap).ParseFS(templateFS,
		append([]string{"templates/base.html"}, partials...)...)
	if err != nil {
		return nil, fmt.Errorf("parse base template: %w", err)
	}

	templates := make(map[string]*template.Template, len(handler.Pages))
	for _, p := range handler.Pages {
		// A page without the menu is a whole document of its own; the others
		// fill in a copy of base.html. Both get the partials: a missing template
		// is an execution-time failure that parsing alone will not catch.
		var (
			t     *template.Template
			err   error
			files = []string{"templates/" + p.File}
		)
		if p.Bare {
			t = template.New(p.File).Funcs(funcMap)
			files = append(files, partials...)
		} else if t, err = baseTmpl.Clone(); err != nil {
			return nil, fmt.Errorf("clone base template for %s: %w", p.File, err)
		}
		if _, err := t.ParseFS(templateFS, files...); err != nil {
			return nil, fmt.Errorf("parse template %s: %w", p.File, err)
		}
		templates[p.File] = t
	}

	return templates, nil
}

// assetVersion is a short content hash over every embedded static file. Pages
// append it to their asset URLs as ?v=…, which is what makes the long
// Cache-Control below safe: the URL changes whenever the bytes do, so an
// upgraded binary is picked up immediately instead of serving a cached
// stylesheet for the rest of the hour.
func assetVersion() string {
	h := sha256.New()
	err := fs.WalkDir(staticFS, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := staticFS.ReadFile(path)
		if err != nil {
			return err
		}
		h.Write([]byte(path))
		h.Write(b)
		return nil
	})
	if err != nil {
		// Not fatal: fall back to a per-process value, which still busts the
		// cache on restart, just not deterministically across replicas.
		log.Printf("asset version: %v", err)
		return strconv.FormatInt(time.Now().Unix(), 36)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// staticHandler serves the embedded assets. Cached hard, because every URL
// carries the content hash from assetVersion.
func staticHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Fatalf("static assets: %v", err)
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		fileServer.ServeHTTP(w, r)
	}))
}

// healthCheck reports whether the process can actually serve. Returning an error
// makes /healthz fail.
type healthCheck func(context.Context) error

// errStopping is what a health check says during a stop.
var errStopping = errors.New("the program is stopping")

// readsItsOwnBody names the addresses that set their own limit on what is sent
// and read it themselves.
func readsItsOwnBody(path string) bool {
	return path == "/admin/backups/import" || path == "/mcp" ||
		strings.HasPrefix(path, "/f/") || strings.HasPrefix(path, "/w/")
}

// emptiesBrowserCache has the browser drop what it kept of this site, so that
// "Back" shows no private page after signing out.
func emptiesBrowserCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Clear-Site-Data", `"cache"`)
		next.ServeHTTP(w, r)
	})
}

// requireSignIn lets in who is signed in. When that can't be checked, a browser
// gets the page for a failure.
func requireSignIn(s auth.SessionStore, base handler.Base) func(http.Handler) http.Handler {
	return auth.RequireAuth(s, auth.TryLater(func(w http.ResponseWriter) {
		handler.ErrorPage(w, base.Templates, "500.html", http.StatusServiceUnavailable, "database unavailable", base.AssetVer)
	}))
}

// newRouter builds the middleware stack, /healthz and the error pages.
//
// The error pages render from templates and fall back to plain text for any
// template the map lacks, so a router built with nil answers in plain text.
// The recovery middleware has to be registered before any route (chi's Use
// panics after one), so newRouter decides what it renders. It used to read a
// package-level variable assigned later instead, which every router in the
// process shared. Production builds one router, so only tests saw another
// router's page, and they raced on the variable.
func newRouter(healthy healthCheck, templates map[string]*template.Template) *chi.Mux {
	r := chi.NewRouter()

	assetVer := assetVersion()
	render := func(w http.ResponseWriter, name string, status int, fallback string) {
		handler.ErrorPage(w, templates, name, status, fallback, assetVer)
	}

	// Recovery middleware — must be first so it wraps all other middleware
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				log.Printf("panic recovered: %v", rec)

				// Render the styled page, but never let the recovery path panic
				// a second time: net/http would recover that one itself and
				// drop the connection with no response at all. The nested
				// recover buys a plain-text 500 instead.
				defer func() {
					if again := recover(); again != nil {
						log.Printf("panic while rendering the error page: %v", again)
						http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					}
				}()
				render(w, "500.html", http.StatusInternalServerError, "Internal Server Error")
			}()
			next.ServeHTTP(w, r)
		})
	})

	// Security headers on all responses
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'")
			next.ServeHTTP(w, r)
		})
	})

	// Request body size limit (64KB), with exemptions.
	//
	// The cap is applied here, before any route runs, so a route that needs a
	// different one cannot ask for it later: the body is already wrapped and a
	// MaxBytesReader does not unwrap. Anything with its own limit has to be
	// named here instead.
	//
	// A form and a waitlist allow more for a post with files than for one of
	// text. Backup import sets its own 100MB limit inside the handler. /mcp sets its
	// own on the SDK handler in internal/mcpserver — listed here so the limit
	// has exactly one owner rather than two that disagree, with the smaller
	// silently winning and the larger one reading as a setting that does
	// something.
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if readsItsOwnBody(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
			next.ServeHTTP(w, r)
		})
	})

	// /healthz asks the database, rather than reporting that the HTTP server is
	// listening — which it always is, right up until it is useless.
	//
	// The tradeoff is accepted deliberately: a transient database problem fails
	// the healthcheck and an orchestrator may restart the container.
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		body, status := "ok", http.StatusOK
		if err := healthy(ctx); errors.Is(err, errStopping) {
			body, status = "stopping", http.StatusServiceUnavailable
		} else if err != nil {
			log.Printf("healthz: %v", err)
			body, status = "database unavailable", http.StatusServiceUnavailable
		}
		w.WriteHeader(status)
		if _, err := w.Write([]byte(body)); err != nil {
			log.Printf("healthz write error: %v", err)
		}
	})

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		render(w, "404.html", http.StatusNotFound, "Page not found")
	})

	return r
}

// mountMCP wires POST /mcp, when the operator has asked for it.
//
// The route is absent entirely when MCP_ENABLED is unset, rather than present
// and answering 401. A disabled feature that still has a live route is a thing
// to keep auditing; one that was never registered is not, and `chi.Walk` says so.
//
// It sits outside the RequireAuth group deliberately: an MCP client presents a
// bearer token, not a session cookie, and putting it inside would mean every
// request redirecting to an HTML login page. The route table test in
// routes_test.go only walks /admin*, so /mcp has its own refusal tests —
// TestMCPRefusesEveryUnauthenticatedShape.
func mountMCP(r *chi.Mux, d serverDeps, base handler.Base) {
	if !d.cfg.MCPEnabled {
		return
	}

	// Its own limiter and its own guard, rather than the ones the submit path
	// uses. An API client polling for new messages would otherwise evict the
	// token buckets of real form submitters, and a form submitter's traffic
	// would count towards an API client's budget. They are different populations
	// with different shapes.
	limiter := ratelimit.NewLimiter(mcpRateBurst, mcpRatePerMinute, time.Now)
	limiter.StartCleanup(d.work, 10*time.Minute, 30*time.Minute)

	guard := ratelimit.NewLoginGuard(mcpMaxTokenFailures, mcpTokenLockout, time.Now)
	guard.StartCleanup(d.work, 30*time.Minute, 30*time.Minute)

	srv := mcpserver.New(d.store, version, mcpserver.Options{
		IncludeIPs: d.cfg.MCPIncludeIPs,
	})

	// With OAuth on, the 401 names the resource metadata, which is how a
	// client discovers where to sign in. With it off there is nowhere to send
	// one, and pointing anyway would advertise a flow that goes nowhere.
	resourceMetadata := ""
	if d.cfg.MCPOAuth {
		resourceMetadata = oauth.ResourceMetadataURL(d.cfg.BaseURL)
		oh := &handler.OAuthHandler{
			Base:    base,
			Store:   d.store,
			Consent: oauth.NewConsentSigner(d.cfg.SecretKey, time.Now),
		}
		oh.Mount(r, requireSignIn(d.store, base), rateLimitMiddleware(limiter))
		log.Printf("MCP OAuth enabled: clients sign in at %s%s", d.cfg.BaseURL, oauth.PathAuthorize)
	}

	r.Group(func(r chi.Router) {
		r.Use(rateLimitMiddleware(limiter))
		r.Use(bearerChallenge(resourceMetadata))
		r.Use(mcpauth.RequireBearerToken(verifyMCPToken(d.store, guard), &mcpauth.RequireBearerTokenOptions{
			// Formward tokens may legitimately never expire — a client in a
			// config file is not somewhere a rotation reminder reaches — and
			// without this the SDK rejects every one of them for having no
			// expiry, whatever the database says.
			AllowMissingExpiration: true,
		}))
		r.Use(noHurry) // an agent's connection has no limit
		r.Handle("/mcp", srv.Handler())
	})

	log.Printf("MCP endpoint enabled at %s/mcp", d.cfg.BaseURL)
}

// bearerChallenge adds the WWW-Authenticate header RFC 6750 §3 asks a
// bearer-protected resource to send with a 401.
//
// The SDK writes one only from its own options, and never with the realm and
// error a generic client reads, so Formward writes its own. resourceMetadata is
// the RFC 9728 document URL when OAuth is on — the pointer an OAuth client
// follows to find where to sign in — and "" when it is off, because with
// static tokens only there is no authorization server to point at, and
// advertising one would send a client into a discovery flow that goes nowhere.
//
// Set before the response is written, because headers cannot be added once the
// status has gone out. It is attached at WriteHeader and only for a 401, which
// is cheaper than wrapping every write.
func bearerChallenge(resourceMetadata string) func(http.Handler) http.Handler {
	challenge := `Bearer realm="formward", error="invalid_token", ` +
		`error_description="a Formward API token is required"`
	if resourceMetadata != "" {
		challenge += `, resource_metadata="` + resourceMetadata + `"`
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&challengeWriter{ResponseWriter: w, challenge: challenge}, r)
		})
	}
}

// challengeWriter attaches the bearer challenge at the moment a 401 is written.
type challengeWriter struct {
	http.ResponseWriter
	challenge   string
	wroteHeader bool
}

// Unwrap lets noHurry reach the connection.
func (c *challengeWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *challengeWriter) WriteHeader(status int) {
	if !c.wroteHeader {
		c.wroteHeader = true
		if status == http.StatusUnauthorized {
			c.Header().Set("WWW-Authenticate", c.challenge)
		}
	}
	c.ResponseWriter.WriteHeader(status)
}

// Write covers a handler that writes a body without calling WriteHeader, which
// implies 200 — recorded so a later WriteHeader cannot add the header after the
// status is already on the wire.
func (c *challengeWriter) Write(b []byte) (int, error) {
	c.wroteHeader = true
	return c.ResponseWriter.Write(b)
}

// MCP rate limits. Deliberately more generous than the form-submit budget — a
// client working through an inbox makes a burst of small calls, where a form
// submitter making six requests a minute is already suspicious — and deliberately
// finite, because the caller is an autonomous agent and a loop is one bug away.
const (
	mcpRateBurst     = 30
	mcpRatePerMinute = 120

	mcpMaxTokenFailures = 10
	mcpTokenLockout     = 15 * time.Minute
)

// errTokensUnread answers 500. The library writes the text of the error into the
// answer, so it holds nothing of what went wrong.
var errTokensUnread = errors.New("internal error")

// verifyMCPToken resolves a bearer token into the scopes it carries.
//
// The guard is checked before the database is touched, so a caller grinding
// through token guesses is refused without a hash lookup per attempt. A correct
// token clears its own IP's failure count, so one client's typo cannot lock out
// a shared egress address for fifteen minutes once it is fixed.
//
// Unknown, revoked, expired and locked out are one answer on the wire,
// mcpauth.ErrInvalidToken and nothing else: telling them apart is a distinction
// available to whoever is guessing, and it is worth nothing to a legitimate
// client, which either has a working token or does not. When the tokens can't be
// read, the answer is errTokensUnread.
//
// The token value itself is never logged, here or anywhere.
func verifyMCPToken(st *store.Store, guard *ratelimit.LoginGuard) mcpauth.TokenVerifier {
	return func(_ context.Context, token string, r *http.Request) (*mcpauth.TokenInfo, error) {
		ip := handler.ExtractIP(r)
		if guard.IsLocked(ip) {
			return nil, mcpauth.ErrInvalidToken
		}

		tok, err := st.GetAPIToken(token)
		if err != nil {
			// Only a credential that does not match counts against the lockout.
			// A database failure is not a bad token, and counting it made ten
			// requests during an outage lock a legitimate client out for fifteen
			// minutes *after* the database came back — turning a transient
			// problem into a longer one, for the client least deserving of it.
			//
			// Nor is it called invalid: an app may throw away a good token that
			// is. It is the same for every token, so a guesser learns nothing.
			if errors.Is(err, store.ErrNotFound) {
				guard.RecordFailure(ip)
				return nil, mcpauth.ErrInvalidToken
			}
			log.Printf("mcp: verifying a token: %v", err)
			return nil, errTokensUnread
		}
		guard.RecordSuccess(ip)

		// Best-effort and later: the request is already authenticated, and
		// neither a column that would not write nor a wait for another writer
		// may hold it up or refuse it.
		st.TouchAPITokenLater(tok.ID)

		return &mcpauth.TokenInfo{
			Scopes: tok.Scopes,
			UserID: tok.UserID,
			// The token's name, so a write can record which client made it and
			// not just which account. Tokens are per-user, so the username alone
			// cannot tell two of someone's clients apart — which is exactly the
			// question asked when one of them misbehaves. The key is owned by
			// mcpserver, the only reader.
			//
			// The forms it may reach travel the same way. A token with none
			// recorded reaches every form — see store.ParseFormScope, which
			// owns that reading — so an upgrade does not revoke what is already
			// issued, while mcpserver's zero FormAccess still denies, because
			// the one thing this must not do is grant on a wiring mistake.
			Extra: map[string]any{
				mcpserver.TokenNameKey: tok.Name,
				mcpserver.FormsKey: mcpserver.FormAccess{
					All: tok.Scope().All(),
					IDs: tok.FormIDs,
				},
			},
			// Left zero for a token that never expires, which is why the
			// middleware is configured with AllowMissingExpiration. GetAPIToken
			// has already refused an expired one.
			Expiration: tok.ExpiresAt,
		}, nil
	}
}

func rateLimitMiddleware(l *ratelimit.Limiter) func(http.Handler) http.Handler {
	return limited(l, handler.TooManyForAProgram)
}

// limited lets through what the limit of an address allows, and has refuse
// answer the rest.
func limited(l *ratelimit.Limiter, refuse http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := handler.ExtractIP(r)
			if !l.Allow(ip) {
				refuse(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// loadConfig is config.Load for a person: a setting that stops the start is
// said as it is, without the program's insides.
func loadConfig() config.Config {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, r)
			os.Exit(1)
		}
	}()
	return config.Load()
}

func main() {
	// Any word after the program's name is a command, and never starts the server.
	if len(os.Args) > 1 {
		os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
	}

	cfg := loadConfig()

	s, err := cli.OpenData(cfg.Data)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer func() {
		// Closing writes the log into the data file.
		if err := s.Close(); err != nil {
			log.Printf("closing the database: %v", err)
		}
	}()

	for _, parked := range cfg.Data.ParkedCopies() {
		log.Printf("warning: %s is beside the data file. It may hold earlier data; check it before deleting it.", parked)
	}
	for _, unused := range cfg.Data.UnusedLogs() {
		log.Printf("warning: %s", unused)
	}

	// What goes on in the background, so that a stop can wait for it.
	work := new(underway.Work)
	s.Work = work
	// Before anything goes on in the background: asked to end while it starts, the
	// program finishes that too.
	stopping := listenForStop(work)

	// Clean expired sessions periodically. Guarded apart, so that one bad sweep
	// does not cost the other.
	work.Every("sweep", time.Hour, func() {
		safe.Do("session cleanup", func() {
			if err := s.CleanExpiredSessions(); err != nil {
				log.Printf("session cleanup error: %v", err)
			}
		})
		// Run whether or not OAuth is on now: rows written while it was
		// on are still credentials until they expire.
		safe.Do("oauth cleanup", func() {
			if err := s.CleanExpiredOAuth(); err != nil {
				log.Printf("oauth cleanup error: %v", err)
			}
		})
	})

	// Quarantine retention. Held submissions are reviewable for 30 days and then
	// deleted — the promise the UI makes, and the reason holding spam does not
	// grow the database without bound. Sweeps once at startup so an instance
	// that is restarted more often than daily still expires things.
	work.Whenever("sweep", 24*time.Hour, nil, func() {
		n, err := s.PurgeHeldOlderThan(time.Now().UTC().Add(-quarantineRetention))
		if err != nil {
			log.Printf("quarantine purge error: %v", err)
			return
		}
		if n > 0 {
			log.Printf("quarantine: purged %d submission(s) held longer than %s", n, quarantineRetention)
		}
	})

	templates, err := parseTemplates()
	if err != nil {
		log.Fatalf("failed to parse templates: %v", err)
	}

	// Ends the emails that a stop cannot wait for.
	sending, cutSending := context.WithCancel(context.Background())
	defer cutSending()

	var mailer handler.Notifier
	var sendMailer *mail.Mailer
	if cfg.SMTPHost != "" && cfg.SMTPFrom != "" {
		sendMailer = &mail.Mailer{
			Host:    cfg.SMTPHost,
			Port:    cfg.SMTPPort,
			User:    cfg.SMTPUser,
			Pass:    cfg.SMTPPass,
			From:    cfg.SMTPFrom,
			BaseURL: cfg.BaseURL,
			Until:   sending,
		}
		mailer = sendMailer
		log.Printf("email notifications enabled (SMTP: %s)", cfg.SMTPHost)
	} else {
		log.Println("email notifications disabled (SMTP_HOST or SMTP_FROM not set)")
	}

	// Clear any restore uploads left behind by a process that died during a restore.
	// Startup is the one moment nothing can be in flight, so every match here is
	// certainly stale — see backup.SweepStagedUploads.
	if n, err := backup.SweepStagedUploads(filepath.Dir(cfg.DBPath)); err != nil {
		log.Printf("startup: %v", err)
	} else if n > 0 {
		log.Printf("startup: removed %d leftover restore upload(s) from a previous run", n)
	}

	webhookSender := webhook.NewSender()

	worker := &broadcaster.Worker{
		Store:       s,
		Work:        work,
		BatchSize:   50,
		MaxAttempts: cfg.BroadcastMaxAttempts,
		Throttle:    time.Duration(cfg.BroadcastThrottleMs) * time.Millisecond,
	}
	if sendMailer != nil {
		worker.Mailer = sendMailer
	}
	worker.Start()
	if sendMailer == nil {
		log.Println("broadcast worker started without SMTP — broadcasts will be marked failed until SMTP_HOST/SMTP_FROM are configured")
	}

	// A rule stored under an older normalisation can be permanently unmatchable,
	// and a block rule in that state fails open while still appearing on the
	// rules screen. Said once at boot so it is visible without anyone visiting
	// that page; the page itself names the individual rules.
	if rules, err := s.ListFilterRules(); err != nil {
		log.Printf("startup: could not check filter rules: %v", err)
	} else if problems := screen.CheckRules(rules); len(problems) > 0 {
		log.Printf("⚠  %d filter rule(s) can never match or catch no sender — see /admin/rules", len(problems))
		for _, p := range problems {
			log.Printf("   rule %s (%q): %s", p.RuleID, p.Value, p.Reason)
		}
	}

	r := routes(serverDeps{
		store:      s,
		cfg:        cfg,
		templates:  templates,
		mailer:     mailer,
		sendMailer: sendMailer,
		webhook:    webhookSender,
		worker:     worker,
		work:       work,
	})

	server := newServer(countRequests(work, r))
	server.Addr = cfg.ListenAddr
	log.Printf("starting server on %s", cfg.ListenAddr)
	if err := listenUntilAsked(server, work, stopping, cutSending); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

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
	webhook    handler.WebhookSender
	worker     handler.BroadcastNotifier
	work       *underway.Work // nil in a test that stops nothing
}

// routes builds the handlers and the full route table.
//
// It starts the rate-limiter cleanup goroutines and the digest timer, which are
// part of what a running server is; it does not listen. Everything before this
// — migrations, the CLI, the background purges — stays in main().
func routes(d serverDeps) *chi.Mux {
	// One screener for the process: it carries the repeat-IP tally, which is the
	// only state the hold/accept decision keeps.
	screener := screen.New(10000)

	submitHandler := &handler.SubmitHandler{
		Store:            d.store,
		Notifier:         d.mailer,
		Webhook:          d.webhook,
		BaseURL:          d.cfg.BaseURL,
		Screener:         screener,
		DefaultThreshold: d.cfg.SpamThreshold,
		Work:             d.work,
	}

	limiter := ratelimit.NewLimiter(d.cfg.RateBurst, d.cfg.RatePerMinute, time.Now)
	limiter.StartCleanup(d.work, 10*time.Minute, 30*time.Minute)

	loginGuard := ratelimit.NewLoginGuard(5, 15*time.Minute, time.Now)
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
		Journal:   journalMode(d.store.DB()),
		Version:   version,
		AssetVer:  assetVersion(),
		Templates: d.templates,
	}

	authHandler := &handler.AuthHandler{Base: base, Store: d.store, LoginGuard: loginGuard}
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
		Notifier:         d.mailer,
		Webhook:          d.webhook,
		Work:             d.work,
		RetentionDays:    int(quarantineRetention / (24 * time.Hour)),
		DefaultThreshold: d.cfg.SpamThreshold,
	}
	adminHandler := &handler.AdminHandler{Base: base, Store: d.store, Webhook: d.webhook}
	usersHandler := &handler.UsersHandler{Base: base, Store: d.store}
	// Reachable whether or not MCP is switched on: an operator should be able to
	// prepare a token before turning the endpoint on, and to revoke one after
	// turning it off. The page says which it is.
	tokensHandler := &handler.TokensHandler{
		Base:         base,
		Store:        d.store,
		TTLDays:      d.cfg.MCPTokenTTLDays,
		MCPEnabled:   d.cfg.MCPEnabled,
		OAuthEnabled: d.cfg.MCPOAuth,
	}
	backupHandler := &handler.BackupHandler{Base: base, Store: d.store, Counts: d.store}

	visitors := handler.VisitorPages{Templates: base.Templates, AssetVer: base.AssetVer}
	submitHandler.Pages = visitors
	waitlistSubmitHandler := &handler.WaitlistSubmitHandler{
		Store:   d.store,
		BaseURL: d.cfg.BaseURL,
		Pages:   visitors,
		Work:    d.work,
	}
	if d.sendMailer != nil {
		waitlistSubmitHandler.Mailer = d.sendMailer
	}

	waitlistHandler := &handler.WaitlistHandler{Base: base, Store: d.store, Broadcaster: d.worker, Tries: broadcaster.Tries(d.cfg.BroadcastMaxAttempts), NoMail: d.sendMailer == nil}

	// Daily quarantine digest. Opt-in via DIGEST_TO, and silently inert without
	// SMTP — the only background timer this redesign adds.
	if d.sendMailer != nil && d.cfg.DigestTo != "" {
		digest := &handler.Digest{
			Store:     d.store,
			Mailer:    d.sendMailer,
			To:        d.cfg.DigestTo,
			BaseURL:   d.cfg.BaseURL,
			Retention: int(quarantineRetention / (24 * time.Hour)),
			Work:      d.work,
		}
		digest.Start(24 * time.Hour)
		log.Printf("quarantine digest enabled (daily to %s)", d.cfg.DigestTo)
	} else if d.cfg.DigestTo != "" {
		// Otherwise an operator who sets DIGEST_TO waits days for a mail that
		// was never going to arrive, with nothing in the log to explain it.
		log.Printf("quarantine digest disabled: DIGEST_TO is set but SMTP is not configured")
	}

	r := newRouter(func(ctx context.Context) error {
		if d.work.Stopped() {
			return errStopping
		}
		// A real query, not Ping. Ping proves a connection object exists;
		// SELECT 1 proves the pool can actually execute, which is the difference
		// between "the handle is there" and "the handle works".
		//
		// Deliberately NOT PRAGMA quick_check, which was the obvious next step
		// and is the wrong one. quick_check reads the whole database, so it costs
		// more every probe as the data grows — and, more importantly, corruption
		// is not something a restart fixes. Failing a liveness probe on it turns
		// a damaged-but-serving instance into a crash loop, which is strictly
		// worse than serving errors with the damage in the log.
		var ok int
		return d.store.DB().QueryRowContext(ctx, "SELECT 1").Scan(&ok)
	}, d.templates)
	// Every method but POST, which is named after it and so takes its place.
	r.HandleFunc("/f/{formID}", visitors.NotAPost)
	r.HandleFunc("/w/{waitlistID}", visitors.NotAPost)
	r.With(limited(limiter, submitHandler.TooMany)).Post("/f/{formID}", submitHandler.Handle)
	r.With(limited(limiter, waitlistSubmitHandler.TooMany)).Post("/w/{waitlistID}", waitlistSubmitHandler.Handle)

	mountMCP(r, d, base)

	// Embedded CSS, JS and the Inter woff2. Public and unauthenticated: the
	// login page needs the stylesheet before anyone has a session.
	r.Handle("/static/*", staticHandler())

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin", http.StatusFound)
	})
	r.Get("/admin/login", authHandler.LoginPage)
	readable := handler.ReadableForm(d.templates, base.AssetVer, readsItsOwnBody)
	r.With(readable).Post("/admin/login", authHandler.LoginSubmit)
	r.Get("/success", adminHandler.Success)

	// The header goes before the sign-in is looked at: signing out of a sign-in
	// that has ended already leaves as little behind. Whoever signs out while the
	// sign-in can't be checked is signed out in this browser all the same: Logout
	// clears the cookie and says when the session may still be open.
	leaving := auth.RequireAuth(d.store, http.HandlerFunc(authHandler.Logout))
	r.With(emptiesBrowserCache, leaving, readable).Post("/admin/logout", authHandler.Logout)

	r.Group(func(r chi.Router) {
		r.Use(requireSignIn(d.store, base))
		r.Use(readable)
		r.Get("/admin", overviewHandler.Page)
		r.Get("/admin/forms", adminHandler.Dashboard)
		r.Get("/admin/forms/new", adminHandler.NewFormPage)
		r.Post("/admin/forms/new", adminHandler.CreateForm)
		r.Get("/admin/forms/{id}/edit", adminHandler.EditFormPage)
		r.Post("/admin/forms/{id}/edit", adminHandler.EditForm)
		r.Post("/admin/forms/{id}/delete", adminHandler.DeleteForm)
		r.Get("/admin/forms/{id}", adminHandler.FormDetail)
		r.Post("/admin/forms/{id}/read-all", adminHandler.MarkAllRead)
		r.Post("/admin/forms/{id}/submissions/bulk-delete", adminHandler.BulkDeleteSubmissions)
		r.Post("/admin/forms/{id}/test-webhook", adminHandler.TestWebhook)
		r.Get("/admin/forms/{id}/export", adminHandler.ExportCSV)
		r.Get("/admin/forms/{formID}/submissions/{subID}", adminHandler.SubmissionDetail)
		r.Post("/admin/submissions/{id}/read", adminHandler.MarkRead)
		r.Post("/admin/submissions/{id}/delete", adminHandler.DeleteSubmission)
		r.Get("/admin/search", searchHandler.Page)
		r.Get("/admin/quarantine", quarantineHandler.Page)
		r.Post("/admin/quarantine/{id}/restore", quarantineHandler.Restore)
		r.Post("/admin/quarantine/{id}/report", quarantineHandler.Report)
		r.Post("/admin/quarantine/delete", quarantineHandler.Delete)
		r.Post("/admin/quarantine/picked", quarantineHandler.Picked)
		r.Post("/admin/quarantine/empty", quarantineHandler.Empty)
		r.Get("/admin/rules", quarantineHandler.RulesPage)
		r.Post("/admin/rules", quarantineHandler.AddRule)
		r.Post("/admin/rules/{id}/delete", quarantineHandler.DeleteRule)
		r.Get("/admin/waitlists", waitlistHandler.List)
		r.Get("/admin/waitlists/new", waitlistHandler.NewPage)
		r.Post("/admin/waitlists/new", waitlistHandler.Create)
		r.Get("/admin/waitlists/{id}/edit", waitlistHandler.EditPage)
		r.Post("/admin/waitlists/{id}/edit", waitlistHandler.Edit)
		r.Post("/admin/waitlists/{id}/delete", waitlistHandler.Delete)
		r.Get("/admin/waitlists/{id}", waitlistHandler.Detail)
		r.Get("/admin/waitlists/{id}/export", waitlistHandler.ExportCSV)
		r.Post("/admin/waitlists/{id}/entries/{entryID}/delete", waitlistHandler.DeleteEntry)
		r.Get("/admin/waitlists/{id}/broadcast", waitlistHandler.BroadcastPage)
		r.Post("/admin/waitlists/{id}/broadcast", waitlistHandler.CreateBroadcast)
		r.Get("/admin/waitlists/{id}/broadcasts/{bid}", waitlistHandler.BroadcastDetail)
		r.Get("/admin/users", usersHandler.ListUsers)
		r.Get("/admin/users/new", usersHandler.NewUserPage)
		r.Post("/admin/users/new", usersHandler.CreateUser)
		r.Post("/admin/users/{id}/delete", usersHandler.DeleteUser)
		r.Get("/admin/tokens", tokensHandler.Page)
		r.Get("/admin/tokens/new", tokensHandler.NewPage)
		r.Post("/admin/tokens", tokensHandler.Create)
		r.Post("/admin/tokens/{id}/delete", tokensHandler.Delete)
		r.Post("/admin/tokens/grants/{id}/delete", tokensHandler.RevokeGrant)
		r.Get("/admin/account", usersHandler.AccountPage)
		r.Post("/admin/account/password", usersHandler.UpdatePassword)
		r.Get("/admin/backups", backupHandler.Page)
		r.Get("/admin/backups/export", backupHandler.Export)
		r.With(noHurry).Post("/admin/backups/import", backupHandler.Import)
	})
	return r
}
