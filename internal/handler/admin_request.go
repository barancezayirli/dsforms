package handler

import (
	"errors"
	"html/template"
	"log"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// What every address does alike with a request.

// RenderAsked sends a page with a question over it, or, where the script lays it over the page
// that is there, the question alone: the part of the page that is called "drawer".
func (b *Base) RenderAsked(w http.ResponseWriter, r *http.Request, file string, status int, data any) {
	name := "base"
	if piece(w, r) {
		name = "drawer"
	}
	b.send(w, file, name, status, data)
}

// piece says whether the script asks for a part of the page in place of the
// whole, and marks the answer for the browser: the two share an address, so what
// comes back depends on the header, and a part is never kept, or "Back" would
// show it as if it were the page. An address that has pieces calls it before it
// can answer in any way.
func piece(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Add("Vary", "X-Fragment")
	if r.Header.Get("X-Fragment") == "" {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	return true
}

// badForm answers what was sent but makes no sense, with the page for what went
// wrong.
func badForm(w http.ResponseWriter, templates map[string]*template.Template, status int, assetVer, root string) {
	ErrorPage(w, templates, "500.html", status, "bad request", assetVer, root)
}

// ReadableForm stands before the addresses that take a form: one that is too
// large or can't be read gets the page for what went wrong, and nothing is done.
// ownBody names the addresses that read what is sent themselves.
func ReadableForm(templates map[string]*template.Template, assetVer, root string, ownBody func(path string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && !ownBody(r.URL.Path) {
				if err := readForm(r); err != nil {
					log.Printf("read form of %s: %v", loggedAs(r), err)
					status := http.StatusBadRequest
					var large *http.MaxBytesError
					if errors.As(err, &large) {
						status = http.StatusRequestEntityTooLarge
					}
					badForm(w, templates, status, assetVer, root)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// loggedAs is how the log names the address of a request: by its path, but for one that
// holds the secret of a link from an email, which is named by its route.
func loggedAs(r *http.Request) string {
	if route := chi.RouteContext(r.Context()); route != nil && strings.Contains(route.RoutePattern(), "{secret}") {
		return route.RoutePattern()
	}
	return r.URL.Path
}

// readForm reads a form however it was sent, as r.FormValue would, and says
// when it can't. What it read stays for the address behind.
func readForm(r *http.Request) error {
	// First by itself: ParseMultipartForm forgets this error for a form that is
	// not sent in parts.
	if err := r.ParseForm(); err != nil {
		return err
	}
	// The body is capped well below what is held in memory.
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return err
	}
	return nil
}
