package handler

import (
	"bufio"
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// An address that somebody else chose, as it is read by whoever is asked about it: the name of its
// server in the letters of a computer, so that a foreign letter shows as one, and without the
// signs that turn a text round or take no room.

// readableAddress is a web or email address as it is shown. Nothing is sent to what it gives.
func readableAddress(address string) string {
	before, rest, web := strings.Cut(address, "://")
	switch {
	case web:
		end := strings.IndexAny(rest, "/?#\\")
		if end < 0 {
			end = len(rest)
		}
		at := strings.LastIndex(rest[:end], "@") + 1
		address = before + "://" + rest[:at] + asciiHost(rest[at:end]) + rest[end:]
	case strings.Contains(address, "@"):
		at := strings.LastIndex(address, "@") + 1
		end := strings.IndexAny(address[at:], "> ")
		if end < 0 {
			end = len(address) - at
		}
		address = address[:at] + asciiHost(address[at:at+end]) + address[at+end:]
	}
	return strings.Map(func(r rune) rune {
		if sender.Unseen(r) || unicode.IsControl(r) {
			return -1
		}
		return r
	}, address)
}

// asciiHost is the name of a server as it is called: as net/http writes it into a request, which
// makes no other of one that is ASCII. One that it can't write stands with each foreign letter as
// its bytes.
func asciiHost(host string) string {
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
