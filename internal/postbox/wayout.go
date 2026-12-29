package postbox

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// WayOut is the address by which the person of an email to a waitlist leaves it, on the site at
// site. It fails unless that is the last link of the styled version, after these others and no
// more, the last line of the plain one, below which our name alone may stand, and where the head
// leads on https (RFC 8058), and unless neither version names the site anywhere else.
func (e Email) WayOut(t testing.TB, site string, others ...string) string {
	t.Helper()
	leads, faults := e.wayOut(site, others)
	for _, fault := range faults {
		t.Errorf("the way out of %q: %s:\n%.3000s", e.Subject, fault, e.Text)
	}
	return leads
}

// ourName is the line that ends the plain version where visitors see our name (ACT-R19), a paragraph
// of its own.
const ourName = "\n\nMade with Formward"

func (e Email) wayOut(site string, others []string) (leads string, faults []string) {
	links := e.Page.Links()
	if len(links) > 0 {
		leads = links[len(links)-1]
	}
	if !regexp.MustCompile(`^` + regexp.QuoteMeta(site) + `/w/[^/]+/leave/[A-Za-z0-9_-]{22,}$`).MatchString(leads) {
		return leads, []string{fmt.Sprintf("the links are %q, and the last is none to leave by", links)}
	}
	if want := append(slices.Clone(others), leads); !slices.Equal(links, want) {
		faults = append(faults, fmt.Sprintf("the links are %q, want %q", links, want))
	}
	if !strings.HasSuffix(strings.TrimSuffix(strings.TrimSpace(e.Text), ourName), "\nLeave the list: "+leads) {
		faults = append(faults, "the plain version does not end with it")
	}
	host := site[strings.Index(site, "://")+len("://"):]
	for version, text := range map[string]string{"plain": e.Text, "source of the styled": e.HTML} {
		if n := strings.Count(text, "Leave the list"); n != 1 {
			faults = append(faults, fmt.Sprintf("the %s version names it %d times", version, n))
		}
		if strings.Contains(strings.Replace(text, leads, "", 1), host) {
			faults = append(faults, fmt.Sprintf("the %s version names %s once more", version, host))
		}
	}
	head := map[string][]string{"List-Unsubscribe": nil, "List-Unsubscribe-Post": nil}
	if strings.HasPrefix(site, "https://") {
		head = map[string][]string{"List-Unsubscribe": {"<" + leads + ">"}, "List-Unsubscribe-Post": {"List-Unsubscribe=One-Click"}}
	}
	for name, want := range head {
		if got := e.Header[name]; !slices.Equal(got, want) {
			faults = append(faults, fmt.Sprintf("the head has %s %q, want %q", name, got, want))
		}
	}
	return leads, faults
}
