package letter

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// commonEndings are the ends of a web address that count in any capitals.
var commonEndings = []string{"com", "net", "org", "info", "biz", "io", "co", "app", "dev", "xyz", "online", "shop", "site", "top", "club", "me"}

// dots are the characters a browser reads as the dot of an address.
var dots = strings.NewReplacer("\u3002", ".", "\uff0e", ".", "\uff61", ".")

var www = regexp.MustCompile(`(?i)www\.[\pL\pN]`)

// holdsAddress says whether a text holds something that leads to a web page: an
// address with a scheme, one that begins with "www.", or a host with a dot. A dot
// alone is none, as in "St.John": what follows it has to be in lower case, or be
// a common ending, or be two letters after a part of two or more.
func holdsAddress(s string) bool {
	s = dots.Replace(s)
	if strings.Contains(s, "://") || www.MatchString(s) {
		return true
	}
	// The parts of hosts: letters, digits and hyphens, with what joins them.
	inHost := func(r rune) bool { return unicode.In(r, unicode.L, unicode.M, unicode.N) || r == '-' }
	for _, host := range strings.FieldsFunc(s, func(r rune) bool { return !inHost(r) && r != '.' }) {
		parts := strings.Split(host, ".")
		for i := 1; i < len(parts); i++ {
			before, ending := []rune(parts[i-1]), []rune(parts[i])
			if len(before) == 0 || len(ending) < 2 {
				continue
			}
			if unicode.IsLower(ending[0]) || slices.Contains(commonEndings, strings.ToLower(parts[i])) ||
				len(ending) == 2 && len(before) >= 2 && unicode.IsLetter(ending[0]) && unicode.IsLetter(ending[1]) && unicode.IsUpper(ending[0]) {
				return true
			}
		}
	}
	return false
}
