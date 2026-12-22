package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"html/template"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/go-chi/chi/v5"
)

// alwaysHealthy is the health check for routers under test, which have no
// database behind them.
//
// An explicit func rather than a nil meaning "skip": a nil that quietly means
// something is how the sidebar's degraded banner went missing for two rounds.
func alwaysHealthy(context.Context) error { return nil }

// TestHealthzReportsAnUnusableDatabase is the regression test for "nothing
// detected it".
//
// A failed backup restore could leave the process holding a closed database
// handle — every route 500s, and only a restart fixes it. /healthz returned a
// hardcoded "ok" throughout, so no orchestrator, monitor or human was told. The
// endpoint reported that the HTTP server was listening, which it always is,
// right up until it is useless.
func TestHealthzReportsAnUnusableDatabase(t *testing.T) {
	t.Parallel()

	r := newRouter(func(context.Context) error {
		return errors.New("sql: database is closed")
	}, nil)

	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("GET /healthz with an unusable database = %d, want %d.\n"+
			"A healthcheck that cannot fail cannot trigger a restart, and a restart "+
			"is the only thing that recovers this state.",
			w.Code, http.StatusServiceUnavailable)
	}
	if w.Body.String() == "ok" {
		t.Error(`GET /healthz body is still "ok" while the database is unusable`)
	}
}

func TestHealthz(t *testing.T) {
	t.Parallel()

	r := newRouter(alwaysHealthy, nil)

	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("GET /healthz status = %d, want %d", w.Code, http.StatusOK)
	}
	if w.Body.String() != "ok" {
		t.Errorf("GET /healthz body = %q, want %q", w.Body.String(), "ok")
	}
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	r := newRouter(alwaysHealthy, nil)
	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	tests := []struct {
		header string
		want   string
	}{
		{"X-Content-Type-Options", "nosniff"},
		{"X-Frame-Options", "DENY"},
		{"Referrer-Policy", "strict-origin-when-cross-origin"},
		{"Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.header, func(t *testing.T) {
			t.Parallel()
			got := w.Header().Get(tt.header)
			if got != tt.want {
				t.Errorf("%s = %q, want %q", tt.header, got, tt.want)
			}
		})
	}
}

func TestMaxBytesReader(t *testing.T) {
	t.Parallel()
	r := newRouter(alwaysHealthy, nil)
	// Add a test route that reads the body
	r.Post("/test-body", func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	bigBody := make([]byte, 65*1024)
	req := httptest.NewRequest("POST", "/test-body", bytes.NewReader(bigBody))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want %d", w.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := ratelimit.NewLimiter(2, 6, func() time.Time { return now })

	r := chi.NewRouter()
	r.With(rateLimitMiddleware(l)).Post("/test", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// First 2 requests succeed
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("POST", "/test", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i+1, w.Code)
		}
	}

	// 3rd request should be rate limited
	req := httptest.NewRequest("POST", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429", w.Code)
	}
}

func TestNotFoundHandler(t *testing.T) {
	t.Parallel()
	r := newRouter(alwaysHealthy, nil)
	req := httptest.NewRequest("GET", "/nonexistent-route", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Page not found") {
		t.Error("404 page content not rendered")
	}
}

