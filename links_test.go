package main

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// docPages are the pages for people who run the app.
var docPages = []string{
	"README.md", "docs/configuration.md", "docs/deployment.md", "docs/development.md", "docs/hosted.md", "docs/index.html", "docs/mcp.md",
	"docs/operations.md", "docs/upgrading.md", "docs/waitlists.md",
	"docs/after-a-submit.md", "docs/freebies.md", "docs/tags.md", "docs/twenty.md",
}

var (
	pageLink    = regexp.MustCompile(`\]\(([^)\s]+)\)|(?:href|src)="([^"]+)"`)
	refLink     = regexp.MustCompile(`(?m)^\[[^\]]+\]: +(\S+)`)
	ownAddress  = regexp.MustCompile(`^https://github\.com/barancezayirli/formward/(?:blob|tree)/main/`)
	namedPlace  = regexp.MustCompile(`\bid="([^"]+)"`)
	markOfTitle = regexp.MustCompile(`[^\p{L}\p{N}\p{M}_ -]`)
	linkInTitle = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
)

// placesOf are the places in a page a link can lead to: its ids, and what GitHub
// makes of its headings.
func placesOf(text string) map[string]bool {
	places := map[string]bool{"": true}
	for _, m := range namedPlace.FindAllStringSubmatch(text, -1) {
		places[m[1]] = true
	}
	for _, line := range strings.Split(fence.ReplaceAllString(text, ""), "\n") {
		if m := heading.FindStringSubmatch(line); m != nil {
			title := linkInTitle.ReplaceAllString(m[2], "$1")
			slug := strings.ReplaceAll(strings.ToLower(markOfTitle.ReplaceAllString(title, "")), " ", "-")
			places[slug] = true
		}
	}
	return places
}

// deadLinks are the links of a page that lead nowhere in the repository. Other
// sites are not asked.
func deadLinks(page, text string, read func(string) (string, bool)) (dead []string) {
	found := append(pageLink.FindAllStringSubmatch(text, -1), refLink.FindAllStringSubmatch(text, -1)...)
	for _, m := range found {
		link := strings.Join(m[1:], "")
		to := path.Dir(page)
		target := link
		if ownAddress.MatchString(link) {
			target, to = ownAddress.ReplaceAllString(link, ""), "."
		} else if regexp.MustCompile(`^(?:[a-z]+:|//)`).MatchString(link) {
			continue
		}
		file, place, _ := strings.Cut(target, "#")
		there, ok := text, true
		if file != "" {
			there, ok = read(path.Join(to, file))
		}
		if !ok || !placesOf(there)[place] {
			dead = append(dead, link)
		}
	}
	return dead
}

// TestLinksBetweenOurPagesLeadSomewhere is GRD-R9.
func TestLinksBetweenOurPagesLeadSomewhere(t *testing.T) {
	t.Parallel()
	read := func(name string) (string, bool) {
		if info, err := os.Stat(name); err != nil || info.IsDir() {
			return "", err == nil
		}
		return contentOf(t, name), true
	}
	files, err := filepath.Glob("docs/*.*")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if ext := path.Ext(file); (ext == ".md" || ext == ".html") && !slices.Contains(docPages, filepath.ToSlash(file)) {
			t.Errorf("%s is a page, and is not in docPages", file)
		}
	}
	for _, page := range append([]string{"CONTRIBUTING.md", "SECURITY.md"}, docPages...) {
		for _, link := range deadLinks(page, contentOf(t, page), read) {
			t.Errorf("GRD-R9 %s links to %s, which is not there", page, link)
		}
	}

	if !strings.Contains(contentOf(t, "README.md"), "](docs/upgrading.md)") {
		t.Error("GRD-R9 README.md does not link to the upgrade guide")
	}
	if !strings.Contains(contentOf(t, "docs/deployment.md"), "](upgrading.md") {
		t.Error("GRD-R9 docs/deployment.md, where the image is, does not link to the upgrade guide")
	}
}

func TestADeadLinkIsSeen(t *testing.T) {
	t.Parallel()
	pages := map[string]string{
		"docs/a.md": "# A page\n\n## It's here, `really`: 1.1.0\n\n```bash\n# not a title\n```\n", "docs/b.html": `<p id="x">`, "LICENSE": "",
	}
	read := func(name string) (string, bool) { text, ok := pages[name]; return text, ok }
	own := "https://github.com/barancezayirli/formward/blob/main/"
	text := "# Me\n[a](a.md) [b](a.md#its-here-really-110) [c](#me) [d](../LICENSE) [e](https://example.com/nothing) [f](b.html#x) [g](" + own + "docs/a.md)\n[h]: a.md\n"
	if dead := deadLinks("docs/me.md", text, read); len(dead) != 0 {
		t.Errorf("these are not dead: %q", dead)
	}
	text = "[a](c.md) [b](a.md#gone) [c](#you) [d](LICENSE) [e](" + own + "a.md) [f](a.md#not-a-title)\n[h]: b.md\n<a href=\"b.html#y\">"
	if dead := deadLinks("docs/me.md", text, read); len(dead) != 8 {
		t.Errorf("found these dead: %q, want all eight", dead)
	}
}
