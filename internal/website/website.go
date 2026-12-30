// Package website is the website of the hosted service: what somebody reads who is not signed
// in. An install answers "not found" for all of it.
//
// It is given all that it shows and asks nobody: no database, no Stripe, no other site.
package website

import (
	"html/template"
	"net/http"

	"github.com/go-chi/chi/v5"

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
}

// Home is the page at "/" for whoever is not signed in.
func (s Site) Home(w http.ResponseWriter, r *http.Request) { panic("todo") }

// Routes registers every page but the home page, robots.txt and the sitemap.
func (s Site) Routes(r chi.Router) { panic("todo") }
