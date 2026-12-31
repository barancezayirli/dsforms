package main

import (
	"context"
	"database/sql"
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
)

// The router that every address is mounted on: what stands before them all, the
// health check, the error pages and the limits.

// healthCheck reports whether the process can actually serve. Returning an error
// makes /healthz fail.
type healthCheck func(context.Context) error

// errStopping is what a health check says during a stop.
var errStopping = errors.New("the program is stopping")

// stripeNews is where Stripe tells what has changed, on the hosted service.
const stripeNews = "/stripe/news"

// readsItsOwnBody names the addresses that set their own limit on what is sent
// and read it themselves, among the pages at root.
func readsItsOwnBody(root string) func(string) bool {
	return func(path string) bool {
		return path == root+"/admin/backups/import" || isFreebiePost(root, path) || path == "/mcp" || path == stripeNews ||
			strings.HasPrefix(path, "/f/") || strings.HasPrefix(path, "/w/")
	}
}

// isFreebiePost says that path is where the freebie of one form is saved, and no other. The
// router of the whole hosted service has no root of its own, and sees that of the organization.
func isFreebiePost(root, path string) bool {
	if root == "" {
		path = urlsafe.Below(path)
	}
	id, ok := strings.CutPrefix(path, root+"/admin/forms/")
	if !ok {
		return false
	}
	id, ok = strings.CutSuffix(id, "/freebie")
	return ok && id != "" && !strings.Contains(id, "/")
}

// rootAt is root for a path at or below it, and none for any other: what answers
// at a public address names no organization.
func rootAt(root, path string) string {
	if path == root || strings.HasPrefix(path, root+"/") {
		return root
	}
	return ""
}

// emptiesBrowserCache has the browser drop what it kept of this site, so that
// "Back" shows no private page after signing out.
func emptiesBrowserCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.EmptyBrowser(w)
		next.ServeHTTP(w, r)
	})
}

// requireSignIn lets in who is signed in, and sends everybody else to the
// sign-in page at root. When that can't be checked, a browser gets the page for a
// failure, with the links of base.
func requireSignIn(s auth.SessionStore, root string, base handler.Base) func(http.Handler) http.Handler {
	return auth.RequireAuth(s, root, auth.TryLater(func(w http.ResponseWriter) {
		handler.ErrorPage(w, base.Templates, "500.html", http.StatusServiceUnavailable, "database unavailable", base.AssetVer, base.Root)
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
//
// root is that of the pages mounted on it, for the links of the error pages at or
// below it.
// first are what every request passes before anything is read of it.
func newRouter(healthy healthCheck, templates map[string]*template.Template, root string, first ...func(http.Handler) http.Handler) *chi.Mux {
	return newRouterFor(nil, healthy, templates, root, false, first...)
}

// newRouterFor is newRouter for the program's work, which says how a panic is logged, and for
// the hosted service (handler.Addressed).
func newRouterFor(work *underway.Work, healthy healthCheck, templates map[string]*template.Template, root string, service bool, first ...func(http.Handler) http.Handler) *chi.Mux {
	r := chi.NewRouter()

	assetVer := assetVersion()
	render := func(w http.ResponseWriter, r *http.Request, name string, status int, fallback string) {
		handler.ErrorPage(w, templates, name, status, fallback, assetVer, rootAt(root, r.URL.Path))
	}

	// Recovery middleware — must be first so it wraps all other middleware
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w = handler.Addressed(w, r.URL.EscapedPath(), service) // whatever answers from here on knows whose address it is
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				log.Printf("panic recovered: %s", work.Said(rec))

				// Render the styled page, but never let the recovery path panic
				// a second time: net/http would recover that one itself and
				// drop the connection with no response at all. The nested
				// recover buys a plain-text 500 instead.
				defer func() {
					if again := recover(); again != nil {
						log.Printf("panic while rendering the error page: %s", work.Said(again))
						http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					}
				}()
				render(w, r, "500.html", http.StatusInternalServerError, "Internal Server Error")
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

	for _, one := range first {
		r.Use(one)
	}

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
	ownBody := readsItsOwnBody(root)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ownBody(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			next.ServeHTTP(w, r)
		})
	})

	// /healthz asks the database, rather than reporting that the HTTP server is
	// listening — which it always is, right up until it is useless.
	//
	// The tradeoff is accepted deliberately: a transient database problem fails
	// the healthcheck and an orchestrator may restart the container.
	handler.Open(r, "a program that asks whether this one answers").Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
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
		// An address nobody knows is a visitor's, wherever it stands.
		render(handler.AtVisitors(w), r, "404.html", http.StatusNotFound, "Page not found")
	})

	return r
}

