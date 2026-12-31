package sender

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

var errNobodyIsCalled = errors.New("nobody is called")

// LookedUp is a domain as the internet is asked for it, in small letters. One beyond ASCII can be
// written in many ways: with "ü" or "xn--", in wide letters, with other dots, with signs that nobody
// sees (UTS 46). The whole table of them is inside net/http, which gives the name to whoever connects
// for it, so it is asked to connect, and nothing is called. One that can't be looked up stays.
func LookedUp(domain string) string {
	domain = LowerDomain(domain)
	if !strings.ContainsFunc(domain, func(r rune) bool { return r > unicode.MaxASCII }) {
		return domain
	}
	name := domain
	asks := http.Transport{DisableKeepAlives: true, DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
		if host, _, err := net.SplitHostPort(address); err == nil && host != "" {
			name = host
		}
		return nil, errNobodyIsCalled
	}}
	answer, err := asks.RoundTrip(&http.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "http", Host: domain, Path: "/"}, Header: http.Header{}})
	if err == nil {
		answer.Body.Close()
	}
	return name
}
