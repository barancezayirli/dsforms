package main

import (
	"regexp"
	"strings"
	"testing"
)

// TestTheDarkTokensAreOne: the dark colours stand twice in app.css, once for whoever's system is
// dark and once for a ready-made form that its owner set to dark, and the two say the same.
func TestTheDarkTokensAreOne(t *testing.T) { // ACT-R14
	t.Parallel()
	css, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	said := func(selector string) string {
		m := regexp.MustCompile(regexp.QuoteMeta(selector) + ` \{([^}]*)\}`).FindSubmatch(css)
		if m == nil {
			t.Fatalf("app.css has no rule %s", selector)
		}
		return strings.Join(strings.Fields(string(m[1])), " ")
	}
	system, chosen := said(`:root:not([data-look="light"])`), said(`:root[data-look="dark"]`)
	if system != chosen {
		t.Errorf("a form that is set to dark has other colours than a dark system:\n%s\n%s", chosen, system)
	}
}
