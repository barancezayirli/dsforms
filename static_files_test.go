package main

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The stylesheet and the script may be in more than one file, split by subject.
// What reads them reads all of them, in the order a page loads them.

var (
	loadsSheet  = regexp.MustCompile(`<link\b[^>]*\brel="stylesheet"[^>]*>`)
	loadsScript = regexp.MustCompile(`<script\b[^>]*\bsrc="[^"]*"[^>]*>`)
	fileAt      = regexp.MustCompile(`(?:href|src)="/(static/[^"?]+)\?v=([^"]*)"`)
)

// ofTheService is the sheet of what only the hosted service shows. An install has none of it
// (TestTheServiceHasASheetOfItsOwn).
const ofTheService = "static/hosted.css"

// ofTheWebsite is the sheet of the website of the service (T61): its letters are larger than any of the app's. An
// install has none of it either (TestAnInstallHasNoFileOfTheWebsite).
const ofTheWebsite = "static/website.css"

// ofTheReadyForm is the sheet of the ready-made form alone, which stands on other sites (T39): it has none of the app's.
const ofTheReadyForm = "static/form.css"

// forOtherSites is the script that other sites load, and no page of the app.
const forOtherSites = "static/embed.js"

// loaded is which files a page loads, in its order, and the versions it names.
func loaded(page string, tag *regexp.Regexp) (files, versions []string) {
	for _, one := range tag.FindAllString(page, -1) {
		m := fileAt.FindStringSubmatch(one)
		if m == nil {
			m = []string{"", one, "no version"}
		}
		files, versions = append(files, m[1]), append(versions, m[2])
	}
	return files, versions
}

// stylesheets are the files of the stylesheet that every page has, in the order that they
// load them. That is written in one place (TestNoPieceOfAPageIsWrittenTwice).
func stylesheets(t *testing.T) (files []string) {
	t.Helper()
	templates, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range templates {
		text, err := templateFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files, _ = loaded(string(text), loadsSheet)
		if files = slices.DeleteFunc(files, ofItsOwnPages); len(files) > 0 {
			return files
		}
	}
	t.Fatal("no template loads a stylesheet")
	return nil
}

func ofItsOwnPages(file string) bool {
	return file == ofTheService || file == ofTheReadyForm || file == ofTheWebsite
}

// allCSS is the whole stylesheet, those of their own pages at its end, with a line before each
// file that names it.
func allCSS(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	files := stylesheets(t)
	for _, one := range []string{ofTheService, ofTheReadyForm, ofTheWebsite} {
		if _, err := fs.Stat(staticFS, one); err == nil {
			files = append(files, one)
		}
	}
	for _, name := range files {
		text, err := staticFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString("/* file " + name + " */\n" + string(text) + "\n")
	}
	return all.String()
}

func TestEveryPageLoadsTheWholeLookInOneVersion(t *testing.T) { // GRD-R10, decided for T13
	t.Parallel()
	in := func(pattern string) []string {
		names, err := fs.Glob(staticFS, pattern)
		if err != nil || len(names) == 0 {
			t.Fatalf("no file is %s: %v", pattern, err)
		}
		return names
	}
	sheets, scripts := slices.DeleteFunc(in("static/*.css"), ofItsOwnPages), in("static/*.js")
	form, _ := templateFS.ReadFile("templates/public_form.html")
	ofTheFormAlone, _ := loaded(string(form), loadsScript)
	scripts = slices.DeleteFunc(scripts, func(file string) bool { return file == forOtherSites || slices.Contains(ofTheFormAlone, file) })
	r, _ := oauthRouter(t, site, true)
	stranger, v := newVisitor(t, r), admin(t, r)
	version := ""
	for name, a := range map[string]answer{
		"a page of the app": v.get("/admin/waitlists"), "the page to sign in": stranger.get("/admin/login"), "the page after a form": stranger.get("/success"),
		"a page that is not there": stranger.get("/nowhere"), "letting an app in": v.get(askForAccess(t, v)), "an app that is not trusted": v.get("/oauth/authorize?client_id=nobody"),
	} {
		files, versions := loaded(a.body, loadsSheet)
		if want := stylesheets(t); !slices.Equal(files, want) {
			t.Errorf("%s loads the stylesheets %v, want those of every page in their order, %v", name, files, want)
		}
		if !slices.Equal(slices.Sorted(slices.Values(files)), sheets) {
			t.Errorf("%s loads the stylesheets %v, and there are %v", name, files, sheets)
		}
		loads, of := loaded(a.body, loadsScript)
		if name == "a page of the app" && !slices.Equal(slices.Sorted(slices.Values(loads)), scripts) {
			t.Errorf("%s loads the scripts %v, and there are %v", name, loads, scripts)
		}
		for _, one := range append(versions, of...) {
			if version == "" {
				version = one
			}
			if one == "" || one != version {
				t.Errorf("%s names the version %q for a file, and another %q", name, one, version)
			}
		}
		for _, file := range append(files, loads...) {
			must(t, stranger.get("/"+file+"?v="+version), 200)
		}
	}
}

func TestNoPieceOfAPageIsWrittenTwice(t *testing.T) { // decided for T13: a part is one, or the two grow apart
	t.Parallel()
	const tooMany = 10 // lines in a row
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	stands, loads := map[string]string{}, []string{}
	for _, name := range names {
		text, err := templateFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if files, _ := loaded(string(text), loadsSheet); len(slices.DeleteFunc(files, ofItsOwnPages)) > 0 {
			loads = append(loads, name)
		}
		var lines []string
		for line := range strings.Lines(string(text)) {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
		for i := range max(len(lines)-tooMany+1, 0) {
			piece := strings.Join(lines[i:i+tooMany], "\n")
			if first, twice := stands[piece]; twice {
				t.Errorf("%s has %d lines in a row that %s has too, from %s", name, tooMany, first, lines[i])
				break
			}
			stands[piece] = name
		}
	}
	if len(loads) != 1 {
		t.Errorf("the stylesheets are written in %v, want one place for all pages", loads)
	}
	if len(stands) < 200 {
		t.Errorf("%d pieces looked at: this test looks past them", len(stands))
	}
}
