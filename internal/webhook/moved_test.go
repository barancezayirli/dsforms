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

// TestAMovedAddressGetsTheMessageOrIsAFailure is GRD-AC26 (lead, 2026-12-21):
// 307 and 308 pass the message on; 301, 302 and 303 would only open the new
// address, so the message has not arrived, whatever is there.
func TestAMovedAddressGetsTheMessageOrIsAFailure(t *testing.T) {
	t.Parallel()
	const moved = "the address has moved; put the new one here"
	for _, tt := range []struct {
		name      string
		statuses  []int // of each address on the way
		delivered bool
	}{
		{"301", []int{301}, false},
		{"302", []int{302}, false},
		{"303", []int{303}, false},
		{"307", []int{307}, true},
		{"308", []int{308}, true},
		{"308, then 307", []int{308, 307}, true},
		{"307, then 302", []int{307, 302}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var first string
			var arrived []string // what was asked of the last address
			mux := http.NewServeMux()
			at := func(i int) string { return "/zzstep" + strings.Repeat("x", i) }
			for i, status := range tt.statuses {
				mux.HandleFunc(at(i), func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					mu.Lock()
					defer mu.Unlock()
					if i == 0 {
						first = r.Method + " " + string(body)
					}
					w.Header().Set("Location", at(i+1))
					w.WriteHeader(status)
				})
			}
			mux.HandleFunc(at(len(tt.statuses)), func(_ http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				defer mu.Unlock()
				arrived = append(arrived, r.Method+" "+string(body))
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			// Its own connections: a test server that closes also closes the idle
			// ones that all senders share, and these tests run side by side.
			sender := NewSender()
			sender.Client.Transport = srv.Client().Transport
			err := sender.Send(store.Form{ID: "f1", Name: "Contact", WebhookURL: srv.URL + at(0), WebhookFormat: "generic"},
				store.Submission{ID: "s1", FormID: "f1", Data: map[string]string{"message": "Hello there"}})
			mu.Lock()
			defer mu.Unlock()
			if !strings.HasPrefix(first, "POST ") || !strings.Contains(first, "Hello there") {
				t.Fatalf("GRD-AC26 the address was sent %q", first)
			}
			if tt.delivered {
				if err != nil || len(arrived) != 1 || arrived[0] != first {
					t.Errorf("GRD-AC26 the new address got %q (%v), want once %q", arrived, err, first)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), moved) {
				t.Errorf("GRD-AC26 the message has not arrived, and the sender says %v, want %q", err, moved)
			} else if strings.Contains(err.Error(), "zzstep") || strings.Contains(err.Error(), strings.TrimPrefix(srv.URL, "http://")) {
				t.Errorf("GRD-AC26 the reason has an address in it: %q", err)
			}
			if len(arrived) != 0 {
				t.Errorf("GRD-AC26 the new address was still asked: %q", arrived)
			}
		})
	}
}