func TestRecoveryMiddleware(t *testing.T) {
	t.Parallel()
	r := newRouter(alwaysHealthy, nil)
	r.Get("/panic-test", func(w http.ResponseWriter, r *http.Request) {
		panic("test panic")
	})
	req := httptest.NewRequest("GET", "/panic-test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
}

func TestRateLimitMiddlewareJSON(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := ratelimit.NewLimiter(1, 6, func() time.Time { return now })

	r := chi.NewRouter()
	r.With(rateLimitMiddleware(l)).Post("/test", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Exhaust
	req := httptest.NewRequest("POST", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	// Rate limited with JSON Accept
	req2 := httptest.NewRequest("POST", "/test", nil)
	req2.Header.Set("Accept", "application/json")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429", w2.Code)
	}
	var resp map[string]string
	json.NewDecoder(w2.Body).Decode(&resp)
	if resp["error"] != "too many requests" {
		t.Errorf("error = %q, want 'too many requests'", resp["error"])
	}
}

// TestTemplatesParse is the safety net this repo did not have. Every handler
// test builds its own inline fake templates, so nothing exercised the real
// files in templates/ — a typo in a page template was caught by neither
// `go build` nor `go test`, only by main() hitting log.Fatalf at runtime.
// Anything added to basePages or standalonePages is covered automatically.
func TestTemplatesParse(t *testing.T) {
	t.Parallel()

	templates, err := parseTemplates()
	if err != nil {
		t.Fatalf("parseTemplates() failed: %v", err)
	}

	for _, p := range handler.Pages {
		if templates[p.File] == nil {
			t.Errorf("template %q was not registered", p.File)
		}
	}
}

// TestBasePagesDefineContent catches a page template that parses fine but
// forgets its {{define "content"}} block — it would render as an empty shell in
// production with no error anywhere.
func TestBasePagesDefineContent(t *testing.T) {
	t.Parallel()

	templates, err := parseTemplates()
	if err != nil {
		t.Fatalf("parseTemplates() failed: %v", err)
	}

	for _, p := range handler.Pages {
		if p.Bare {
			continue
		}
		name, tmpl := p.File, templates[p.File]
		if tmpl == nil {
			t.Errorf("template %q was not registered", name)
			continue
		}
		if tmpl.Lookup("content") == nil {
			t.Errorf("template %q does not define a \"content\" block", name)
		}
		if tmpl.Lookup("base") == nil {
			t.Errorf("template %q lost the \"base\" definition when cloned", name)
		}
		if tmpl.Lookup("icons") == nil {
			t.Errorf("template %q is missing the \"icons\" sprite", name)
		}
	}
}

// TestIconSpriteCoversTemplateReferences fails when a template references an
// icon the sprite does not carry. Missing icons render as nothing at all — no
// console error, no broken-image glyph — so this is the only way to notice.
func TestIconSpriteCoversTemplateReferences(t *testing.T) {
	t.Parallel()

	sprite, err := templateFS.ReadFile("templates/icons.html")
	if err != nil {
		t.Fatalf("read icon sprite: %v", err)
	}
	have := map[string]bool{}
	for _, m := range regexp.MustCompile(`id="(ph-[a-z0-9-]+)"`).FindAllStringSubmatch(string(sprite), -1) {
		have[m[1]] = true
	}
	if len(have) == 0 {
		t.Fatal("icon sprite defines no symbols")
	}

	entries, err := templateFS.ReadDir("templates")
	if err != nil {
		t.Fatalf("read templates dir: %v", err)
	}
	used := regexp.MustCompile(`href="#(ph-[a-z0-9-]+)"`)
	for _, e := range entries {
		if e.IsDir() || e.Name() == "icons.html" {
			continue
		}
		body, err := templateFS.ReadFile("templates/" + e.Name())
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		for _, m := range used.FindAllStringSubmatch(string(body), -1) {
			if !have[m[1]] {
				t.Errorf("templates/%s references %q, which the sprite does not define", e.Name(), m[1])
			}
		}
	}
}

// TestStylesheetCommentsBalance guards a failure mode that is invisible in the
// browser: an unbalanced comment delimiter silently swallows the rule that
// follows it, and CSS has no error reporting to tell you.
//
// This is a regression test. The stylesheet header documented its source as
// "_ds/nocturne-*/styles.css", and the */ in that glob closed the comment
// early — which discarded the @font-face rule immediately after it. The page
// still rendered, quietly falling back to system-ui, and the only visible
// symptom was a console warning about a preloaded font going unused.
func TestStylesheetCommentsBalance(t *testing.T) {
	t.Parallel()

	css, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read stylesheet: %v", err)
	}

	depth := 0
	for _, m := range regexp.MustCompile(`/\*|\*/`).FindAllStringIndex(string(css), -1) {
		if string(css[m[0]:m[1]]) == "/*" {
			depth++
			continue
		}
		depth--
		if depth < 0 {
			ctx := string(css[max(0, m[0]-70):m[1]])
			t.Fatalf("stray */ at byte %d closes a comment that was never opened — "+
				"the rule after it will be silently dropped.\ncontext: %q", m[0], ctx)
		}
	}
	if depth != 0 {
		t.Errorf("unterminated CSS comment: %d block(s) left open", depth)
	}
}

// TestFontPreloadMatchesFontFace keeps the preload hint in base.html and the
// @font-face src in app.css pointing at the same file. If they drift, the
// browser downloads the font twice — or preloads one it never uses.
func TestFontPreloadMatchesFontFace(t *testing.T) {
	t.Parallel()

	css, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatalf("read stylesheet: %v", err)
	}
	base, err := templateFS.ReadFile("templates/base.html")
	if err != nil {
		t.Fatalf("read base template: %v", err)
	}

	face := regexp.MustCompile(`@font-face\s*\{[^}]*src:\s*url\('([^']+)'\)`).FindSubmatch(css)
	if face == nil {
		t.Fatal("app.css declares no @font-face with a quoted src url")
	}
	preload := regexp.MustCompile(`rel="preload"\s+href="([^"]+)"`).FindSubmatch(base)
	if preload == nil {
		t.Fatal("base.html has no rel=preload font hint")
	}
	if string(face[1]) != string(preload[1]) {
		t.Errorf("font url mismatch:\n  @font-face src: %s\n  preload href:   %s", face[1], preload[1])
	}

	// And the file it names must actually be embedded.
	path := strings.TrimPrefix(string(face[1]), "/")
	if _, err := staticFS.ReadFile(path); err != nil {
		t.Errorf("@font-face points at %s, which is not embedded: %v", face[1], err)
	}
}

