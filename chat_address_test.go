package main

import (
	"bytes"
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
)

// The path and the token of a chat address, which let anyone who has them
// write to that chat. They are the same word in every way of writing them.
const chatPath, chatToken = "zzpath", "zztoken"

// movedTo is in every address that a chat address leads to.
const movedTo = "zzelsewhere"

// moved is said of an address whose answer leads to another one, and would not
// have the message sent there (lead, 2026-12-21).
const moved = "the address has moved; put the new one here"

// brokenChat is a chat service that does not take a message: the address of it
// that a form has and its format, what the reason must name, and how it is reached.
type brokenChat struct {
	address string
	says    string
	sender  *webhook.Sender
	format  string // "": slack
}

// unknownName is a network where no server's name can be found.
type unknownName struct{}

// wrongName is a network where a server's certificate is for another name. What
// Go says of it names both.
type wrongName struct{}

func (wrongName) RoundTrip(r *http.Request) (*http.Response, error) {
	other := &x509.Certificate{DNSNames: []string{movedTo + ".example"}}
	return nil, &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{other}, Err: x509.HostnameError{Certificate: other, Host: r.URL.Hostname()}}
}

func (unknownName) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: r.URL.Hostname(), Server: "192.0.2.53:53", IsNotFound: true}}
}

func brokenChats(t *testing.T) map[string]brokenChat {
	t.Helper()
	serve := func(h http.HandlerFunc) string {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return srv.URL
	}
	secret := "/services/" + chatPath + "?a=1&token=" + chatToken

	gone, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := "http://" + gone.Addr().String()
	gone.Close()

	stop := make(chan struct{})
	silent := serve(func(http.ResponseWriter, *http.Request) { <-stop })
	t.Cleanup(func() { close(stop) }) // before its server closes, which waits for it
	hasty := webhook.NewSender()
	hasty.Client.Timeout = 50 * time.Millisecond

	leads := func(to string, status int) string {
		return serve(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, status) })
	}
	page := serve(func(http.ResponseWriter, *http.Request) {}) // says 200 to anything
	lost := webhook.NewSender()
	lost.Client.Transport = unknownName{}
	misnamed := webhook.NewSender()
	misnamed.Client.Transport = wrongName{}
	untrusted := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0) // the service's log, not ours
	untrusted.StartTLS()
	t.Cleanup(untrusted.Close)

	secretPath := "/services/" + chatPath + "/" + movedTo + "?token=" + chatToken
	inCircles := leads(secretPath, http.StatusTemporaryRedirect)
	repeats := serve(func(w http.ResponseWriter, r *http.Request) {
		whole := "http://" + r.Host + r.URL.String()
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("No webhook at " + whole + ", " + url.QueryEscape(whole) + ", " + strings.ReplaceAll(whole, "/", `\/`) +
			", " + r.URL.Path + ", " + strings.ToUpper(chatPath) + " or " + r.URL.Query().Get("token")))
	})

	usual := webhook.NewSender()
	return map[string]brokenChat{
		"nobody answers":                       {nobody + secret, `refused`, usual, ""},
		"it does not answer in time":           {silent + secret, `(?i)time|too long|deadline`, hasty, ""},
		"it has moved":                         {leads(page+"/"+movedTo, http.StatusFound) + secret, moved, usual, ""},
		"it has moved for good":                {leads(page+"/"+movedTo, http.StatusMovedPermanently) + secret, moved, usual, ""},
		"it has moved to where nobody answers": {leads(nobody+"/"+movedTo, http.StatusFound) + secret, moved, usual, ""},
		"it passes the message on in circles":  {inCircles + secret, `(?i)redirect|moved|elsewhere|another address`, usual, ""},
		"it passes the message on to nobody":   {leads(nobody+"/"+movedTo, http.StatusTemporaryRedirect) + secret, `(?i)refused|redirect|elsewhere|another address`, usual, ""},
		"a 404 that repeats the address":       {repeats + secret, `404`, usual, ""},
		"its name can't be found":              {"https://zzhost.example" + secret, `(?i)\bname\b`, lost, ""},
		"its certificate is not trusted":       {untrusted.URL + secret, `(?i)certificate`, usual, ""},
		"its certificate is for another name":  {"https://zzhost.example" + secret, `(?i)certificate`, misnamed, ""},
		// Plain JSON follows 302 and 303, and the last answer counts.
		"plain JSON, moved for good":       {leads(page+"/"+movedTo, http.StatusMovedPermanently) + secret, moved, usual, "generic"},
		"plain JSON, in circles":           {leads(secretPath, http.StatusFound) + secret, `(?i)redirect|moved|elsewhere|another address`, usual, "generic"},
		"plain JSON, on to nobody":         {leads(nobody+"/"+movedTo, http.StatusSeeOther) + secret, `(?i)refused|redirect|elsewhere|another address`, usual, "generic"},
		"plain JSON, on to one that fails": {leads(repeats+secretPath, http.StatusFound) + secret, `404`, usual, "generic"},
		"an address that can't be read":    {"http://127.0.0.1:" + chatPath + "/" + chatToken, `\w`, usual, ""},
	}
}

