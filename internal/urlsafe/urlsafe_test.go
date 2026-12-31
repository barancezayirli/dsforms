package urlsafe

import (
	"html"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/leadsto"
)

// The rows here are chosen for the implementations they kill, not for coverage.
// Every one of them corresponds to a way of writing this check that looks right
// and is wrong — a bare url.IsAbs, a HasPrefix("/"), a case-sensitive host
// compare, raw u.Host equality, a HasSuffix domain match, or trusting userinfo.
// A redirect validator that passes only the obvious cases is the kind that gets
// bypassed the week after it ships.

func TestRelativePath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"the built-in success page", "/success", true},
		{"a path with query and fragment", "/thanks?ref=a#top", true},
		{"root", "/", true},

		// url.Parse("//evil.example.net") yields Host=evil.example.net with an
		// empty scheme, so a check that only asks "is it absolute?" says no and
		// lets the browser go to another origin. This is the single most common
		// open-redirect bypass.
		{"protocol-relative is not a path", "//evil.example.net", false},
		{"protocol-relative with a path", "//evil.example.net/x", false},

		// Three or more slashes are what the explicit "//" prefix guard is for:
		// url.Parse reads these as a path with an empty Host, so the Host check
		// alone lets them through. Without the guard, RelativePath("///evil")
		// returns true.
		{"three slashes", "///evil.example.net", false},
		{"four slashes", "////evil.example.net", false},

		// Percent-encoded backslashes: no literal "\\" in the string, but
		// url.Parse decodes them and net/http emits "/\\evil.example.net".
		{"encoded backslashes", "/%5c%5cevil.example.net", false},
		{"backslash produced by path.Clean", `/../\evil.example.net`, false},

		// Browsers normalise backslashes to slashes in the authority position;
		// Go does not. HasPrefix(raw, "/") accepts these.
		{"backslash after the slash", `/\evil.example.net`, false},
		{"double backslash", `\\evil.example.net`, false},

		{"absolute is not a path", "https://example.com/x", false},
		{"scheme-only", "javascript:alert(1)", false},
		{"bare word", "thanks", false},
		{"empty", "", false},
		{"whitespace is not a path", "  /thanks", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := RelativePath(tc.in); got != tc.want {
				t.Errorf("RelativePath(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSameOrigin(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		raw, anchor string
		want        bool
	}{
		{"identical origins", "https://example.com/a", "https://example.com/thanks", true},
		{"different paths on one origin", "https://example.com/deep/page?q=1", "https://example.com/", true},

		// url.Parse lowercases the scheme but NOT the host, so a case-sensitive
		// comparison rejects a legitimate redirect.
		{"host case is not significant", "https://EXAMPLE.COM/a", "https://example.com/t", true},
		{"scheme case is not significant", "HTTPS://example.com/a", "https://example.com/t", true},

		// Raw u.Host equality treats these as different origins; they are not.
		{"default https port is implicit", "https://example.com:443/a", "https://example.com/t", true},
		{"default http port is implicit", "http://example.com:80/a", "http://example.com/t", true},

		// HasSuffix(host, "example.com") matches this. It is a different domain.
		{"suffix is not a match", "https://example.com.evil.net/a", "https://example.com/t", false},
		{"subdomain is a different origin", "https://sub.example.com/a", "https://example.com/t", false},

		// Everything before the @ is userinfo. A hand-rolled host extractor that
		// splits on "/" or takes the text after "://" reads example.com here.
		{"userinfo cannot impersonate the host", "https://example.com@evil.net/", "https://example.com/t", false},

		// The row that actually exercises the userinfo check. The three others
		// pick a host that already differs from the anchor, so they pass whether
		// or not userinfo is refused — they test Go's parser, not this code.
		{"userinfo on the vouched-for host", "https://user@example.com/thanks", "https://example.com/t", false},

		{"scheme must match", "http://example.com/a", "https://example.com/t", false},
		{"explicit non-default port differs", "https://example.com:8443/a", "https://example.com/t", false},

		// An anchor that is not an absolute http(s) URL can never match. This is
		// what makes an empty BASE_URL or an unconfigured form safe without a
		// special case at the call site.
		{"empty anchor matches nothing", "https://example.com/a", "", false},
		{"empty candidate matches nothing", "", "https://example.com/t", false},
		{"relative anchor matches nothing", "https://example.com/a", "/thanks", false},
		{"non-http anchor matches nothing", "javascript:x", "javascript:x", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := SameOrigin(tc.raw, tc.anchor); got != tc.want {
				t.Errorf("SameOrigin(%q, %q) = %v, want %v", tc.raw, tc.anchor, got, tc.want)
			}
		})
	}
}

