package usage

import (
	"net/http"
	"net/netip"
	"regexp"
	"strings"
)

// sixToFour carries an old address right behind its first two bytes, where a cut to three groups
// would keep all of it. The other networks of the new style that carry one (internal/config,
// wrapped) have it further on, where it is cut off with the rest.
var sixToFour = netip.MustParsePrefix("2002::/16")

// CutAddress is an address without its last part: of an old one the last number, of a new one all but
// the first three groups. It is "" for what is no address.
func CutAddress(address string) string {
	a, err := netip.ParseAddr(address)
	if err != nil || a.Zone() != "" {
		return ""
	}
	a = a.Unmap()
	bits := 24
	switch {
	case sixToFour.Contains(a):
		bits = sixToFour.Bits() + 24 // all of the old one but its last number
	case a.Is6():
		bits = 48
	}
	cut, err := a.Prefix(bits)
	if err != nil {
		return ""
	}
	return cut.Addr().String()
}

// aVersion is a number with more numbers after it.
var aVersion = regexp.MustCompile(`([0-9]+)(?:\.[0-9]+)+`)

// CutBrowser is a browser's name with each version cut to its first number.
func CutBrowser(name string) string { return aVersion.ReplaceAllString(name, "$1") }

// mostOfABrowser is how much of a browser's name is read: more than any browser says.
const mostOfABrowser = 400

// plain is so much of a browser's name as may be said again in a head: all up to the first sign
// that no browser writes. What stands after a line's end was never meant to be read as the name.
func plain(name string) string {
	name = name[:min(len(name), mostOfABrowser)]
	if end := strings.IndexFunc(name, func(r rune) bool { return r < ' ' || r > '~' }); end >= 0 {
		return name[:end]
	}
	return name
}

// aCrawler is what a crawler says of itself.
var aCrawler = regexp.MustCompile(`bot(?:\b|_)|spider|crawl|headless|externalhit|\+https?://`)

// mostReadOfABrowser is how much of a browser's name is looked through for a crawler's.
const mostReadOfABrowser = 4 << 10

// IsRobot says that a browser's name is that of a known crawler, or of no browser.
func IsRobot(name string) bool {
	// Phones of one maker are called like a robot.
	name = strings.ReplaceAll(strings.ToLower(name[:min(len(name), mostReadOfABrowser)]), "cubot", "")
	// A browser says "Mozilla/" and then, in brackets, what it runs on. A program says neither.
	return !strings.HasPrefix(name, "mozilla/") || !strings.Contains(name, "(") || aCrawler.MatchString(name)
}

// AsksNotToBeCounted says that a browser asks not to be tracked, or keeps PauseCookie.
func AsksNotToBeCounted(r *http.Request) bool {
	if r.Header.Get("DNT") == "1" || r.Header.Get("Sec-GPC") == "1" {
		return true
	}
	_, err := r.Cookie(PauseCookie)
	return err == nil
}
