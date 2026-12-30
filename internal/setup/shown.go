package setup

import (
	"bufio"
	"bytes"
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// How an address that somebody else chose is shown, on a page and to an agent: as it is called.
// The name of its server is in the letters of a computer, so that a foreign letter shows as one,
// its path and query are escaped as they are sent, and no sign turns a text round or takes no
// room. And what a list says of where a step goes.

// OursPage is what our own page of thanks is called.
const OursPage = "Our thank-you page"

// endOfAddress is how many signs of an address of a chat or a webhook are shown.
const endOfAddress = 4

// Says is what a list says of where a step goes. The address of a chat or a webhook works like a
// password, so only its server and its last signs stand there.
func Says(one store.Step) string {
	switch one.Kind {
	case store.StepTwenty:
		if n := len(one.Fields.Rows()); n != 1 {
			return fmt.Sprintf("%d fields", n)
		}
		return "1 field"
	case store.StepEmail:
		return Readable(one.Target)
	case store.StepPage:
		return cmp.Or(Readable(one.Target), OursPage)
	}
	address := Readable(one.Target)
	end := address
	if r := []rune(end); len(r) > endOfAddress {
		end = string(r[sender.WholeSigns(r, len(r)-endOfAddress):])
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || strings.Contains(u.Hostname(), end) {
		return "Ends in " + end
	}
	return u.Hostname() + ", ends in " + end
}

// Readable is a web or email address as it is shown. Nothing is sent to what it gives.
func Readable(address string) string {
	before, rest, web := strings.Cut(address, "://")
	switch {
	case web:
		end := strings.IndexAny(rest, "/?#\\")
		if end < 0 {
			end = len(rest)
		}
		at := strings.LastIndex(rest[:end], "@") + 1
		return before + "://" + Escaped(rest[:at]) + asciiHost(unescapedHost(rest[at:end])) + Escaped(rest[end:])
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

// unescapedHost is the name of a server as whoever calls a web address reads it: with its "%"
// signs taken for the bytes that they stand for. One that would then be more than a name stays.
func unescapedHost(host string) string {
	name, err := url.PathUnescape(host)
	if err != nil || strings.ContainsAny(name, "/\\?#@ ") {
		return host
	}
	return name
}

// Escaped is what follows the name of a server, as it is sent: every byte that is no printable
// ASCII sign stands as "%" and its number.
func Escaped(sent string) string {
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