func TestRedirect(t *testing.T) {
	t.Parallel()

	const (
		configured = "https://customer.example/thanks"
		base       = "https://forms.example.com"
	)

	cases := []struct {
		name                        string
		requested, configured, base string
		wantTarget                  string
		wantRefused                 bool
	}{
		// Nothing requested: the operator's own setting, then the built-in page.
		{"no request falls back to the configured redirect", "", configured, base, configured, false},
		{"no request and nothing configured", "", "", base, "/success", false},
		{"no request, nothing configured, no base", "", "", "", "/success", false},

		// Allowed.
		{"a path on this instance", "/thanks", configured, base, "/thanks", false},
		{"a path with nothing configured", "/thanks", "", "", "/thanks", false},
		{"same origin as the configured redirect", "https://customer.example/other", configured, base, "https://customer.example/other", false},
		{"same origin as BASE_URL", "https://forms.example.com/x", "", base, "https://forms.example.com/x", false},

		// Refused: falls back, never errors.
		{"another origin entirely", "https://evil.example.net/phish", configured, base, configured, true},
		{"another origin with nothing configured", "https://evil.example.net/phish", "", base, "/success", true},
		{"protocol-relative", "//evil.example.net", configured, base, configured, true},
		{"javascript scheme", "javascript:alert(1)", configured, base, configured, true},
		{"data scheme", "data:text/html,<script>1</script>", configured, base, configured, true},
		{"userinfo trick", "https://customer.example@evil.net/", configured, base, configured, true},
		{"suffix trick", "https://customer.example.evil.net/", configured, base, configured, true},

		// With no anchors at all, only paths are possible.
		{"absolute refused when nothing is configured", "https://customer.example/x", "", "", "/success", true},

		// A hostile value already in the database. ConfiguredRedirect runs on
		// write and nothing backfilled existing rows, so the fallback is checked
		// too — refusing one hostile destination and returning another is not a
		// fix.
		{"legacy protocol-relative fallback", "https://evil.example.net/x", "//evil2.example.net", "", "/success", true},
		{"legacy javascript fallback", "", "javascript:alert(1)", "", "/success", false},
		{"legacy fallback with two ports, which Go read until 1.25", "", "http://customer.example:80:80/thanks", "", "/success", false},
		{"legacy backslash fallback", "https://evil.example.net/x", `/\evil.example.net`, "", "/success", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			target, refused := Redirect(tc.requested, tc.configured, tc.base)
			if target != tc.wantTarget || refused != tc.wantRefused {
				t.Errorf("Redirect(%q, %q, %q) = (%q, %v), want (%q, %v)",
					tc.requested, tc.configured, tc.base,
					target, refused, tc.wantTarget, tc.wantRefused)
			}
		})
	}
}

// TestRedirectNeverReturnsTheRequestedValueWhenRefused is the property behind
// the table, stated once so a future row cannot quietly weaken it.
func TestRedirectNeverReturnsTheRequestedValueWhenRefused(t *testing.T) {
	t.Parallel()

	hostile := []string{
		"https://evil.example.net/phish",
		"//evil.example.net",
		`/\evil.example.net`,
		"javascript:alert(1)",
		"data:text/html,x",
		"https://customer.example@evil.net/",
		"https://customer.example.evil.net/",
		"ftp://evil.example.net/",
	}
	for _, in := range hostile {
		for _, anchors := range [][2]string{
			{"https://customer.example/thanks", "https://forms.example.com"},
			{"", ""},
		} {
			target, refused := Redirect(in, anchors[0], anchors[1])
			if !refused {
				t.Errorf("Redirect(%q, %q, %q) accepted a hostile value", in, anchors[0], anchors[1])
			}
			if target == in {
				t.Errorf("Redirect(%q, …) returned the requested value despite refusing it", in)
			}
		}
	}
}

