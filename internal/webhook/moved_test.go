package webhook

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// TestAnAddressThatSendsOn is GRD-AC26 (lead, 2026-12-21). 307 and 308 pass the
// message on. 301, 302 and 303 only open the next address: for Slack and
// Discord the message has not arrived then. A target of plain JSON may have
// taken it before it answers 302 or 303, so that is followed, and the last
// answer counts; 301 says that the address is another one now.
func TestAnAddressThatSendsOn(t *testing.T) {
	t.Parallel()
	const moved = "the address has moved; put the new one here"
	type want struct {
		reason   string   // "": it is delivered
		arrives  []string // the methods the last address is asked with
		openedOn bool     // delivered, and only the address that sent us on had the message
	}
	delivered, opened := want{"", []string{"POST"}, false}, want{"", []string{"GET"}, true}
	fails := want{moved, nil, false}
	for _, tt := range []struct {
		name          string
		statuses      []int // of each address, the last one's too
		chat, generic want
	}{
		{"nowhere", []int{200}, delivered, delivered},
		{"301", []int{301, 200}, fails, fails},
		{"302", []int{302, 200}, fails, opened},
		{"303", []int{303, 200}, fails, opened},
		{"307", []int{307, 200}, delivered, delivered},
		{"308", []int{308, 200}, delivered, delivered},
		{"308, then 307", []int{308, 307, 200}, delivered, delivered},
		{"307, then 302", []int{307, 302, 200}, fails, opened},
		{"307, then 301", []int{307, 301, 200}, fails, fails},
		{"302, then 303", []int{302, 303, 200}, fails, opened},
		{"302 to one that fails", []int{302, 500}, fails, want{"500", []string{"GET"}, false}},
		{"307 to one that fails", []int{307, 500}, want{"500", []string{"POST"}, false}, want{"500", []string{"POST"}, false}},
	} {
		for format, want := range map[string]want{"slack": tt.chat, "discord": tt.chat, "generic": tt.generic, "": tt.generic} {
			for _, by := range []string{"Send", "Try"} {
				t.Run(by+" "+format+" "+tt.name, func(t *testing.T) {
					t.Parallel()
					type request struct {
						method, body string
						header       http.Header
					}
					var mu sync.Mutex
					asked := make([][]request, len(tt.statuses))
					mux := http.NewServeMux()
					at := func(i int) string { return "/zzstep" + strings.Repeat("x", i) }
					for i, status := range tt.statuses {
						mux.HandleFunc(at(i), func(w http.ResponseWriter, r *http.Request) {
							body, _ := io.ReadAll(r.Body)
							mu.Lock()
							defer mu.Unlock()
							asked[i] = append(asked[i], request{r.Method, string(body), r.Header})
							if i+1 < len(tt.statuses) {
								w.Header().Set("Location", at(i+1)+"?token=zztoken")
							}
							w.WriteHeader(status)
						})
					}
					srv := httptest.NewServer(mux)
					defer srv.Close()

					// Its own connections: a test server that closes also closes the idle
					// ones that all senders share, and these tests run side by side.
					sender := NewSender()
					sender.Client.Transport = srv.Client().Transport
					form := store.Form{ID: "f1", Name: "Contact", WebhookURL: srv.URL + at(0) + "?token=zztoken", WebhookFormat: format}
					message := store.Submission{ID: "s1", FormID: "f1", Data: map[string]string{"message": "Hello there"}}
					var err error
					if by == "Send" {
						err = sender.Send(form, message)
					} else {
						var on bool
						if on, err = sender.Try(form, message); on != want.openedOn {
							t.Errorf("GRD-AC26 it says that we were sent on: %v, want %v", on, want.openedOn)
						}
					}
					mu.Lock()
					defer mu.Unlock()

					if len(asked[0]) != 1 || asked[0][0].method != "POST" || !strings.Contains(asked[0][0].body, "Hello there") {
						t.Fatalf("GRD-AC26 the address was asked %+v, want the message once", asked[0])
					}
					switch {
					case want.reason == "" && err != nil:
						t.Errorf("GRD-AC26 the message has arrived, and the sender says %q", err)
					case want.reason != "" && (err == nil || !strings.Contains(err.Error(), want.reason)):
						t.Errorf("GRD-AC26 the message has not arrived, and the sender says %v, want %q", err, want.reason)
					}
					if err != nil && (strings.Contains(err.Error(), "zz") || strings.Contains(err.Error(), strings.TrimPrefix(srv.URL, "http://"))) {
						t.Errorf("GRD-AC26 the reason has an address in it: %q", err)
					}
					if len(asked) > 1 {
						last := asked[len(asked)-1]
						if len(last) != len(want.arrives) {
							t.Fatalf("GRD-AC26 the last address was asked %+v, want %v", last, want.arrives)
						}
						for i, r := range last {
							if r.method != want.arrives[i] || r.method == "POST" && r.body != asked[0][0].body {
								t.Errorf("GRD-AC26 the last address was asked %s %q, want %s with the message as it was", r.method, r.body, want.arrives[i])
							}
						}
						// An address works like a password: the next one is not told of it.
						for _, there := range asked[1:] {
							for _, r := range there {
								for name, values := range r.header {
									if all := strings.Join(values, " "); name == "Referer" || strings.Contains(all, "zz") {
										t.Errorf("GRD-AC26 the next address is told %s: %s", name, all)
									}
								}
							}
						}
					}
				})
			}
		}
	}
}
