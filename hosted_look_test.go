package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// What only the hosted service shows is drawn by a sheet of its own, so that an install's pages
// and files stay as they are. The guards of the look read it with the others (allCSS).

func TestTheServiceHasASheetOfItsOwn(t *testing.T) { // ORG-AC29, GRD-R10
	t.Parallel()
	const address = "/" + ofTheService
	// What a plan has and costs is drawn by it alone: no page of an install shows a plan (E2 of phase 6).
	ofAPlan := regexp.MustCompile(`\.(?:plans?|plan-[a-z]+|has|stops|extra-rows|extras-box|price)\b`)
	for _, name := range append(stylesheets(t), ofTheService) {
		text, err := fs.ReadFile(staticFS, name)
		if err != nil {
			t.Fatal(err)
		}
		if rule := ofAPlan.FindString(string(text)); (rule != "") != (name == ofTheService) {
			t.Errorf("ORG-AC29 %s has a rule for a plan: %q; they belong in %s alone, which an install doesn't have", name, rule, ofTheService)
		}
	}
	r, _ := testRouter(t)
	v := admin(t, r)
	eachPage(t, v, func(path, _ string, a answer) {
		if strings.Contains(a.body, "hosted.css") {
			t.Errorf("ORG-AC29 %s of an install names the sheet of the service", path)
		}
	})
	for _, method := range []string{"GET", "HEAD"} {
		for _, query := range []string{"", "?v=1"} {
			ask := func(path string) answer { return v.send(httptest.NewRequest(method, site+path+query, nil)) }
			if is := sameAnswer(ask(address), ask("/static/nothing.css")); is != "" {
				t.Errorf("ORG-AC29 on an install %s %s%s is answered otherwise than a file that is not there: %s", method, address, query, is)
			}
		}
	}

	h, box := withMail(t)
	ada, jon := h.as(h.ada, h.acme), h.as(h.jon, h.acme)
	sheet := h.browser().get(address)
	if sheet.status != http.StatusOK || !strings.HasPrefix(sheet.header.Get("Content-Type"), "text/css") {
		t.Errorf("GRD-R10 on the service %s answers %d, as %q", address, sheet.status, sheet.header.Get("Content-Type"))
	}
	pages := map[string]answer{"who is in no organization": jon.lands(jon.get("/admin")), "an invite": h.browser().opens(h.invited(box, ada, "ivy@people.example", "member"))}
	for _, path := range []string{"", "/forms", "/members", "/members/invite", "/organization", "/organizations/new"} {
		pages["/admin"+path] = ada.at(path)
	}
	for what, a := range pages {
		files, versions := loaded(a.body, loadsSheet)
		if want := append(stylesheets(t), ofTheService); !slices.Equal(files, want) {
			t.Errorf("GRD-R10 %s of the service loads %v, want %v", what, files, want)
		}
		if len(slices.Compact(versions)) != 1 {
			t.Errorf("GRD-R10 %s names its sheets in the versions %q", what, versions)
		}
	}
}

// TestTheSheetOfTheServiceIsMadeOfWhatIsThere: its colours, shadows and corners are tokens, and
// a size of its letters is one that the other sheets have.
func TestTheSheetOfTheServiceIsMadeOfWhatIsThere(t *testing.T) { // GRD-R10, T5-AC1
	t.Parallel()
	text, err := fs.ReadFile(staticFS, ofTheService)
	if err != nil {
		t.Fatalf("GRD-R10 the service has no sheet of its own: %v", err)
	}
	own := blankNonCode(string(text))
	sizes := map[string]bool{}
	size := regexp.MustCompile(`font-size:\s*([^;}]+)`)
	for _, file := range stylesheets(t) {
		css, err := fs.ReadFile(staticFS, file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range size.FindAllStringSubmatch(blankNonCode(string(css)), -1) {
			sizes[strings.TrimSpace(m[1])] = true
		}
	}
	for _, m := range size.FindAllStringSubmatch(own, -1) {
		if !sizes[strings.TrimSpace(m[1])] {
			t.Errorf("GRD-R10 it has letters of the size %q, which no other sheet has", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`(?:border-radius|box-shadow|font-family):\s*([^;}]+)`).FindAllStringSubmatch(own, -1) {
		if !regexp.MustCompile(`^(?:(?:var\(--[\w-]+\)|0|none|inherit)\s*)+$`).MatchString(m[1]) {
			t.Errorf("GRD-R10 %q is written anew, want a token", m[0])
		}
	}
	for what, not := range map[string]string{"defines a token": `(?:^|[{;\s])--[\w-]+\s*:`, "has a colour": `#[0-9a-fA-F]{3,8}\b|\b(?:rgba?|hsla?)\(`, "brings in a file": `@import|url\(`} {
		if m := regexp.MustCompile(not).FindString(own); m != "" {
			t.Errorf("GRD-R10 it %s: %q", what, m)
		}
	}
}
