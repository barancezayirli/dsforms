package website

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/legal"
)

// What the website shows is asked of the running program, through the front door (hosted_website_test.go in the root). Here
// is what does not need one: the list of its pages, and that it works with nothing but what it is given.

// legalPages are texts of nobody's, at the addresses of ours.
var legalPages = []legal.Page{{Path: "/terms", Title: "Terms", HTML: "<p>one</p>"}, {Path: "/privacy", Title: "Privacy", HTML: "<p>two</p>"},
	{Path: "/acceptable-use", Title: "Acceptable use", HTML: "<p>three</p>"}, {Path: "/data", Title: "Who is responsible for the data", HTML: "<p>four</p>"}}

// site is a website with the real templates and nothing else: no database is there to be asked.
func site(t *testing.T, base string) http.Handler {
	t.Helper()
	all := map[string]*template.Template{}
	for _, page := range Pages {
		files := []string{"../../templates/" + page.File}
		for _, partial := range handler.TemplatePartials {
			files = append(files, "../../templates/"+partial)
		}
		all[page.File] = template.Must(template.New(page.File).Funcs(handler.TemplateFuncs()).ParseFiles(files...))
	}
	s, r := Site{Templates: all, AssetVer: "v", BaseURL: base, Legal: legalPages}, chi.NewRouter()
	r.Get("/", s.Home) // the front door's, for whoever is not signed in
	s.Routes(r)
	return r
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func TestEveryPageOfTheListIsAPageWithoutTheMenu(t *testing.T) { // LCH-R1
	t.Parallel()
	seen := map[string]bool{}
	for _, page := range Pages {
		if !slices.Contains(handler.Pages, handler.Page{File: page.File, Bare: true}) {
			t.Errorf("LCH-R1 %s is not among handler.Pages as one without the menu", page.File)
		}
		// One template shows each of the legal texts.
		if seen[page.Path] || seen[page.File] && !slices.ContainsFunc(legalPages, func(one legal.Page) bool { return one.Path == page.Path }) {
			t.Errorf("LCH-R1 %s or %s is on the list twice", page.Path, page.File)
		}
		seen[page.Path], seen[page.File] = true, true
		if !strings.HasPrefix(page.Path, "/") || page.Path != strings.ToLower(page.Path) || page.Path != "/" && strings.HasSuffix(page.Path, "/") || strings.ContainsAny(page.Path, "{}*?#") {
			t.Errorf("LCH-R1 the address %q is not a plain one in small letters", page.Path)
		}
	}
	if len(Pages) == 0 || Pages[0].Path != "/" {
		t.Error("LCH-R1 the list does not begin with the home page")
	}
}

func TestItAnswersEveryPageOfTheListWithNothingButWhatItIsGiven(t *testing.T) { // LCH-R1, E3
	t.Parallel()
	h := site(t, "https://forms.example.com")
	for _, page := range Pages {
		if w := get(h, page.Path); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "</html>") {
			t.Errorf("LCH-R1 %s answers %d: %.200q", page.Path, w.Code, w.Body)
		}
	}
}

// TestManyWhoLookAtOnceSeeTheSame: a page is the same for everybody, so nobody's visit may show in another's.
func TestManyWhoLookAtOnceSeeTheSame(t *testing.T) { // LCH-R1
	t.Parallel()
	h := site(t, "https://forms.example.com")
	paths := []string{"/robots.txt", "/sitemap.xml"}
	for _, page := range Pages {
		paths = append(paths, page.Path)
	}
	want := map[string]string{}
	for _, path := range paths {
		want[path] = get(h, path).Body.String()
		if want[path] == "" {
			t.Errorf("LCH-R1 %s answers nothing", path)
		}
	}
	var all sync.WaitGroup
	for n := range 40 {
		all.Go(func() {
			path := paths[n%len(paths)]
			if got := get(h, path).Body.String(); got != want[path] {
				t.Errorf("LCH-R1 %s is another one when several look at once: %.200q", path, got)
			}
		})
	}
	all.Wait()
}

// TestAnAddressOfTheServiceThatEndsWithASlashIsNoOther: BASE_URL may be written either way, as everywhere else.
func TestAnAddressOfTheServiceThatEndsWithASlashIsNoOther(t *testing.T) { // LCH-R1
	t.Parallel()
	with, without := site(t, "https://forms.example.com/"), site(t, "https://forms.example.com")
	paths := []string{"/robots.txt", "/sitemap.xml"}
	for _, page := range Pages {
		paths = append(paths, page.Path)
	}
	for _, path := range paths {
		a, b := get(with, path).Body.String(), get(without, path).Body.String()
		if !strings.Contains(b, "https://forms.example.com/") {
			t.Errorf("LCH-R1 %s has no whole address of the service in it", path)
		}
		if a != b {
			t.Errorf("LCH-R1 %s differs when BASE_URL ends with a slash", path)
		}
	}
}