// addressIn is the first part of a chat address, or of where it leads, that a
// text has, or "".
func addressIn(text, address string) string {
	host, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(address, "http://"), "https://"), "/")
	for _, part := range []string{chatPath, chatToken, movedTo, host, url.QueryEscape(host)} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(part)) {
			return part
		}
	}
	return ""
}

// spelledOut is what an answer hands to the browser besides the page: its
// cookies and where it sends it, each as it is and decoded.
func spelledOut(a answer) string {
	texts := []string{a.to}
	for _, c := range a.cookies {
		texts = append(texts, c.Value)
		for _, part := range strings.FieldsFunc(c.Value, func(r rune) bool { return r == '.' || r == '|' || r == ':' }) {
			part = strings.TrimRight(part, "=")
			for _, in := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding} {
				if plain, err := in.DecodeString(part); err == nil {
					texts = append(texts, string(plain))
				}
			}
		}
	}
	for _, text := range texts {
		if plain, err := url.QueryUnescape(text); err == nil {
			texts = append(texts, plain)
		}
	}
	return strings.Join(texts, "\n")
}

// beside is all of a page but what stands in the fields of these names.
func beside(a answer, fields ...string) string {
	all := a.words
	for _, el := range a.elements {
		field := slices.Contains(fields, el.attr("name"))
		if !field {
			all += "\n" + el.text
		}
		for _, at := range el.attrs {
			if !field || at.name != "value" {
				all += "\n" + at.value
			}
		}
	}
	return all
}

// TestAFailedChatTestNeverTellsTheChatAddress is not parallel, since the log is
// one for the whole program.
func TestAFailedChatTestNeverTellsTheChatAddress(t *testing.T) { // GRD-AC26, GRD-R13 (lead, 2026-12-21)
	var logged bytes.Buffer
	before := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(before) })

	for name, chat := range brokenChats(t) {
		t.Run(name, func(t *testing.T) {
			says := regexp.MustCompile(chat.says)
			clean := func(where, text string) {
				t.Helper()
				if part := addressIn(text, chat.address); part != "" {
					t.Errorf("GRD-AC26 %s has %q of the chat address: %.400q", where, part, text)
				}
			}
			f := store.Form{ID: "f1", Name: "Contact", WebhookURL: chat.address, WebhookFormat: cmp.Or(chat.format, "slack")}

			// What is written to the log when a real message can't be passed on.
			err := chat.sender.Send(f, store.Submission{ID: "s1", FormID: "f1", Data: map[string]string{"name": "Jane"}})
			if err == nil {
				t.Fatal("GRD-AC26 the message counts as delivered")
			}
			clean("the reason", err.Error())
			if !says.MatchString(err.Error()) {
				t.Errorf("GRD-AC26 the reason, %q, does not say %s", err, chat.says)
			}

			r, s := routerWith(t, serverDeps{webhook: chat.sender})
			if err := s.CreateForm(f); err != nil {
				t.Fatal(err)
			}
			v := admin(t, r)
			logged.Reset()

			script := v.post("/admin/forms/f1/test-webhook", nil)
			var told struct {
				Success bool
				Error   string
			}
			if err := json.Unmarshal([]byte(script.body), &told); err != nil {
				t.Fatalf("GRD-AC26 the script is answered %.200q: %v", script.body, err)
			}
			if told.Success || !says.MatchString(told.Error) {
				t.Errorf("GRD-AC26 the script is told success %v, %q, want a reason with %s", told.Success, told.Error, chat.says)
			}
			clean("the answer to the script", script.body+told.Error)
			clean("a cookie of that answer", spelledOut(script))

			page := v.send(asBrowser("POST", "/admin/forms/f1/test-webhook"))
			clean("a cookie, or where the browser is sent,", spelledOut(page))
			if page.to != "" {
				page = must(t, v.get(page.to), 200)
				clean("a cookie of the page", spelledOut(page))
			}
			_, why, failed := strings.Cut(page.words, "Failed: ")
			if !failed || !says.MatchString(why) {
				t.Errorf("GRD-R13 the page does not say \"Failed: \" and a reason with %s: %d %.200q", chat.says, page.status, page.body)
			}
			clean("the page, beside its field,", beside(page, "webhook_url"))
			clean("the log", logged.String())
		})
	}
}

