package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
)

// The pages and the static files that the program carries in itself.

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

// asOnTheService gives the hosted service its own pages of a failure and of what is not
// there: they are given no data that says whose program it is. Each is parsed anew, as a set
// that has sent a page is not changed any more.
func asOnTheService(templates map[string]*template.Template) {
	funcs := handler.TemplateFuncs()
	funcs["onService"] = func() bool { return true }
	for _, page := range []string{"404.html", "500.html"} {
		files := []string{"templates/" + page}
		for _, p := range handler.TemplatePartials {
			files = append(files, "templates/"+p)
		}
		// It was parsed once already, by parseTemplates, so this can't fail.
		templates[page] = template.Must(template.New(page).Funcs(funcs).ParseFS(templateFS, files...))
	}
}

// assetVersion is a short content hash over every embedded static file. Pages
// append it to their asset URLs as ?v=…, which is what makes the long
// Cache-Control below safe: the URL changes whenever the bytes do, so an
// upgraded binary is picked up immediately instead of serving a cached
// stylesheet for the rest of the hour. The files are in the program, so it is
// worked out once: the hosted service asks for it with every organization it
// opens, and each time would read every file into memory again.
var assetVersion = sync.OnceValue(func() string {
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
})

// staticHandler serves the embedded assets. Cached hard, because every URL
// carries the content hash from assetVersion. What only the hosted service has, its sheets and
// the pictures of its website, is not there on an install.
func staticHandler(hosted bool) http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Fatalf("static assets: %v", err)
	}
	// They are in no listing, so that the folder reads the same on both.
	sub = without{FS: sub, names: []string{"hosted.css", "website.css", "web"}, opens: hosted}
	fileServer := http.FileServer(http.FS(sub))
	return http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		fileServer.ServeHTTP(w, r)
	}))
}

// embedScript is the script that other websites load. It is kept for an hour, so that a changed
// one reaches every site by then: it has no version in its address.
func embedScript(w http.ResponseWriter, _ *http.Request) {
	script, err := staticFS.ReadFile("static/embed.js")
	if err != nil {
		log.Printf("embed script: %v", err)
		http.Error(w, "not available", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if _, err := w.Write(script); err != nil {
		log.Printf("embed script: %v", err) // the browser has gone
	}
}

// without is a folder of files that does not list some of them, and unless opens is as if
// those were not there, a folder with all that is in it.
type without struct {
	fs.FS
	names []string
	opens bool
}

func (w without) Open(name string) (fs.File, error) {
	first, _, _ := strings.Cut(name, "/")
	if slices.Contains(w.names, first) && !w.opens {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	f, err := w.FS.Open(name)
	if err != nil {
		return f, fmt.Errorf("static assets: %w", err)
	}
	if dir, ok := f.(fs.ReadDirFile); ok && name == "." {
		return listedWithout{dir, w.names}, nil
	}
	return f, nil
}

type listedWithout struct {
	fs.ReadDirFile
	names []string
}

func (l listedWithout) ReadDir(n int) ([]fs.DirEntry, error) {
	all, err := l.ReadDirFile.ReadDir(n)
	return slices.DeleteFunc(all, func(e fs.DirEntry) bool { return slices.Contains(l.names, e.Name()) }), err
}