// TestStandalonePagesExecute catches what TestTemplatesParse cannot: a template
// call to a definition that does not exist. Parsing accepts {{template "icons"}}
// happily and only fails when executed, so these pages have to actually render.
func TestStandalonePagesExecute(t *testing.T) {
	t.Parallel()

	templates, err := parseTemplates()
	if err != nil {
		t.Fatalf("parseTemplates() failed: %v", err)
	}

	for _, p := range handler.Pages {
		if !p.Bare {
			continue
		}
		name, tmpl := p.File, templates[p.File]
		if tmpl == nil {
			t.Errorf("template %q was not registered", name)
			continue
		}
		// login.html needs data; the error pages take none. Executing with a
		// permissive map keeps this a structural check rather than a fixture.
		var buf bytes.Buffer
		if err := tmpl.ExecuteTemplate(&buf, name, map[string]any{}); err != nil {
			t.Errorf("executing %s: %v", name, err)
			continue
		}
		if buf.Len() == 0 {
			t.Errorf("%s rendered nothing", name)
		}
	}
}

// TestErrorPagesRenderStyled404 covers the styled 404 that newRouter renders
// when it is given templates, over its plain-text fallback. Before the Nocturne
// redesign, templates/404.html and 500.html sat in the repo unparsed, and both
// errors went out as plain strings.
func TestErrorPagesRenderStyled404(t *testing.T) {
	t.Parallel()

	templates, err := parseTemplates()
	if err != nil {
		t.Fatalf("parseTemplates: %v", err)
	}
	r := newRouter(alwaysHealthy, templates)

	req := httptest.NewRequest("GET", "/nonexistent-route", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Page not found") {
		t.Errorf("styled 404 not rendered; got %.200q", body)
	}
	if !strings.Contains(body, "/static/app.css") {
		t.Error("404 page does not link the stylesheet")
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
}

// TestLandingPageIsSelfContained guards docs/index.html, which GitHub Pages
// serves with no Go server behind it — nothing else in the test suite touches
// it, and a missing icon or a stray external request would only be noticed by a
// visitor.
func TestLandingPageIsSelfContained(t *testing.T) {
	t.Parallel()

	page, err := os.ReadFile("docs/index.html")
	if err != nil {
		t.Fatalf("read landing page: %v", err)
	}
	html := string(page)

	// Every referenced icon must be defined in the inlined sprite. A missing
	// one renders as nothing at all: no error, no broken-image glyph.
	defined := map[string]bool{}
	for _, m := range regexp.MustCompile(`<symbol id="(ph-[a-z0-9-]+)"`).FindAllStringSubmatch(html, -1) {
		defined[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`href="#(ph-[a-z0-9-]+)"`).FindAllStringSubmatch(html, -1) {
		if !defined[m[1]] {
			t.Errorf("landing page references %q, which its sprite does not define", m[1])
		}
	}

	// The font is the only third-party request the page is allowed to make: no
	// analytics, no tracker, no CDN-hosted icon font or script.
	for _, m := range regexp.MustCompile(`(?:src|href)="(https?://[^"]+)"`).FindAllStringSubmatch(html, -1) {
		u := m[1]
		if strings.HasPrefix(u, "https://fonts.googleapis.com") ||
			strings.HasPrefix(u, "https://fonts.gstatic.com") ||
			strings.HasPrefix(u, "https://github.com/") {
			continue
		}
		t.Errorf("landing page makes an unexpected external request: %s", u)
	}

	// Every in-page anchor must resolve, or a nav link scrolls nowhere.
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`id="([a-z0-9-]+)"`).FindAllStringSubmatch(html, -1) {
		ids[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`href="#([a-z0-9-]+)"`).FindAllStringSubmatch(html, -1) {
		if strings.HasPrefix(m[1], "ph-") {
			continue // icon reference, checked above
		}
		if !ids[m[1]] {
			t.Errorf("landing page links to #%s, which does not exist on the page", m[1])
		}
	}
}

// TestRecoveryRendersStyled500 covers the 500 half of newRouter's error pages.
// Before the Nocturne redesign, templates/500.html sat in the repo unparsed
// and the recovery middleware wrote a plain string.
func TestRecoveryRendersStyled500(t *testing.T) {
	t.Parallel()

	templates, err := parseTemplates()
	if err != nil {
		t.Fatalf("parseTemplates: %v", err)
	}
	r := newRouter(alwaysHealthy, templates)

	r.Get("/boom", func(w http.ResponseWriter, r *http.Request) { panic("boom") })

	req := httptest.NewRequest("GET", "/boom", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Something went wrong") {
		t.Errorf("styled 500 not rendered; got %.160q", w.Body.String())
	}
}

// TestRoutersDoNotShareErrorPages pins that each router renders its own error
// pages.
//
// The styled 500 used to live in a package-level variable, assigned whenever a
// separate errorPages step ran on a router, so one router's templates decided
// how every other router in the process rendered a panic. Under -race it was a
// data race between the parallel tests that built a styled router: those in
// routes_test.go, through testRouter, and TestErrorPagesRenderStyled404. It
// failed CI intermittently. Without the race detector it was a router rendering
// a page it was never given, which is what this test checks, deterministically.
func TestRoutersDoNotShareErrorPages(t *testing.T) {
	t.Parallel()

	templates, err := parseTemplates()
	if err != nil {
		t.Fatalf("parseTemplates: %v", err)
	}
	// Build order doesn't matter: with a shared page, whichever router did not
	// set it last fails its row. The 404 was always per router; its rows are
	// there to keep it that way.
	plain := newRouter(alwaysHealthy, nil)
	styled := newRouter(alwaysHealthy, templates)

	for _, r := range []*chi.Mux{plain, styled} {
		r.Get("/boom", func(w http.ResponseWriter, r *http.Request) { panic("boom") })
	}

	tests := []struct {
		name       string
		router     *chi.Mux
		path       string
		wantStatus int
		want       string // must appear in the body
		notWant    string // must not appear; empty skips the check
	}{
		{"plain 500", plain, "/boom", http.StatusInternalServerError, "Internal Server Error", "Something went wrong"},
		{"styled 500", styled, "/boom", http.StatusInternalServerError, "Something went wrong", ""},
		{"plain 404", plain, "/nowhere", http.StatusNotFound, "Page not found", "app.css"},
		{"styled 404", styled, "/nowhere", http.StatusNotFound, "/static/app.css", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			tt.router.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			body := w.Body.String()
			if !strings.Contains(body, tt.want) {
				t.Errorf("body lacks %q; got %.160q", tt.want, body)
			}
			if tt.notWant != "" && strings.Contains(body, tt.notWant) {
				t.Errorf("body contains %q, a page this router was never given; got %.160q",
					tt.notWant, body)
			}
		})
	}
}

// TestErrorPagesFallBackPerTemplate pins what newRouter does with a templates
// map that is neither complete nor nil. Production can't build one, because
// parseTemplates fails startup without 404.html or 500.html. But every test
// that passes nil relies on the fallback being per template, and nothing
// checked it: an all-or-nothing `templates == nil` passed the suite.
//
// The status is the part that must survive a broken template. render writes
// the header before executing, so a template that fails still sends the right
// code with an empty or truncated body. Rendering into a buffer first, the
// obvious fix for the body, would send 200 instead unless it keeps this.
func TestErrorPagesFallBackPerTemplate(t *testing.T) {
	t.Parallel()

	full, err := parseTemplates()
	if err != nil {
		t.Fatalf("parseTemplates: %v", err)
	}
	with := func(name string, tmpl *template.Template) map[string]*template.Template {
		m := maps.Clone(full)
		m[name] = tmpl
		return m
	}
	without := func(name string) map[string]*template.Template {
		m := maps.Clone(full)
		delete(m, name)
		return m
	}
	// Parses, then fails when executed: the sub-template does not exist.
	broken := func(name string) *template.Template {
		return template.Must(template.New(name).Parse(`{{template "missing"}}`))
	}

	tests := []struct {
		name       string
		templates  map[string]*template.Template
		path       string
		wantStatus int
		want       string // must appear in the body; empty skips the check
	}{
		{"no 404.html: plain 404", without("404.html"), "/nowhere", http.StatusNotFound, "Page not found"},
		{"no 404.html: styled 500 unaffected", without("404.html"), "/boom", http.StatusInternalServerError, "Something went wrong"},
		{"no 500.html: plain 500", without("500.html"), "/boom", http.StatusInternalServerError, "Internal Server Error"},
		{"no 500.html: styled 404 unaffected", without("500.html"), "/nowhere", http.StatusNotFound, "/static/app.css"},
		{"404.html fails to execute: status survives", with("404.html", broken("404.html")), "/nowhere", http.StatusNotFound, ""},
		{"500.html fails to execute: status survives", with("500.html", broken("500.html")), "/boom", http.StatusInternalServerError, ""},
		// The one input that reaches the nested recover: without it this
		// panic escapes ServeHTTP and takes the test binary down.
		{"500.html panics: nested recover answers", with("500.html", nil), "/boom", http.StatusInternalServerError, "Internal Server Error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRouter(alwaysHealthy, tt.templates)
			r.Get("/boom", func(w http.ResponseWriter, r *http.Request) { panic("boom") })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))

			if w.Code != tt.wantStatus {
				t.Errorf("GET %s status = %d, want %d", tt.path, w.Code, tt.wantStatus)
			}
			if tt.want != "" && !strings.Contains(w.Body.String(), tt.want) {
				t.Errorf("GET %s body lacks %q; got %.160q", tt.path, tt.want, w.Body.String())
			}
		})
	}
}

