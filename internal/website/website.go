// Package website is the website of the hosted service: what somebody reads who is not signed
// in. An install answers "not found" for all of it.
//
// It is given all that it shows and asks nobody itself: no database, no Stripe, no other site.
// The plans it is given by a function, which reads what is kept.
package website

import (
	"encoding/xml"
	"html/template"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/legal"
)

// Page is one page of the website.
type Page struct {
	// Path is its address, written out once more where Routes registers it: the browser tests
	// read the addresses there.
	Path string
	// File is its template, which is in handler.Pages too. It is given AssetVer and Site, and
	// web_legal.html also Page, the text that is read, and Pages, all four.
	File string
}

// Pages is every page there is, in the order of the sitemap. The home page is among them,
// though its address is the front door's: whoever is signed in gets the app there.
var Pages = []Page{
	{Path: "/", File: "web_home.html"},
	{Path: "/pricing", File: "web_pricing.html"},
	{Path: "/self-hosting", File: "web_selfhost.html"},
	{Path: "/terms", File: "web_legal.html"},
	{Path: "/privacy", File: "web_legal.html"},
	{Path: "/acceptable-use", File: "web_legal.html"},
	{Path: "/data", File: "web_legal.html"},
}

// Site answers for the website.
type Site struct {
	Templates map[string]*template.Template
	AssetVer  string
	Legal     []legal.Page
	BaseURL   string // BASE_URL, which every whole address is made of, and never a request
	// ForSale is what is sold now. It is nil where nothing is, for want of Stripe's settings.
	ForSale func() (handler.ForSale, error)
	// Seen is told of each page of Pages that was sent to somebody who opened it. nil is nobody.
	Seen func(*http.Request)
	// Pause is the name of the cookie of a browser whose visits aren't to be counted.
	Pause string
	// Counts says that visits are counted here.
	Counts bool
}

// ownHas is what a server of one's own has, as the card beside the plans says it.
var ownHas = []handler.PlanLine{{Text: "Every feature", In: true}, {Text: "No limits", In: true}, {Text: "Open source", In: true}}

// dontCountPath is the address of the page that says no to being counted.
const dontCountPath = "/privacy/dont-count"

// whoReads is why nothing of the website asks for a role.
const whoReads = "whoever reads our website"

// Home is the page at "/" for whoever is not signed in.
func (s Site) Home(w http.ResponseWriter, r *http.Request) { s.opened(w, r, "web_home.html") }

// opened is show for a page of Pages, of which Seen is told once it is sent.
func (s Site) opened(w http.ResponseWriter, r *http.Request, file string, more ...any) {
	if s.show(w, file, more...) && r.Method == http.MethodGet && s.Seen != nil {
		s.Seen(r)
	}
}

// pauseFor is how long a browser keeps that it said no. Browsers keep nothing for longer.
const pauseFor = 400 * 24 * time.Hour

// dontCount is the page with the one button that says no to being counted, and, once it was
// pressed, says so. It is not one of Pages, and is not counted itself.
func (s Site) dontCount(w http.ResponseWriter, r *http.Request) {
	_, err := r.Cookie(s.Pause)
	s.show(w, "web_dontcount.html", "Paused", err == nil, "Counts", s.Counts)
}

// pause is what the button sends. The cookie is the same in every browser, so that it tells
// nobody apart. A form of another site is refused before it gets here (fromItsOwnPages).
func (s Site) pause(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: s.Pause, Value: "1", Path: "/", MaxAge: int(pauseFor.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, dontCountPath, http.StatusSeeOther)
}

