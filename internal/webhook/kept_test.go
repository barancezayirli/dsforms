package webhook_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/webhook"
)

// No connection is kept after its answer: net/http writes what comes on a kept one to the
// log, in the words of the other side.

// afterTheAnswer is a server that answers, and then sends more that nobody asked for. It
// says on ended when the caller has left: whatever the caller did with it is done then.
func afterTheAnswer(answer, more string, together bool, ended chan<- struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		defer func() { ended <- struct{}{} }()
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			panic(err)
		}
		defer conn.Close()
		if together {
			answer, more = answer+more, ""
		}
		conn.Write([]byte(answer))
		conn.Write([]byte(more)) // an error is the caller having left, which Read tells too
		for b := make([]byte, 64); err == nil; {
			_, err = conn.Read(b)
		}
	}
}

// TestWhatAServerSendsAfterItsAnswerIsNotInTheLog, on the hosted service and on an
// install. It is not parallel, since the log is one for the whole program.
func TestWhatAServerSendsAfterItsAnswerIsNotInTheLog(t *testing.T) { // ORG-AC28, T1
	logged := ownprocess.LogOf(t)
	const more = "zzwords that nobody asked for\r\n"
	for _, answer := range []string{"200 OK", "404 Not Found"} {
		for how, together := range map[string]bool{"at once": true, "a moment later": false} {
			ended := make(chan struct{}, 1)
			server := afterTheAnswer("HTTP/1.1 "+answer+"\r\nContent-Length: 2\r\n\r\nok", more, together, ended)
			quiet := func(t *testing.T, err error) {
				t.Helper()
				if (err == nil) != strings.HasPrefix(answer, "200") {
					t.Fatalf("ORG-AC28 it says %v", err)
				}
				select {
				case <-ended:
				case <-time.After(10 * time.Second):
					t.Fatal("ORG-AC28 the connection was still open 10 seconds after the answer")
				}
				if log := logged.String(); strings.Contains(log, "zz") || strings.Contains(log, "nsolicited") {
					t.Errorf("ORG-AC28 the log has what the server sent: %q", log)
				}
			}
			t.Run("hosted, "+answer+", "+how, func(t *testing.T) {
				logged.Reset()
				g := newGuarded(t)
				g.Serve(outside+":80", server)
				quiet(t, g.send("http://"+outside+"/"))
			})
			t.Run("an install, "+answer+", "+how, func(t *testing.T) {
				logged.Reset()
				srv := httptest.NewServer(server)
				defer srv.Close()
				quiet(t, webhook.NewSender().Send(message(srv.URL, "generic")))
				if log := logged.String(); log != "" {
					t.Errorf("ORG-AC29 the log of an install says %q", log)
				}
			})
		}
	}
}

// TestEachMessageHasAConnectionOfItsOwn, and what the rest of the program calls with is
// left as it is.
func TestEachMessageHasAConnectionOfItsOwn(t *testing.T) { // ORG-AC28, ORG-AC29, T1
	t.Parallel()
	g := newGuarded(t)
	g.ServeEveryone(takesIt)
	from := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { from <- r.RemoteAddr }))
	defer srv.Close()
	install := webhook.NewSender()
	for range 2 {
		if err := g.send("http://" + outside + "/"); err != nil {
			t.Fatal(err)
		}
		if err := install.Send(message(srv.URL, "generic")); err != nil {
			t.Fatal(err)
		}
	}
	if reached := g.Reached(); len(reached) != 2 {
		t.Errorf("ORG-AC28 two messages began connections to %q, want one each", reached)
	}
	if first, second := <-from, <-from; first == second {
		t.Errorf("ORG-AC29 both messages of an install came from %s, want a connection for each", first)
	}
	shared := http.DefaultTransport.(*http.Transport)
	for who, by := range map[string]*webhook.Sender{"the hosted service": g.Sender, "an install": install} {
		if tr := by.Client.Transport; tr == nil || tr == http.RoundTripper(shared) {
			t.Errorf("ORG-AC29 the sender of %s has the transport that all share: %s", who, fmt.Sprintf("%T", tr))
		}
	}
	if shared.DisableKeepAlives || shared.Proxy == nil {
		t.Error("ORG-AC29 the transport that all share was changed")
	}
}
