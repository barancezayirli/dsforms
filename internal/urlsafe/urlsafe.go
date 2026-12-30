// Package urlsafe decides which URLs this service is willing to hand to a
// browser or call out to.
//
// It exists because `_redirect` was an open redirect. A form submission could
// name any destination and the handler returned it verbatim in a Location
// header, so a page anywhere could bounce a visitor off this instance's domain
// to a phishing page — with the trust of the domain they had just submitted to.
//
// The rule cannot simply be "same origin as us", because `_redirect` is a
// documented feature whose whole point is sending the visitor to the customer's
// own thank-you page, which is a different origin by definition. The way out is
// that the operator has already told us that origin: Form.Redirect and
// Waitlist.Redirect are admin-only fields, unreachable from a submission. So a
// submitter chooses a *page*, and only within an origin an operator vouched for.
//
// This is also where the webhook URL check lives, which was previously two
// identical copies inline in the admin handler. One place decides what a URL is
// allowed to be.
package urlsafe

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

// DefaultRedirect is where a submission goes when nothing else is available:
// the built-in success page on this instance.
const DefaultRedirect = "/success"

// Redirect resolves where to send the browser after a submission.
//
// requested is submitter-controlled and therefore untrusted. configured is the
// form's or waitlist's admin-set Redirect, and base is BASE_URL; both are
// operator-set and act as anchors. It returns the destination and whether the
// requested value was refused.
//
// A refused value is not an error. The caller resolves the destination before
// the submission is screened or stored — deliberately, so that every exit from
// the handler shares one vetted value — which means failing here would reject a
// message on the strength of a query parameter, before anything had even looked
// at the message. The destination does not get to decide whether the submission
// survives. The caller logs the refusal and sends the visitor somewhere that
// works.
func Redirect(requested, configured, base string) (string, bool) {
	// The fallback is checked too, not just trusted for being operator-set.
	// ConfiguredRedirect runs on write, and nothing backfilled the rows written
	// before it existed — so a form stored with Redirect="//evil.example.net"
	// would have had that handed straight to the browser, including on the path
	// where a hostile _redirect was refused. Refusing one hostile value and
	// returning another is not a fix.
	fallback := configured
	if fallback == "" || !ConfiguredRedirect(fallback) {
		fallback = DefaultRedirect
	}
	if requested == "" {
		return fallback, false
	}
	if RelativePath(requested) || SameOrigin(requested, configured) || SameOrigin(requested, base) {
		return requested, false
	}
	return fallback, true
}

// RelativePath reports whether raw is a path on this server, judged as it is sent
// (see sent).
//
// The rejections matter more than the acceptances. "//evil.example.net" parses
// with an empty Scheme and a Host, so a check asking only "is this absolute?"
// calls it relative and sends the browser to another origin. Browsers also read a
// backslash as a slash, which Go does not, and drop a tab or a line break from
// an address, so "/\evil.example.net" and "/<tab>/evil.example.net" are paths to
// strings.HasPrefix and another origin to them.
func RelativePath(raw string) bool {
	_, ok := sent(raw)
	return ok
}