func TestHTTPScheme(t *testing.T) {
	t.Parallel()

	// Characterises the webhook rule this absorbed, so the extraction can be
	// shown to change nothing.
	cases := []struct {
		in   string
		want bool
	}{
		{"http://hooks.example/x", true},
		{"https://hooks.example/x", true},
		{"HTTPS://hooks.example/x", true},
		{"ftp://hooks.example/x", false},
		{"javascript:alert(1)", false},
		{"hooks.example/x", false},
		{"", false},
		{"://nonsense", false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			if got := HTTPScheme(tc.in); got != tc.want {
				t.Errorf("HTTPScheme(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestConfiguredRedirect(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"empty is allowed — the field is optional", "", true},
		{"a path", "/thanks", true},
		{"an absolute url", "https://customer.example/thanks", true},
		{"http is allowed", "http://customer.example/thanks", true},

		{"a typo'd scheme", "htp://customer.example/thanks", false},
		{"a bare domain", "customer.example/thanks", false},
		{"javascript", "javascript:alert(1)", false},
		{"absolute with no host", "https:///thanks", false},
		{"protocol-relative", "//customer.example/thanks", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ConfiguredRedirect(tc.in); got != tc.want {
				t.Errorf("ConfiguredRedirect(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestOrigin covers what goes in the log line. Paths and queries are excluded on
// purpose: a redirect can carry personal data, and this repo does not log
// submission-adjacent values.
func TestOrigin(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{"https://a.example/x?q=secret#f", "https://a.example"},
		{"https://a.example:8443/x", "https://a.example:8443"},
		{"http://a.example/", "http://a.example"},
		{"javascript:alert(1)", "javascript:"},
		// The protocol-relative bypass: no scheme, but the host is where the
		// browser would have gone, and it is the thing worth logging.
		{"//evil.example.net/x", "//evil.example.net"},
		{"//EVIL.example.net", "//evil.example.net"},
		{"/thanks", "(no origin)"},
		// Go reads the backslash form as a path, so there is no host to name.
		{`/\evil.example.net`, "(no origin)"},
		{"", "(no origin)"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			if got := Origin(tc.in); got != tc.want {
				t.Errorf("Origin(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestOriginNeverLeaksThePath is the property the table above samples.
func TestOriginNeverLeaksThePath(t *testing.T) {
	t.Parallel()

	const secret = "tracking-token-9f83a"
	for _, in := range []string{
		"https://a.example/" + secret,
		"https://a.example/x?token=" + secret,
		"https://a.example/x#" + secret,
	} {
		if got := Origin(in); got != "https://a.example" {
			t.Errorf("Origin(%q) = %q, want just the origin", in, got)
		}
	}
}

// TestAnAddressIsJudgedAsItIsSent holds each rule to the Location header that net/http
// makes of an address, and to where a browser goes with it: never to the text alone, and
// never to an idea of this package of what will be sent.
func TestAnAddressIsJudgedAsItIsSent(t *testing.T) { // ORG-AC10
	t.Parallel()
	const configured, base = "https://customer.example/thanks", "https://" + leadsto.Host
	for _, to := range slices.Concat(leadsto.Elsewhere, leadsto.Unplain) {
		if RelativePath(to) {
			t.Errorf("ORG-AC10 RelativePath takes %q, which is sent as %q", to, leadsto.Header(to))
		}
		if Within(to, leadsto.Dir) {
			t.Errorf("ORG-AC10 Within takes %q, which is sent as %q", to, leadsto.Header(to))
		}
		if to == "https://evil.example/" {
			continue // an owner may have a page on any site
		}
		if target, refused := Redirect(to, configured, base); !refused || target != configured {
			t.Errorf("ORG-AC10 Redirect(%q) = %q, %v, want the page of the form", to, target, refused)
		}
		if ConfiguredRedirect(to) {
			t.Errorf("ORG-AC10 ConfiguredRedirect takes %q", to)
		}
		if target, _ := Redirect("", to, base); target != DefaultRedirect {
			t.Errorf("ORG-AC10 a form that has %q leads to %q, want %q", to, target, DefaultRedirect)
		}
	}
	for _, to := range leadsto.Outside {
		if Within(to, leadsto.Dir) || Within(to, "/oauth/authorize") {
			t.Errorf("ORG-AC10 Within takes %q, which is sent as %q", to, leadsto.Header(to))
		}
	}
	for _, to := range slices.Concat(leadsto.Onsite, leadsto.Inside) {
		if !RelativePath(to) {
			t.Errorf("ORG-AC10 RelativePath refuses %q", to)
		}
	}
	for _, to := range leadsto.Inside {
		if !Within(to, leadsto.Dir) {
			t.Errorf("ORG-AC10 Within refuses %q", to)
		}
	}
}

func FuzzAnAddressIsJudgedAsItIsSent(f *testing.F) { // ORG-AC10
	for _, to := range slices.Concat(leadsto.Elsewhere, leadsto.Unplain, leadsto.Outside, leadsto.Onsite, leadsto.Inside, []string{
		"/a/b/c", "/a/../b", "/./thanks", "/..", "/../..", "/..//evil.example.net", "/a/../../b", `/../\\evil.example.net`,
		"/%2f%2fevil.example.net", "/⁄⁄evil",
	}) {
		f.Add(to)
	}
	f.Fuzz(func(t *testing.T, to string) {
		host, path := leadsto.Place(leadsto.Header(to))
		if RelativePath(to) && host != leadsto.Host {
			t.Errorf("ORG-AC10 RelativePath takes %q, which leads to %q", to, host)
		}
		for _, dir := range []string{leadsto.Dir, "/oauth/authorize"} {
			if Within(to, dir) && !leadsto.Within(to, dir) {
				t.Errorf("ORG-AC10 Within takes %q for %s, and it leads to %q%s", to, dir, host, path)
			}
		}
	})
}

// TestPathCleanStillMovesBackslashesForward characterises the standard-library
// behaviour the guard above depends on, per AGENTS.md §7: pin what you depend on,
// not only what you wrote. If a future Go release stops doing this, the reason
// for the backslash rule disappears and someone should be told why it is there.
func TestPathCleanStillMovesBackslashesForward(t *testing.T) {
	t.Parallel()

	if got := path.Clean(`/../\evil.example.net`); got != `/\evil.example.net` {
		t.Errorf("path.Clean(`/../\\evil.example.net`) = %q, want `/\\evil.example.net`.\n"+
			"RelativePath refuses backslashes because path.Clean could promote one to "+
			"the front. If that is no longer true, revisit the rule rather than "+
			"assuming it is still load-bearing.", got)
	}
}

// TestTheRootOfAnOrganizationIsMadeOfItsIDAlone is ORG-AC10: whatever stands in place of
// an id is no root, so that it reaches no link.
func TestTheRootOfAnOrganizationIsMadeOfItsIDAlone(t *testing.T) { // ORG-AC10
	t.Parallel()
	for id, want := range map[string]string{
		"acme":                                 "/o/acme",
		"acme-2":                               "/o/acme-2",
		"a_B9":                                 "/o/a_B9",
		"0f8fad5b-d9cb-469f-a165-70867728950e": "/o/0f8fad5b-d9cb-469f-a165-70867728950e",
		strings.Repeat("a", 64):                "/o/" + strings.Repeat("a", 64),

		"": "", ".": "", "..": "", "a.b": "", "/": "", "a/b": "", "/acme": "", "acme/": "", "../acme": "", "acme/../b": "",
		"/evil.example": "", "//evil.example": "", `a\b`: "", `\evil.example`: "", "%2e%2e": "", "a%2fb": "",
		"<script>alert(1)</script>": "", `"onclick="alert(1)`: "", "'": "", "a b": "", " acme": "", "acme ": "", "acme\n": "", "\nacme": "", "a\x00b": "",
		"a?b": "", "a#b": "", "a&b": "", "a;b": "", "a:b": "", "a@b": "", "{{.ID}}": "", "caf\u00e9": "", "\u0430cme": "", "a\u202eb": "", "\xff": "",
		strings.Repeat("a", 65): "",
	} {
		if got, ok := Root(id); got != want || ok != (want != "") {
			t.Errorf("ORG-AC10 Root(%q) = %q, %v, want %q, %v", id, got, ok, want, want != "")
		}
	}
}

// FuzzTheRootOfAnOrganization: whatever the id, a root is two plain parts of an address,
// which a browser, a page and a cookie take as they are, or there is none.
func FuzzTheRootOfAnOrganization(f *testing.F) { // ORG-AC10
	for _, id := range []string{"acme", "..", "a/b", "<b>", "%2e", "a\n", "\xff"} {
		f.Add(id)
	}
	f.Fuzz(func(t *testing.T, id string) {
		root, ok := Root(id)
		if !ok {
			if root != "" {
				t.Errorf("ORG-AC10 Root(%q) is none, and %q", id, root)
			}
			return
		}
		to := root + "/admin"
		u, err := url.Parse(to)
		if err != nil || u.Path != to || u.EscapedPath() != to || path.Clean(to) != to || !RelativePath(to) ||
			html.EscapeString(to) != to || root != "/o/"+id || strings.Count(root, "/") != 2 {
			t.Errorf("ORG-AC10 Root(%q) = %q, which is not one plain part of an address", id, root)
		}
	})
}

// TestWithin: where signing in may lead to in an organization.
func TestWithin(t *testing.T) { // ORG-AC10
	t.Parallel()
	const dir = "/o/acme/admin"
	for raw, want := range map[string]bool{
		dir: true, dir + "/": true, dir + "/forms/f1?page=2#x": true, dir + "?next=/o/b": true,
		"": false, "/admin": false, "/o/acme": false, "/o/acme/adminx": false, "/o/acme-2/admin": false,
		dir + "/../../acme-2/admin": false, dir + "/%2e%2e/%2E%2E/acme-2/admin": false, dir + "/..%2f..%2facme-2": false,
		dir + "/./forms": false, dir + "//forms": false, "//evil.example" + dir: false, "https://evil.example" + dir: false,
		"javascript:alert(1)//o/acme/admin": false, dir + "/\t../x": false,
	} {
		if got := Within(raw, dir); got != want {
			t.Errorf("ORG-AC10 Within(%q, %q) = %v, want %v", raw, dir, got, want)
		}
	}
}
