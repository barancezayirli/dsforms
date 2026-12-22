package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// refused fails unless a post is refused as one that can't be read, or as too long, and
// nothing is stored.
func (p place) refused(t *testing.T, r http.Handler, s *store.Store, where, title, kind string, body func() io.Reader) {
	t.Helper()
	before := everything(t, s)
	ownPage(t, where, newVisitor(t, r).sendsFrom("", p.path, chrome, kind, body()), http.StatusBadRequest, notSent(p.noun), title)
	if a := newVisitor(t, r).sendsFrom("", p.path, asJSON, kind, body()); a.status != http.StatusBadRequest || a.body != "bad request\n" {
		t.Errorf("%s, by a program: %d %q, want 400 and \"bad request\"", where, a.status, a.body)
	}
	if after := everything(t, s); after != before {
		t.Errorf("%s: something is stored:\n%s\nbefore: %s", where, after, before)
	}
}

const (
	noForm      = `\bThe form could not be read\b`
	aLotTooLong = `\bThat was too long\b`
)

// brokenOff is a body that ends with an error, as one does when the connection is lost.
func brokenOff(body string) io.Reader {
	return io.MultiReader(strings.NewReader(body), readerOf(func([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }))
}

type readerOf func([]byte) (int, error)

func (r readerOf) Read(p []byte) (int, error) { return r(p) }

func TestAPostThatBreaksOffIsNotTaken(t *testing.T) { // GRD-AC50, T17-5
	t.Parallel()
	r, s, places := public(t, nil)
	_, body := inParts(text("email", "a@b.co"), chosen("cv", "a", "%PDF"))
	const kind = "multipart/form-data; boundary=cut" // a short one, as every byte is a post
	body = strings.ReplaceAll(strings.ReplaceAll(body, boundary, "cut"), "application/octet-stream", "a/b")
	whole := len(body) - len("\r\n") // the end of the last line is no part of it
	for i, p := range places {
		if a := newVisitor(t, r).sends(p.path, chrome, kind, body[:whole]); a.status != http.StatusFound {
			t.Errorf("GRD-AC50 %s, whole: %d, want that it is taken: %q", p.what, a.status, a.words)
		}
		before := everything(t, s)
		for at := i; at < whole; at += 2 { // every place is cut once, at one address or the other
			var cut io.Reader = strings.NewReader(body[:at])
			if at/2%2 == 1 {
				cut = brokenOff(body[:at])
			}
			a := newVisitor(t, r).sendsFrom("", p.path, chrome, kind, cut)
			if a.status != http.StatusBadRequest || !strings.Contains(a.words, "The form could not be read") {
				t.Fatalf("GRD-AC50 %s, broken off after %d of %d bytes, %q: %d, to %q, %q; want the page that it can't be read", p.what, at, whole, body[max(at-30, 0):at], a.status, a.to, a.words)
			}
		}
		if after := everything(t, s); after != before {
			t.Errorf("GRD-AC50 %s, broken off: something is stored:\n%s\nbefore: %s", p.what, after, before)
		}
		p.refused(t, r, s, "GRD-AC50 "+p.what+", broken off", noForm, kind, func() io.Reader { return brokenOff(body[:whole-9]) })
	}
}

// manyParts is a post with an address and so many parts in all.
func manyParts(n int) string {
	fields := []entry{text("email", "ada@example.org")}
	for i := range n - 1 {
		fields = append(fields, text(fmt.Sprint("f", i), "x"))
	}
	_, body := inParts(fields...)
	return body
}

func TestWhatIsNoFormInPartsIsNotTaken(t *testing.T) { // GRD-AC50, T17-4, T17-5
	t.Parallel()
	r, s, places := public(t, nil)
	_, body := inParts(text("email", "ada@example.org"), text("message", "zz-typed"))
	// The headers of the last part, from its first line to the empty one.
	withHeaders := func(more string) string {
		return strings.Replace(body, "name=\"message\"\r\n", "name=\"message\"\r\n"+more, 1)
	}
	const disposition = "Content-Disposition: form-data; name=\"message\"\r\n"
	padded := func(size int) string {
		const start = "X-More: "
		return withHeaders(start + strings.Repeat("a", size-len(disposition)-len(start)-len("\r\n")) + "\r\n")
	}
	manyLines := func(size int) string {
		var more strings.Builder
		for i := 0; more.Len() < size; i++ {
			fmt.Fprintf(&more, "X-%d: a\r\n", i)
		}
		return withHeaders(more.String())
	}
	for _, p := range places {
		for what, sent := range map[string]struct{ kind, body string }{
			"that is empty":                       {inPartsType, ""},
			"with another boundary":               {"multipart/form-data; boundary=other", body},
			"that says no boundary":               {"multipart/form-data", body},
			"with an empty boundary":              {`multipart/form-data; boundary=""`, body},
			"with a boundary that is a bit of it": {"multipart/form-data; boundary=" + boundary[:9], body},
			"that is one of the usual kind":       {inPartsType, "email=ada%40example.org&message=hello"},
			"with a head that is none":            {inPartsType, withHeaders("zz-typed nothing\r\n")},
			"with a head of a file that is none":  {inPartsType, strings.Replace(body, "name=\"message\"\r\n", "name=\"cv\"; filename=\"a.pdf\"\r\nzz-typed nothing\r\n", 1)},
			"with 1,001 parts":                    {inPartsType, manyParts(1001)},
			"with 20,000 parts":                   {inPartsType, manyParts(20000)},
			"with a part with a header of 9 KB":   {inPartsType, padded(9 << 10)},
			"with a part with headers of 9 KB":    {inPartsType, manyLines(9 << 10)},
			"with a file's name of 9 KB":          {inPartsType, strings.Replace(body, "name=\"message\"\r\n", "name=\"cv\"; filename=\""+strings.Repeat("a", 9<<10)+"\"\r\n", 1)},
		} {
			p.refused(t, r, s, fmt.Sprintf("GRD-AC50 a post to %s %s", p.what, what), noForm, sent.kind, func() io.Reader { return strings.NewReader(sent.body) })
		}
		// The other side of each limit, and what the standard (RFC 2046, 5.1.1) allows.
		for what, sent := range map[string]struct{ kind, body string }{
			"with 1,000 parts":                      {inPartsType, manyParts(1000)},
			"with a part with a header of 8,000":    {inPartsType, padded(8000)},
			"with a part with headers of 7,900":     {inPartsType, manyLines(7800)},
			"with its kind in capitals":             {"Multipart/Form-Data; charset=utf-8; Boundary=\"" + boundary + "\"", body},
			"with words before the first part":      {inPartsType, "This is a form in parts.\r\n\r\n" + body},
			"with words after the last part":        {inPartsType, body + "And that was it.\r\n"},
			"that names the kind of a field's text": {inPartsType, withHeaders("Content-Type: text/plain; charset=utf-8\r\n")},
		} {
			_, had := lastOf(t, s, p.path)
			email := strings.NewReplacer("ada@example.org", fmt.Sprintf("p%d@example.org", len(what)*100+had)).Replace(sent.body)
			a := newVisitor(t, r).sends(p.path, chrome, sent.kind, email)
			left, has := lastOf(t, s, p.path)
			if a.status != http.StatusFound || has != had+1 || left.fields["message"] != "zz-typed" && left.fields["f998"] != "x" {
				t.Errorf("GRD-AC50 a post to %s %s: %d %q, %d more are stored, the last %.200q; want it taken", p.what, what, a.status, a.words, has-had, fmt.Sprint(left.fields))
			}
		}
		// Only this one kind is read in parts: the rest is as before.
		kind := strings.Replace(inPartsType, "form-data", "mixed", 1)
		if a := newVisitor(t, r).sends(p.path, chrome, kind, body); a.status != http.StatusBadRequest || !strings.Contains(a.words, "Nothing could be read") {
			t.Errorf("GRD-AC50 a post to %s as multipart/mixed: %d %q, want that nothing could be read", p.what, a.status, a.words)
		}
	}
}
