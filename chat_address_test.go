package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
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
// that a form has, what the reason must name, and how it is reached.
type brokenChat struct {
	address string
	says    string
	sender  *webhook.Sender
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
	inCircles := leads("/services/"+chatPath+"/"+movedTo+"?token="+chatToken, http.StatusTemporaryRedirect)
	repeats := serve(func(w http.ResponseWriter, r *http.Request) {
		whole := "http://" + r.Host + r.URL.String()
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("No webhook at " + whole + ", " + url.QueryEscape(whole) + ", " + strings.ReplaceAll(whole, "/", `\/`) +
			", " + r.URL.Path + ", " + strings.ToUpper(chatPath) + " or " + r.URL.Query().Get("token")))
	})

	usual := webhook.NewSender()
	return map[string]brokenChat{
		"nobody answers":                       {nobody + secret, `refused`, usual},
		"it does not answer in time":           {silent + secret, `(?i)time|too long|deadline`, hasty},
		"it has moved":                         {leads(page+"/"+movedTo, http.StatusFound) + secret, moved, usual},
		"it has moved for good":                {leads(page+"/"+movedTo, http.StatusMovedPermanently) + secret, moved, usual},
		"it has moved to where nobody answers": {leads(nobody+"/"+movedTo, http.StatusFound) + secret, moved, usual},
		"it passes the message on in circles":  {inCircles + secret, `(?i)redirect|moved|elsewhere|another address`, usual},
		"it passes the message on to nobody":   {leads(nobody+"/"+movedTo, http.StatusTemporaryRedirect) + secret, `(?i)refused|redirect|elsewhere|another address`, usual},
		"a 404 that repeats the address":       {repeats + secret, `404`, usual},
		"an address that can't be read":        {"http://127.0.0.1:" + chatPath + "/" + chatToken, `\w`, usual},
	}
}

// addressIn is the first part of a chat address, or of where it leads, that a
// text has, or "".
func addressIn(text, address string) string {
	host, _, _ := strings.Cut(strings.TrimPrefix(address, "http://"), "/")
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

// besideItsField is all of a page but the field that holds the chat address.
func besideItsField(a answer) string {
	all := a.words
	for _, el := range a.elements {
		all += "\n" + el.text
		for _, at := range el.attrs {
			if el.attr("name") != "webhook_url" || at.name != "value" {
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
			f := store.Form{ID: "f1", Name: "Contact", WebhookURL: chat.address, WebhookFormat: "slack"}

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
			clean("the page, beside its field,", besideItsField(page))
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
