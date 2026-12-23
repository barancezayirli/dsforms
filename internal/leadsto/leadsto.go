// Package leadsto says where a browser goes that a server sends on, and has the
// addresses that every place that sends one on is held to.
//
// It exists only for tests, like internal/astcheck. Header asks net/http itself, and
// Place reads what it answered by the rules of the URL standard, so that a test judges an
// address by where it leads and not by the code it tests.
package leadsto

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
)

// Host is the site, and Dir what one organization has of it.
const (
	Host = "example.com"
	Dir  = "/o/acme/admin"
)

// Header is what net/http puts in the Location header to send a browser to an address.
func Header(to string) string {
	w := httptest.NewRecorder()
	http.Redirect(w, httptest.NewRequest("POST", "https://"+Host+Dir+"/login", nil), to, http.StatusFound)
	return w.Header().Get("Location")
}

var scheme = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):`)

// Place is where a browser on the site goes with a Location header that begins with "/"
// or a scheme. For a scheme other than http and https, host is that scheme.
func Place(location string) (host, path string) {
	s := strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(location)
	s = strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
	host = Host
	named := scheme.FindString(s)
	if named != "" && !strings.EqualFold(named, "http:") && !strings.EqualFold(named, "https:") {
		return named, s[len(named):]
	}
	s, _, _ = strings.Cut(s[len(named):], "#")
	s, _, _ = strings.Cut(s, "?")
	s = strings.ReplaceAll(s, `\`, "/")
	if named != "" && !strings.HasPrefix(s, "/") {
		s = Dir + "/" + s // the scheme alone: from the page the browser is on
	} else if named != "" || strings.HasPrefix(s, "//") {
		host, s, _ = strings.Cut(strings.TrimLeft(s, "/"), "/")
		host = strings.ToLower(host[strings.LastIndex(host, "@")+1:])
	}
	parts := strings.Split(strings.TrimPrefix(s, "/"), "/")
	var at []string
	for i, part := range parts {
		last := i == len(parts)-1
		switch strings.ReplaceAll(strings.ToLower(part), "%2e", ".") {
		case "..":
			at = at[:max(0, len(at)-1)]
		case ".":
		default:
			at = append(at, part)
			continue
		}
		if last {
			at = append(at, "")
		}
	}
	return host, "/" + strings.Join(at, "/")
}

// Within says whether a browser that is sent to an address stays on the site, at dir or
// below it.
func Within(to, dir string) bool {
	host, path := Place(Header(to))
	return host == Host && (path == dir || strings.HasPrefix(path, dir+"/"))
}

// Elsewhere are addresses that lead to another site.
var Elsewhere = []string{
	"https://evil.example/", `HTTPS:\\evil.example`, "javascript:alert(1)",
	"//evil.example", "//evil.example" + Dir,
	`/\evil.example`, `/\/evil.example`, `/\evil.example` + Dir,
	`/../\evil.example`, `/./\evil.example`, `/a/../\evil.example`, `/../\evil.example?x=1`,
	`/#/../\evil.example`, `/a#/../../\evil.example`, `/a#b/../../\evil.example?x#y`, Dir + `#/../../../\evil.example`,
	"/\t/evil.example", "/\r/evil.example", "/\n/evil.example",
	"/#/../\t/evil.example", "/#/../\r/evil.example", "/#/../\n/evil.example", "/#/../\t\\evil.example",
	Dir + "#/../../../\t/evil.example",
}

// Unplain are addresses that no page of ours has, wherever they lead: with a control
// character, a backslash before the "?", two slashes in front or none.
var Unplain = []string{
	`/a\b`, "/a%5cb", "/a%5Cb?x=1", "/%5cevil.example", "/%5c%5cevil.example", "/x#/../%5cevil.example",
	"/a\tb", "/a\x00b", "/a?x=\n", "/thanks#a\tb", "/thanks#a\rb", "/thanks#a\nb", "/thanks#\x00", "/thanks#\x1f", "/thanks#\x7f",
	Dir + `/a\b`, Dir + "#\t", `\/evil.example`, `\\evil.example`, " //evil.example", "\t//evil.example", "///evil.example", "////evil.example", "https:evil.example", "thanks",
}

// Outside are addresses of the site that lead out of Dir, and to no page an app is sent to
// for access.
var Outside = []string{
	"/", "/admin", "/admin/forms", "/o/acme", "/o/acme/", Dir + "x", "/o/acmee/admin", "/o/acme-2/admin", "/o/acme/static",
	Dir + "/../../acme-2/admin", Dir + "/%2e%2e/%2E%2E/acme-2/admin", Dir + "/.%2e/%2E./acme-2/admin", Dir + "/..",
	Dir + "#/..", Dir + "#/../", Dir + "#/../x", Dir + "#/../../acme-2/admin", Dir + "#/../../../b/admin", Dir + "#/../../acme-2/admin?x=1",
	Dir + "/forms#/../../../acme-2/admin", Dir + "#a/b/../../../../acme-2/admin",
	Dir + "#/../%2e%2e/acme-2/admin", Dir + "#/../.%2E/acme-2/admin", Dir + "#/../.\t./acme-2/admin", Dir + "#/../.\r\n./acme-2/admin",
	Dir + "/forms#/../%2e%2e/%2E./acme-2/admin", Dir + "/forms#/../.\t./.\n./acme-2/admin", "/oauth/authorize/x#/../%2e%2e/.%2e/o/acme-2/admin",
	"/oauth/%2e%2e/o/acme-2/admin", "/oauth/authorize/../../o/acme-2/admin",
	"/oauth/authorize#/../../o/acme-2/admin", "/oauth/authorize#/../%2e%2e/o/acme-2/admin",
}

// Onsite are plain addresses of the site.
var Onsite = []string{
	"/", "/success", "/thanks/", "/thanks#done", "/thanks?ref=a#top", `/thanks?x=a\b`, "/a/../thanks", "/thanks?x=a%0Ab",
	"/thanks?to=//elsewhere.example/..", "/danke%20schön", "/#contact",
}

// Inside are plain addresses in Dir.
var Inside = []string{
	Dir, Dir + "/", Dir + "?range=90", Dir + "/forms/f1?page=2#x", Dir + "#messages", Dir + "/forms/a%20b",
	Dir + "?next=/o/b", Dir + `?x=a\b`, Dir + "?a=1#/../../../b",
}