// TestUploadFormsReachTheirHandler checks the whole seam an upload crosses, not
// the one link of it that broke last time.
//
// templates/backups.html posted its file as name="backup" while
// BackupHandler.Import read r.FormFile("file"), so database restore failed on
// every use from the Nocturne port (664bfbc) until it was fixed: the operator
// picked a .db, confirmed a prompt saying the change could not be undone, and
// got "No file uploaded."
//
// The handler suite stayed green throughout, because it builds its own multipart
// body and posts "file" — it encoded the handler's half of the contract and
// never the template's, leaving the seam between them owned by nobody.
//
// The first version of this test checked only that a file input's name appeared
// in SOME handler's FormFile call. That closes the reported instance and not the
// mechanism: it goes green again the moment any second upload field exists
// anywhere, and it is blind to the two other ways this same form breaks with the
// same symptom — a missing enctype (the browser posts only the filename) and an
// action pointing at a route that does not accept the post. So each upload form
// is now followed all the way through: enctype, then action to route, then route
// to handler method, then the field name that method actually reads.
func TestUploadFormsReachTheirHandler(t *testing.T) {
	t.Parallel()

	routes := postRoutes(t)
	reads := formFileNamesByMethod(t)

	forms := uploadForms(t)
	if len(forms) == 0 {
		t.Fatal("no upload forms found in templates; the scan is no longer matching them")
	}

	for _, f := range forms {
		where := fmt.Sprintf("templates/%s (form action=%q)", f.file, f.action)

		if !strings.Contains(f.enctype, "multipart/form-data") {
			t.Errorf("%s carries a file input but enctype is %q.\nWithout "+
				"multipart/form-data the browser posts the file NAME as an ordinary "+
				"field and no bytes at all, so FormFile returns ErrMissingFile and the "+
				"operator is told no file was uploaded.", where, f.enctype)
			continue
		}
		if f.field == "" {
			t.Errorf("%s has a file input with no name attribute, so it posts nothing", where)
			continue
		}

		method, ok := routes[normalizePath(f.action)]
		if !ok {
			t.Errorf("%s posts to a path with no POST route in main.go.\nThe request "+
				"is answered by the router, not the handler — a 405, after the operator "+
				"confirmed the action.", where)
			continue
		}
		if !reads[method][f.field] {
			t.Errorf("%s posts its upload as name=%q, but %s reads %v.\nThe upload "+
				"arrives empty and the operator is told the file is missing.",
				where, f.field, method, slices.Sorted(maps.Keys(reads[method])))
		}
	}
	t.Logf("checked %d upload form(s) against %d POST route(s)", len(forms), len(routes))
}

