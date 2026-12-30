package handler

import (
	"bufio"
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// An address that somebody else chose, as it is read by whoever is asked about it: as it is
// called. The name of its server is in the letters of a computer, so that a foreign letter shows
// as one, its path and query are escaped as they are sent, and no sign turns a text round or
// takes no room.

// readableAddress is a web address as it is shown. Nothing is sent to what it gives.
func readableAddress(address string) string {
	before, rest, whole := strings.Cut(address, "://")
	if !whole { // a path
		return escaped(address)
	}
	end := strings.IndexAny(rest, "/?#\\")
	if end < 0 {
		end = len(rest)
	}
	at := strings.LastIndex(rest[:end], "@") + 1
	return before + "://" + escaped(rest[:at]) + asciiHost(unescapedHost(rest[at:end])) + escaped(rest[end:])
}

// readableEmail is that of an email address, whatever stands before its "@".
func readableEmail(address string) string {
	if at := strings.LastIndex(address, "@") + 1; at > 0 {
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

// readableTarget is where a step leads, by its kind.
func readableTarget(step store.Step) string {
	if step.Kind == store.StepEmail {
		return readableEmail(step.Target)
	}
	return readableAddress(step.Target)
}

// unescapedHost is the name of a server as whoever calls a web address reads it: with its "%"
// signs taken for the bytes that they stand for. One that would then be more than a name stays.
func unescapedHost(host string) string {
	name, err := url.PathUnescape(host)
	if err != nil || strings.ContainsAny(name, "/\\?#@ ") {
		return host
	}
	return name
}

// escaped is what follows the name of a server, as it is sent: every byte that is no printable
// ASCII sign stands as "%" and its number.
func escaped(sent string) string {
	var out strings.Builder
	for i := range len(sent) {
		if b := sent[i]; b > ' ' && b < 0x7f {
			out.WriteByte(b)
		} else {
			fmt.Fprintf(&out, "%%%02X", b)
		}
	}
	return out.String()
}

// mostLetters is how many foreign signs of an address are named.
const mostLetters = 5

// otherLetters says which signs an email address has before its "@" that are no plain sign of a
// keyboard from a to z: a foreign or a wide letter or digit, an accent, a sign that nobody sees.
// Each stands once, and one that can't be seen as it is sent. It is "" where there is none. Such a
// sign can pass for another, or for none.
func otherLetters(address string) string {
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return ""
	}
	var found []string
	for _, r := range address[:at] {
		if r >= ' ' && r < 0x7f {
			continue
		}
		sign := string(r)
		if !unicode.IsGraphic(r) || unicode.IsSpace(r) || unicode.IsMark(r) || sender.Unseen(r) {
			sign = escaped(sign)
		}
		if !slices.Contains(found, sign) && len(found) < mostLetters {
			found = append(found, sign)
		}
	}
	if found == nil {
		return ""
	}
	return hasOtherLetters + strings.Join(found, ", ")
}

// withLetters is a sentence about an email address, with that line after it.
func withLetters(said, address string) string {
	if line := otherLetters(address); line != "" {
		return said + " " + line + "."
	}
	return said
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