// sent is the path net/http.Redirect puts in the Location header for raw, and
// false for what is no plain path on this server.
//
// Redirect cuts the text at the first "?", a "#" or no, cleans all that stands
// before it as it was typed (dot segments, encoded ones not among them), and
// puts a slash at the end back. So a dot segment behind a "#" moves the path, and
// what is judged has to be what that leaves. No control character is taken
// anywhere, and no backslash before the "?", written out or as "%5c".
func sent(raw string) (string, bool) {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsFunc(raw, unicode.IsControl) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "", false
	}
	typed, _, _ := strings.Cut(raw, "?")
	if strings.Contains(typed, `\`) || strings.Contains(strings.ToLower(typed), "%5c") {
		return "", false
	}
	to := path.Clean(typed) // it begins with one slash, as typed does
	if strings.HasSuffix(typed, "/") && !strings.HasSuffix(to, "/") {
		to += "/"
	}
	return to, true
}

// Root is what stands before /admin in the addresses of one organization,
// "/o/<id>", and false for an id that is not one plain part of an address.
func Root(id string) (root string, ok bool) {
	if !plainID.MatchString(id) {
		return "", false
	}
	return "/o/" + id, true
}

// Below is what stands behind the root of an organization in a path, "/admin/forms" for
// "/o/acme/admin/forms". A path that is below none stays as it is.
func Below(path string) string {
	rest, below := strings.CutPrefix(path, "/o/")
	if !below {
		return path
	}
	id, after, cut := strings.Cut(rest, "/")
	if _, ok := Root(id); !ok || !cut {
		return path
	}
	return "/" + after
}

// Admins says whether address, as it was typed, is one of the admin's own: "/", /admin and
// below. service says that the admin of an organization stands below /o/{org}, whatever is
// typed for the organization; an install has no such address.
func Admins(address string, service bool) bool {
	if rest, below := strings.CutPrefix(address, "/o/"); below && service {
		_, rest, _ = strings.Cut(rest, "/")
		address = "/" + rest
	}
	return address == "/" || address == "/admin" || strings.HasPrefix(address, "/admin/")
}

// plainID is what stands in an address, a page and a cookie as it is.
var plainID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Within says whether a browser sent to raw stays at dir or below it, on this
// server. A path with "." or "..", an encoded one included, or a second slash, is
// within nothing: a browser goes up where the text does not seem to. That holds
// for the path as it was typed, and for the one that is sent, what stands behind
// a "#" included (see sent).
func Within(raw, dir string) bool {
	to, ok := sent(raw)
	// A browser drops a space at the end of an address, so "/.. " goes up.
	if !ok || strings.HasSuffix(raw, " ") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") {
		return false
	}
	decoded, err := url.PathUnescape(to)
	if err != nil {
		return false
	}
	// A "#" ends the path for a browser, so it ends a part of it here too.
	for _, part := range strings.FieldsFunc(decoded, func(r rune) bool { return r == '/' || r == '#' }) {
		if part == "." || part == ".." {
			return false
		}
	}
	at, _, _ := strings.Cut(to, "#") // where the browser's path ends
	return at == dir || strings.HasPrefix(at, dir+"/")
}

// SameOrigin reports whether raw and anchor are absolute http(s) URLs sharing a
// scheme, host and effective port.
//
// It returns false whenever the anchor is not itself an absolute http(s) URL,
// which is what lets callers pass an empty BASE_URL or an unconfigured form
// redirect without a special case: an absent anchor matches nothing rather than
// matching everything.
func SameOrigin(raw, anchor string) bool {
	a, ok := origin(raw)
	if !ok {
		return false
	}
	b, ok := origin(anchor)
	if !ok {
		return false
	}
	return a == b
}

// HTTPScheme reports whether raw parses and names http or https.
//
// This is the webhook rule, unchanged from the two inline copies it replaces —
// deliberately scheme-only, so the extraction changes no behaviour. It does not
// require a host; tightening it is a separate decision from consolidating it.
func HTTPScheme(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// ConfiguredRedirect reports whether raw is acceptable as an operator-set
// redirect: empty, a path, or an absolute http(s) URL with a host.
//
// Looser than Redirect on purpose. The operator is the trust anchor, so this
// does not constrain which origin they choose — an instance that second-guesses
// its own administrator has no anchor left. What it catches is the typo that
// makes the anchor useless: "htp://site/thanks" or a bare "site.com/thanks" is
// stored happily, matches nothing, and then `_redirect` stops working with no
// visible cause.
func ConfiguredRedirect(raw string) bool {
	if raw == "" || RelativePath(raw) {
		return true
	}
	_, ok := origin(raw)
	return ok
}

// Origin returns a short, log-safe description of raw.
//
// Log lines get the origin and never the path: a redirect URL can carry a
// tracking token or an email address in its query, and this repo does not put
// submission-adjacent values into logs.
func Origin(raw string) string {
	if o, ok := origin(raw); ok {
		return o
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "(no origin)"
	}
	// Protocol-relative: no scheme, but a host, and that host is where the
	// browser would have gone. This is the most common bypass shape, so naming
	// the target matters more here than anywhere — reporting "(no origin)" for
	// "//evil.example.net" tells the operator nothing about what was attempted.
	if u.Scheme == "" && u.Host != "" {
		return "//" + strings.ToLower(u.Hostname())
	}
	if u.Scheme != "" {
		return u.Scheme + ":"
	}
	// A value with neither, such as "/\evil.example.net": Go reads it as a path,
	// so there is genuinely no origin to name. Saying so is better than echoing a
	// value that may carry personal data.
	return "(no origin)"
}

// origin returns the normalised scheme://host[:port] of an absolute http(s) URL.
//
// Normalisation is the whole job. url.Parse lowercases the scheme but not the
// host, so a case-sensitive comparison would reject a legitimate redirect typed
// in capitals; and the default port is written both ways, so raw Host equality
// treats "example.com" and "example.com:443" as different origins. Userinfo is
// refused outright rather than ignored: everything before the "@" is userinfo,
// so "https://example.com@evil.net/" reads as example.com to anything that
// splits the string by hand.
func origin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}
	if port := u.Port(); port != "" && !isDefaultPort(u.Scheme, port) {
		host += ":" + port
	}
	return u.Scheme + "://" + host, true
}

func isDefaultPort(scheme, port string) bool {
	return (scheme == "http" && port == "80") || (scheme == "https" && port == "443")
}