// logBuffer is a log that is read while something still writes to it.
type logBuffer struct {
	mu   sync.Mutex
	text strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

// TestAMessageThatAMovedChatAddressDoesNotGetIsLoggedAsAFailure is not
// parallel, since the log is one for the whole program.
func TestAMessageThatAMovedChatAddressDoesNotGetIsLoggedAsAFailure(t *testing.T) { // GRD-AC26 (lead, 2026-12-21)
	chat := brokenChats(t)["it has moved"]
	r, s := routerWith(t, serverDeps{webhook: chat.sender})
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: chat.address, WebhookFormat: "slack"}); err != nil {
		t.Fatal(err)
	}
	logged := &logBuffer{}
	before := log.Writer()
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(before) })

	must(t, newVisitor(t, r).post("/f/f1", url.Values{"name": {"Jane"}, "message": {"Hello there"}}), 302)

	// It is passed on after the visitor has the answer.
	for end := time.Now().Add(5 * time.Second); !strings.Contains(logged.String(), moved); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("GRD-AC26 the log did not say %q in 5 seconds, only %q", moved, logged.String())
		}
	}
	if part := addressIn(logged.String(), chat.address); part != "" {
		t.Errorf("GRD-AC26 the log has %q of the chat address, or of where it leads: %q", part, logged.String())
	}
}

func TestAnAddressThatSendsOnIsSaidToBeUncertain(t *testing.T) { // GRD-AC26 (lead, 2026-12-21)
	t.Parallel()
	const uncertain = "Delivered. The address answered by sending us on, so check that the message arrived."
	taken := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(taken.Close)
	for _, tt := range []struct {
		status int
		says   string
	}{{200, "Delivered."}, {302, uncertain}, {303, uncertain}, {307, "Delivered."}, {308, "Delivered."}} {
		t.Run(fmt.Sprint(tt.status), func(t *testing.T) {
			t.Parallel()
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", taken.URL+"/"+movedTo)
				w.WriteHeader(tt.status)
			}))
			t.Cleanup(target.Close)
			own := webhook.NewSender()
			own.Client.Transport = &http.Transport{} // connections that no other test closes
			t.Cleanup(own.Client.CloseIdleConnections)
			r, s := routerWith(t, serverDeps{webhook: own})
			if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: target.URL, WebhookFormat: "generic"}); err != nil {
				t.Fatal(err)
			}
			v := admin(t, r)
			page := v.send(asBrowser("POST", "/admin/forms/f1/test-webhook"))
			if page.to != "" {
				page = must(t, v.get(page.to), 200)
			}
			if !strings.Contains(page.words, tt.says) || tt.says != uncertain && strings.Contains(page.words, "sending us on") {
				t.Errorf("GRD-AC26 an answer of %d: the page does not say %q alone: %.600q", tt.status, tt.says, page.words)
			}
			if strings.Contains(beside(page, "webhook_url"), movedTo) {
				t.Errorf("GRD-AC26 an answer of %d: the page says where it leads", tt.status)
			}
			script := v.post("/admin/forms/f1/test-webhook", nil)
			var told struct{ Success bool }
			if err := json.Unmarshal([]byte(script.body), &told); err != nil || !told.Success {
				t.Errorf("GRD-AC26 an answer of %d: the script is told %q (%v), want a success", tt.status, script.body, err)
			}
		})
	}
}
