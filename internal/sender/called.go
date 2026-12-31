package sender

import (
	"bufio"
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

// CalledDomain is the name of a server as it is called: as net/http writes it into a request, which
// makes no other of one that is ASCII: "bücher" and "xn--bcher-kva" are
// one here, but for capitals and what PlainDomain refuses. One that it can't write stands with each foreign letter as
// its bytes.
func CalledDomain(host string) string {
	if !strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) {
		return host
	}
	var sent bytes.Buffer
	request := http.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "http", Host: host, Path: "/"}, Header: http.Header{}}
	if err := request.Write(&sent); err == nil {
		lines := bufio.NewScanner(&sent)
		for lines.Scan() {
			if name, ok := strings.CutPrefix(lines.Text(), "Host: "); ok && !strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) {
				return name
			}
		}
	}
	return url.PathEscape(host)
}

// PlainDomain says that no letter of a domain stands for another one that is written otherwise: a wide
// "g", one of mathematics or in a circle, a mark beside its letter, another dot, a sign that nobody
// sees. The internet reads those as the plain ones (UTS 46), and nothing here does. The letters of
// all scripts are plain, and none that is read as an ASCII one.
func PlainDomain(domain string) bool {
	return !strings.ContainsFunc(domain, func(r rune) bool {
		switch {
		case r <= unicode.MaxASCII:
			return false
		case !unicode.In(r, unicode.L, unicode.M, unicode.Nd), r >= 0x300 && r <= 0x36F, strings.ContainsRune("ĳŀŉſǆǉǌǳẚẛ", r):
			return true
		case unicode.Is(unicode.Latin, r):
			return !(r >= 'ß' && r <= 0x24F || r >= 0x1E00 && r <= 0x1EFF)
		}
		return unicode.Is(unicode.Common, r) && r != 'ー' // which Japanese names have
	})
}
