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
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/handler"
)

// Page is one page of the website.
type Page struct {
	// Path is its address, written out once more where Routes registers it: the browser tests
	// read the addresses there.
	Path string
	// File is its template, which is in handler.Pages too. It is given AssetVer and Site.
	File string
}

// Pages is every page there is, in the order of the sitemap. The home page is among them,
// though its address is the front door's: whoever is signed in gets the app there.
var Pages = []Page{
	{Path: "/", File: "web_home.html"},
	{Path: "/pricing", File: "web_pricing.html"},
	{Path: "/self-hosting", File: "web_selfhost.html"},
}

// Site answers for the website.
type Site struct {
	Templates map[string]*template.Template
	AssetVer  string
	BaseURL   string // BASE_URL, which every whole address is made of, and never a request
	// ForSale is what is sold now. It is nil where nothing is, for want of Stripe's settings.
	ForSale func() (handler.ForSale, error)
}

// ownHas is what a server of one's own has, as the card beside the plans says it.
var ownHas = []handler.PlanLine{{Text: "Every feature", In: true}, {Text: "No limits", In: true}, {Text: "Open source", In: true}}

// whoReads is why nothing of the website asks for a role.
const whoReads = "whoever reads our website"

// Home is the page at "/" for whoever is not signed in.
func (s Site) Home(w http.ResponseWriter, r *http.Request) { s.show(w, "web_home.html", nil) }

// Routes registers every page but the home page, robots.txt and the sitemap.
func (s Site) Routes(r chi.Router) {
	selfHosting := func(w http.ResponseWriter, _ *http.Request) { s.show(w, "web_selfhost.html", nil) }
	open := handler.Open(r, whoReads)
	open.Get("/pricing", s.pricing)
	open.Head("/pricing", s.pricing)
	open.Get("/self-hosting", selfHosting)
	open.Head("/self-hosting", selfHosting)
	open.Get("/robots.txt", s.robots)
	open.Head("/robots.txt", s.robots)
	open.Get("/sitemap.xml", s.sitemap)
	open.Head("/sitemap.xml", s.sitemap)
}

// whole is the address of the service, to which a path is added.
func (s Site) whole() string { return strings.TrimRight(s.BaseURL, "/") }

func (s Site) pricing(w http.ResponseWriter, _ *http.Request) {
	var sold handler.ForSale
	if s.ForSale != nil {
		var err error
		if sold, err = s.ForSale(); err != nil {
			s.broke(w, err)
			return
		}
	}
	s.show(w, "web_pricing.html", &sold)
}

func (s Site) broke(w http.ResponseWriter, err error) {
	log.Printf("website: %v", err)
	handler.ErrorPage(w, s.Templates, "500.html", http.StatusInternalServerError, "Something went wrong", s.AssetVer, "")
}

// show sends a page. The address of the home page is the app's once somebody signs in, so
// no browser keeps a page without asking again.
func (s Site) show(w http.ResponseWriter, file string, sold *handler.ForSale) {
	w.Header().Set("Cache-Control", "no-cache")
	data := map[string]any{"AssetVer": s.AssetVer, "Site": s.whole()}
	if sold != nil {
		data["ForSale"], data["Own"] = *sold, ownHas
	}
	if err := handler.WritePage(w, s.Templates[file], file, http.StatusOK, data); err != nil {
		s.broke(w, err)
	}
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