// databaseAnswers is the health check of a program that keeps its data in db.
func databaseAnswers(work *underway.Work, db interface{ DB() *sql.DB }) healthCheck {
	return func(ctx context.Context) error {
		if work.Stopped() {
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
		return db.DB().QueryRowContext(ctx, "SELECT 1").Scan(&ok)
	}
}

// posted is what takes what a website sends, and what it passes before that.
type posted struct {
	through chi.Middlewares
	do      http.HandlerFunc
}

// leaveAddress is where the link in an email to a waitlist leads.
const leaveAddress = "/w/{waitlistID}/leave/{key}"

// mountVisitors mounts what a website and its visitors ask for, in either program: a form
// and a sign-up, the page that says thanks, and the files of the pages.
func mountVisitors(r chi.Router, visitors handler.VisitorPages, form, signUp posted, leave http.HandlerFunc, ready posted, thanks thanksRoutes, files http.Handler, success handler.AdminHandler) {
	// Every method but POST, which is named after it and so takes its place.
	handler.Open(r, forVisitors).Handle("/f/{formID}", http.HandlerFunc(visitors.NotAPost))
	handler.Open(r, forVisitors).Handle("/w/{waitlistID}", http.HandlerFunc(visitors.NotAPost))
	// Before what limits or looks up, so that the script of another site can read a refusal too.
	handler.Open(r.With(handler.AnySite).With(form.through...), forVisitors).Post("/f/{formID}", form.do)
	handler.Open(r.With(handler.AnySite).With(signUp.through...), forVisitors).Post("/w/{waitlistID}", signUp.do)
	handler.Open(r, forVisitors).Handle(leaveAddress, leave)
	// Embedded CSS, JS and the Inter woff2. Public and unauthenticated: the
	// login page needs the stylesheet before anyone has a session.
	handler.Open(r, publicFile).Handle("/static/*", files)
	// The ready-made form, and the script that puts it into a page of any website.
	handler.Open(r.With(ready.through...), forVisitors).Get("/f/{formID}/form", ready.do)
	handler.Open(r.With(ready.through...), forVisitors).Head("/f/{formID}/form", ready.do)
	handler.Open(r, publicFile).Get("/embed.js", embedScript)
	handler.Open(r, publicFile).Head("/embed.js", embedScript)
	// The page of thanks, and the file of a freebie, for whoever has its key.
	handler.Open(r.With(thanks.page.through...), forVisitors).Get("/f/{formID}/thanks", thanks.page.do)
	handler.Open(r.With(thanks.page.through...), forVisitors).Head("/f/{formID}/thanks", thanks.page.do)
	handler.Open(r.With(thanks.page.through...), forVisitors).Get("/f/{formID}/thanks/{key}", thanks.page.do)
	handler.Open(r.With(thanks.page.through...), forVisitors).Head("/f/{formID}/thanks/{key}", thanks.page.do)
	handler.Open(r.With(thanks.file.through...), forVisitors).Get("/f/{formID}/thanks/{key}/file", thanks.file.do)
	handler.Open(r.With(thanks.asked.through...), forVisitors).Head("/f/{formID}/thanks/{key}/file", thanks.asked.do)
	handler.Open(r, forVisitors).Get("/success", success.Success)
	handler.Open(r, forVisitors).Head("/success", success.Success)
}

// A download of a freebie takes so long as its reader does, so there are so many at once.
const mostDownloadsOfOne, mostDownloads = 6, 64

// fewAtOnce counts the downloads of one program, by place and all, and answers one too many.
func fewAtOnce(tooMany http.HandlerFunc) chi.Middlewares {
	places, all := &ratelimit.AtOnce{Most: mostDownloadsOfOne}, &ratelimit.AtOnce{Most: mostDownloads}
	return chi.Middlewares{func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			done, ok := places.Take(handler.CountedAs(r))
			if !ok {
				tooMany(w, r)
				return
			}
			defer done()
			gone, ok := all.Take("")
			if !ok {
				tooMany(w, r)
				return
			}
			defer gone()
			next.ServeHTTP(w, r)
		})
	}}
}

// thanksRoutes are the page of thanks and the file of its freebie.
type thanksRoutes struct {
	page, file posted
	// asked is the file asked about with HEAD: it is no download, and takes no place of one.
	asked posted
}

// maxBody is how long the body of a request may be, but where its address has its own.
const maxBody = 64 * 1024

// Who may look at ready-made forms how often: a page of a website with several of them, seen
// again and again, stays well within it.
const lookBurst, looksPerMinute = 120, 60

// How many reports of installs one place may send: several installs can stand behind one.
const reportsAtOnce, reportsAMinute = 10, 1

func rateLimitMiddleware(l *ratelimit.Limiter) func(http.Handler) http.Handler {
	return limited(l, handler.TooManyForAProgram)
}

// limited lets through what the limit of an address allows, and has refuse
// answer the rest.
func limited(l *ratelimit.Limiter, refuse http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := handler.CountedAs(r)
			if !l.Allow(ip) {
				refuse(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
