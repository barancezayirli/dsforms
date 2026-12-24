package hosted

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/flash"
)

// TestANoticeLooksAsWhatItSaysOnEveryPageAfterAnAction: whoever is in an organization finds it
// on one of its pages, and whoever is in none any more on the one that names their first.
func TestANoticeLooksAsWhatItSaysOnEveryPageAfterAnAction(t *testing.T) { // ORG-AC11, ORG-AC8
	t.Parallel()
	const words = "Words of a notice."
	aNotice := regexp.MustCompile(`(?s)<div class="notice notice-(\w+)"[^>]*\brole="(\w+)"[^>]*>\s*<svg[^>]*><use href="#ph-([\w-]+)"/></svg>\s*<span[^>]*>([^<]*)`)
	o := newTeam(t)
	for page, root := range map[string]string{
		"/first": "", o.at("/organization"): "/o/" + o.id, o.at("/members"): "/o/" + o.id, o.at("/members/invite"): "/o/" + o.id, o.at("/organizations/new"): "/o/" + o.id,
	} {
		for kind, want := range map[string]string{
			"error": "error alert warning", "success": "info status check-circle", "refused": "info status warning",
		} {
			w := httptest.NewRecorder()
			flash.Set(w, o.a.SecretKey, root, kind, words)
			for _, c := range w.Result().Cookies() {
				o.jar[c.Name] = c.Value
			}
			_, body := o.ask("GET", page, nil)
			var shown []string
			for _, one := range aNotice.FindAllStringSubmatch(body, -1) {
				if strings.TrimSpace(one[4]) == words {
					shown = append(shown, strings.Join(one[1:4], " "))
				}
			}
			if len(shown) != 1 || shown[0] != want {
				t.Errorf("a notice of the kind %q is shown on %s as %q, want %q", kind, page, shown, want)
			}
			if _, body := o.ask("GET", page, nil); strings.Contains(body, words) {
				t.Errorf("the notice of %s is shown a second time", page)
			}
		}
	}
}