// uploadForm is one <form> in a template that contains a file input.
type uploadForm struct {
	file, action, enctype, field string
}

func uploadForms(t *testing.T) []uploadForm {
	t.Helper()
	entries, err := templateFS.ReadDir("templates")
	if err != nil {
		t.Fatalf("read templates dir: %v", err)
	}
	formRe := regexp.MustCompile(`(?s)<form\b[^>]*>.*?</form>`)
	fileRe := regexp.MustCompile(`<input[^>]*type="file"[^>]*>`)
	attr := func(tag, name string) string {
		m := regexp.MustCompile(name + `="([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		return m[1]
	}

	var out []uploadForm
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		body, err := templateFS.ReadFile("templates/" + e.Name())
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		for _, form := range formRe.FindAllString(string(body), -1) {
			input := fileRe.FindString(form)
			if input == "" {
				continue
			}
			openTag := form[:strings.Index(form, ">")+1]
			out = append(out, uploadForm{
				file:    e.Name(),
				action:  attr(openTag, "action"),
				enctype: attr(openTag, "enctype"),
				field:   attr(input, "name"),
			})
		}
	}
	return out
}

// postRoutes maps each POST route pattern in main.go to the handler method bound
// to it, as "TypeName.MethodName".
func postRoutes(t *testing.T) map[string]string {
	t.Helper()
	_, files := astcheck.Package(t, ".")

	// Handler variable -> type name, from `x := &handler.XHandler{...}`.
	varType := map[string]string{}
	for _, f := range files {
		local := astcheck.ImportedAs(f, handlerPkg)
		if len(local) == 0 {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				return true
			}
			name, ok := as.Lhs[0].(*ast.Ident)
			if !ok {
				return true
			}
			rhs := as.Rhs[0]
			if u, ok := rhs.(*ast.UnaryExpr); ok {
				rhs = u.X
			}
			lit, ok := rhs.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if sel, ok := lit.Type.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && local[id.Name] {
					varType[name.Name] = sel.Sel.Name
				}
			}
			return true
		})
	}

	out := map[string]string{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Post" {
				return true
			}
			pat, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			path, err := strconv.Unquote(pat.Value)
			if err != nil {
				return true
			}
			h, ok := call.Args[1].(*ast.SelectorExpr)
			if !ok {
				return true
			}
			recv, ok := h.X.(*ast.Ident)
			if !ok {
				return true
			}
			if typ, ok := varType[recv.Name]; ok {
				out[normalizePath(path)] = typ + "." + h.Sel.Name
			}
			return true
		})
	}
	if len(out) == 0 {
		t.Fatal("found no POST routes in main.go; the scan is no longer matching them")
	}
	return out
}

// formFileNamesByMethod maps "TypeName.MethodName" to the FormFile names that
// method reads.
func formFileNamesByMethod(t *testing.T) map[string]map[string]bool {
	t.Helper()
	_, files := astcheck.Package(t, "internal/handler")

	out := map[string]map[string]bool{}
	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 || fn.Body == nil {
				continue
			}
			typ := fn.Recv.List[0].Type
			if star, ok := typ.(*ast.StarExpr); ok {
				typ = star.X
			}
			id, ok := typ.(*ast.Ident)
			if !ok {
				continue
			}
			key := id.Name + "." + fn.Name.Name
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "FormFile" {
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok {
					return true
				}
				name, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				if out[key] == nil {
					out[key] = map[string]bool{}
				}
				out[key][name] = true
				return true
			})
		}
	}
	if len(out) == 0 {
		t.Fatal("found no FormFile call sites in internal/handler; the scan is no longer matching them")
	}
	return out
}

// normalizePath reduces a template action and a chi route pattern to a common
// form, so `/admin/forms/{{.Form.ID}}/x` and `/admin/forms/{id}/x` compare equal.
func normalizePath(p string) string {
	p = regexp.MustCompile(`\{\{[^}]*\}\}`).ReplaceAllString(p, "{}")
	p = regexp.MustCompile(`\{[^{}]+\}`).ReplaceAllString(p, "{}")
	return strings.TrimSuffix(p, "/")
}

// TestUnknownSubcommandDoesNotStartTheServer pins a dispatch that used to fall
// through.
//
// The switch over os.Args[1] had no default, so anything it did not recognise
// carried on into normal startup: `formward --help` began serving, and so did
// `formward backupp create` or any typo in a deploy script. Starting a server is
// the least safe response available to "I do not understand this command" — the
// operator believes one thing happened while another did.
//
// AGENTS.md §4: in a switch over a closed value set the safe outcome is never the
// fall-through; name every case and let the default deny.
func TestUnknownSubcommandDoesNotStartTheServer(t *testing.T) {
	t.Parallel()
	fset, files := astcheck.Package(t, ".")

	var found, hasDefault bool
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			// The dispatch is the switch over os.Args[1].
			idx, ok := sw.Tag.(*ast.IndexExpr)
			if !ok {
				return true
			}
			sel, ok := idx.X.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Args" {
				return true
			}
			found = true
			for _, c := range sw.Body.List {
				if cc, ok := c.(*ast.CaseClause); ok && cc.List == nil {
					hasDefault = true
				}
			}
			if !hasDefault {
				t.Errorf("main.go:%d switches on os.Args with no default clause.\n"+
					"An unrecognised subcommand then falls through and starts the "+
					"server, so a typo silently serves instead of reporting the typo.",
					fset.Position(sw.Pos()).Line)
			}
			return true
		})
	}
	if !found {
		t.Fatal("no switch over os.Args found; the scan is not reading the dispatch")
	}
}

// TestParseTokenExpiry pins the CLI's expiry argument.
//
// The argument exists because MCP_TOKEN_TTL_DAYS is read by the server from the
// environment, and the CLI deliberately does not load config — doing so would
// demand SECRET_KEY and make the command useless on a fresh install, which is
// exactly when it is wanted. Left open, that meant a CLI token could never
// expire. Now it takes the days itself.
func TestParseTokenExpiry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"omitted means no expiry", "", 0, false},
		{"an explicit zero means no expiry", "0", 0, false},
		{"ninety days", "90", 90 * 24 * time.Hour, false},
		{"one day", "1", 24 * time.Hour, false},
		// Refused rather than clamped: a negative expiry would mint a token that
		// is already dead, and silently turning it into "never expires" grants
		// more than was asked for.
		{"negative is refused", "-1", 0, true},
		{"not a number is refused", "ninety", 0, true},
		{"a float is refused", "1.5", 0, true},
		{"whitespace is refused", " 90", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseTokenExpiry(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseTokenExpiry(%q) = %v, want an error", tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseTokenExpiry(%q) error = %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("parseTokenExpiry(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