// Routes registers every page but the home page, robots.txt and the sitemap.
func (s Site) Routes(r chi.Router) {
	selfHosting := func(w http.ResponseWriter, r *http.Request) { s.opened(w, r, "web_selfhost.html") }
	open := handler.Open(r, whoReads)
	open.Get("/pricing", s.pricing)
	open.Head("/pricing", s.pricing)
	open.Get("/self-hosting", selfHosting)
	open.Head("/self-hosting", selfHosting)
	terms, privacy, use, data := s.legal("/terms"), s.legal("/privacy"), s.legal("/acceptable-use"), s.legal("/data")
	open.Get("/terms", terms)
	open.Head("/terms", terms)
	open.Get("/privacy", privacy)
	open.Head("/privacy", privacy)
	open.Get("/privacy/dont-count", s.dontCount)
	open.Head("/privacy/dont-count", s.dontCount)
	open.Post("/privacy/dont-count", s.pause)
	open.Get("/acceptable-use", use)
	open.Head("/acceptable-use", use)
	open.Get("/data", data)
	open.Head("/data", data)
	open.Get("/robots.txt", s.robots)
	open.Head("/robots.txt", s.robots)
	open.Get("/sitemap.xml", s.sitemap)
	open.Head("/sitemap.xml", s.sitemap)
}

// whole is the address of the service, to which a path is added.
func (s Site) whole() string { return strings.TrimRight(s.BaseURL, "/") }

func (s Site) pricing(w http.ResponseWriter, r *http.Request) {
	var sold handler.ForSale
	if s.ForSale != nil {
		var err error
		if sold, err = s.ForSale(); err != nil {
			s.broke(w, err)
			return
		}
	}
	s.opened(w, r, "web_pricing.html", "ForSale", sold, "Own", ownHas)
}

func (s Site) broke(w http.ResponseWriter, err error) {
	log.Printf("website: %v", err)
	handler.ErrorPage(w, s.Templates, "500.html", http.StatusInternalServerError, "Something went wrong", s.AssetVer, "")
}

// legal is the page at path with one of the legal texts.
func (s Site) legal(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		i := slices.IndexFunc(s.Legal, func(one legal.Page) bool { return one.Path == path })
		if i < 0 {
			handler.ErrorPage(w, s.Templates, "404.html", http.StatusNotFound, "Not found", s.AssetVer, "")
			return
		}
		s.opened(w, r, "web_legal.html", "Page", s.Legal[i], "Pages", s.Legal)
	}
}

// show sends a page, with more of name and value in turn. The address of the home page is the
// app's once somebody signs in, so no browser keeps a page without asking again.
func (s Site) show(w http.ResponseWriter, file string, more ...any) (sent bool) {
	w.Header().Set("Cache-Control", "no-cache")
	data := map[string]any{"AssetVer": s.AssetVer, "Site": s.whole()}
	for i := 0; i+1 < len(more); i += 2 {
		data[more[i].(string)] = more[i+1]
	}
	if err := handler.WritePage(w, s.Templates[file], file, http.StatusOK, data); err != nil {
		s.broke(w, err)
		return false
	}
	return true
}

// robots lets robots look at the pages of the website and at the files they are made with,
// and at the ready-made forms: the app and what customers are sent are not to be listed.
func (s Site) robots(w http.ResponseWriter, _ *http.Request) {
	// A ready-made form and its script are loaded by customers' own pages, and a search
	// robot has to see the form there. The form's answer says itself that it is not to be listed.
	text := "User-agent: *\nDisallow: /\nAllow: /static/\nAllow: /sitemap.xml$\nAllow: /embed.js\nAllow: /f/*/form$\n"
	for _, page := range Pages {
		// With a query too, so that a shared link that carries one keeps its preview.
		text += "Allow: " + page.Path + "$\nAllow: " + page.Path + "?\n"
	}
	text += "\nSitemap: " + s.whole() + "/sitemap.xml\n"
	send(w, "text/plain; charset=utf-8", []byte(text))
}

// sitemap lists the pages of the website.
func (s Site) sitemap(w http.ResponseWriter, _ *http.Request) {
	type address struct {
		Loc string `xml:"loc"`
	}
	set := struct {
		XMLName xml.Name  `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []address `xml:"url"`
	}{}
	for _, page := range Pages {
		set.URLs = append(set.URLs, address{s.whole() + page.Path})
	}
	body, err := xml.Marshal(set)
	if err != nil {
		log.Printf("website: sitemap: %v", err)
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	send(w, "application/xml; charset=utf-8", append([]byte(xml.Header), body...))
}

func send(w http.ResponseWriter, kind string, body []byte) {
	w.Header().Set("Content-Type", kind)
	if _, err := w.Write(body); err != nil {
		log.Printf("website: %v", err) // the browser has gone
	}
}
