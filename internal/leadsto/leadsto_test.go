package leadsto

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAPlaceIsWhereABrowserGoes holds the reader to what `new URL(header, site)` of Node
// 26 answers, which follows the URL standard.
func TestAPlaceIsWhereABrowserGoes(t *testing.T) { // ORG-AC10
	t.Parallel()
	for header, want := range map[string]string{
		"https://evil.example/":        "evil.example /",
		"https:evil.example":           "example.com /o/acme/admin/evil.example",
		"HTTPS:\\\\evil.example":       "evil.example /",
		"javascript:alert(1)":          "javascript: alert(1)",
		"//evil.example":               "evil.example /",
		"//evil.example/o/acme/admin":  "evil.example /o/acme/admin",
		"/\\evil.example":              "evil.example /",
		"/\\/evil.example":             "evil.example /",
		"/\\evil.example/o/acme/admin": "evil.example /o/acme/admin",
		"/\\evil.example?x=1":          "evil.example /",
		"/\\evil.example?x#y":          "evil.example /",
		"/\t/evil.example":             "evil.example /",
		"/\r/evil.example":             "evil.example /",
		"/\n/evil.example":             "evil.example /",
		"/\t\\evil.example":            "evil.example /",
		"/":                            "example.com /",
		"/admin":                       "example.com /admin",
		"/admin/forms":                 "example.com /admin/forms",
		"/o/acme":                      "example.com /o/acme",
		"/o/acme/":                     "example.com /o/acme/",
		"/o/acme/adminx":               "example.com /o/acme/adminx",
		"/o/acmee/admin":               "example.com /o/acmee/admin",
		"/o/acme-2/admin":              "example.com /o/acme-2/admin",
		"/o/acme/static":               "example.com /o/acme/static",
		"/o/acme/admin/%2e%2e/%2E%2E/acme-2/admin":    "example.com /o/acme-2/admin",
		"/o/acme/admin/.%2e/%2E./acme-2/admin":        "example.com /o/acme-2/admin",
		"/o/acme/x":                                   "example.com /o/acme/x",
		"/b/admin":                                    "example.com /b/admin",
		"/o/acme-2/admin?x=1":                         "example.com /o/acme-2/admin",
		"/acme-2/admin":                               "example.com /acme-2/admin",
		"/o/acme/%2e%2e/acme-2/admin":                 "example.com /o/acme-2/admin",
		"/o/acme/.%2E/acme-2/admin":                   "example.com /o/acme-2/admin",
		"/o/acme/.\t./acme-2/admin":                   "example.com /o/acme-2/admin",
		"/o/acme/.\r\n./acme-2/admin":                 "example.com /o/acme-2/admin",
		"/o/acme/admin/%2e%2e/%2E./acme-2/admin":      "example.com /o/acme-2/admin",
		"/o/acme/admin/.\t./.\n./acme-2/admin":        "example.com /o/acme-2/admin",
		"/oauth/authorize/%2e%2e/.%2e/o/acme-2/admin": "example.com /o/acme-2/admin",
		"/oauth/%2e%2e/o/acme-2/admin":                "example.com /o/acme-2/admin",
		"/success":                                    "example.com /success",
		"/thanks/":                                    "example.com /thanks/",
		"/thanks#done":                                "example.com /thanks",
		"/thanks?ref=a#top":                           "example.com /thanks",
		"/thanks?x=a\\b":                              "example.com /thanks",
		"/thanks":                                     "example.com /thanks",
		"/thanks?x=a%0Ab":                             "example.com /thanks",
		"/thanks?to=//elsewhere.example/..":           "example.com /thanks",
		"/danke%20sch%c3%b6n":                         "example.com /danke%20sch%c3%b6n",
		"/#contact":                                   "example.com /",
		"/o/acme/admin":                               "example.com /o/acme/admin",
		"/o/acme/admin/":                              "example.com /o/acme/admin/",
		"/o/acme/admin?range=90":                      "example.com /o/acme/admin",
		"/o/acme/admin/forms/f1?page=2#x":             "example.com /o/acme/admin/forms/f1",
		"/o/acme/admin#messages":                      "example.com /o/acme/admin",
		"/o/acme/admin/forms/a%20b":                   "example.com /o/acme/admin/forms/a%20b",
		"/o/acme/admin?next=/o/b":                     "example.com /o/acme/admin",
		"/o/acme/admin?x=a\\b":                        "example.com /o/acme/admin",
		"/o/acme/admin?a=1#/../../../b":               "example.com /o/acme/admin",
	} {
		if host, path := Place(header); host+" "+path != want {
			t.Errorf("ORG-AC10 a browser sent to %q goes to %q, want %q", header, host+" "+path, want)
		}
	}
}

// TestEachListHoldsWhatItSays: a row that led where its list does not say would test
// nothing.
func TestEachListHoldsWhatItSays(t *testing.T) { // ORG-AC10
	t.Parallel()
	for name, list := range map[string]struct {
		rows []string
		is   func(to, host string) bool
	}{
		"Elsewhere": {Elsewhere, func(_, host string) bool { return host != Host }},
		"Outside":   {Outside, func(to, host string) bool { return host == Host && !Within(to, Dir) && !Within(to, "/oauth/authorize") }},
		"Onsite":    {Onsite, func(_, host string) bool { return host == Host }},
		"Inside":    {Inside, func(to, _ string) bool { return Within(to, Dir) }},
	} {
		if len(list.rows) == 0 {
			t.Errorf("%s is empty", name)
		}
		for _, to := range list.rows {
			if host, path := Place(Header(to)); !list.is(to, host) {
				t.Errorf("ORG-AC10 %s has %q, which leads to %s%s", name, to, host, path)
			}
		}
	}
}

// TestAServerSendsTheHeaderThatIsRead: what a running server sends of an address, whose
// line ends can't stand in a header, leads where Header says.
func TestAServerSendsTheHeaderThatIsRead(t *testing.T) { // ORG-AC10
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.Header.Get("To"), http.StatusFound)
	}))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, to := range append(append([]string{}, Onsite...), Inside...) {
		req, err := http.NewRequest("GET", srv.URL+Dir+"/login", strings.NewReader(""))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("To", to)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Location"); got != Header(to) {
			t.Errorf("ORG-AC10 a server sends %q for %q, and Header says %q", got, to, Header(to))
		}
	}
}
