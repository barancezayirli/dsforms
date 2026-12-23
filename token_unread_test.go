package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
)

// oneOfEachToken makes one token of each kind; only the first is good.
func oneOfEachToken(t *testing.T, s *store.Store) (good string, bad map[string]string) {
	t.Helper()
	person, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	create := func(name string, ends time.Duration) (string, access.APIToken) {
		raw, token, err := s.CreateAPIToken(person.ID, name, []string{"read"}, nil, ends)
		if err != nil {
			t.Fatal(err)
		}
		return raw, token
	}
	good, _ = create("good", 0)
	revoked, token := create("revoked", 0)
	if gone, err := s.DeleteAPIToken(person.ID, token.ID); err != nil || !gone {
		t.Fatalf("revoking: %v, %v", gone, err)
	}
	expired, _ := create("expired", -time.Hour)
	return good, map[string]string{"unknown": "fwd_" + strings.Repeat("0", 64), "revoked": revoked, "expired": expired}
}

// heard is all that an app learns from one answer: the status, the headers and the text.
func heard(r *chi.Mux, token, from string) string {
	req := mcpRequest(initialize, token)
	req.RemoteAddr = from + ":1234"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return fmt.Sprintf("%d %v %q", w.Code, w.Header(), w.Body)
}

// An app may throw away a token that is called invalid. While tokens can't be read
// nobody knows that, so the answer is that something failed here: the same for every
// token and every failure, and in no words of the failure's own.
func TestATokenThatCantBeReadIsNotCalledInvalid(t *testing.T) { // T15-AC2, C4
	t.Parallel()
	for _, oauthOn := range []bool{false, true} {
		t.Run(fmt.Sprint("sign-in for apps ", oauthOn), func(t *testing.T) {
			t.Parallel()
			r, s := oauthRouter(t, site, oauthOn)
			good, all := oneOfEachToken(t, s)
			all["good"] = good
			exec := func(query string) {
				t.Helper()
				if _, err := s.DB().Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			q := watchQueries(t, s)
			first := ""
			check := func(what, answer string) {
				t.Helper()
				if !strings.HasPrefix(answer, "500 ") {
					t.Errorf("T15-AC2 %s: %s, want 500", what, answer)
				}
				if own := regexp.MustCompile(`(?i)zz-|database|sql|table|query|hook|store|connection|disk|invalid|challenge|authenticate`).FindString(answer); own != "" {
					t.Errorf("T15-AC2 %s: it says %q: %s", what, own, answer)
				}
				if first == "" {
					first = answer
				}
				if answer != first {
					t.Errorf("T15-AC2 %s: it is told apart:\n%s\n%s", what, answer, first)
				}
			}
			for kind, token := range all {
				q.During(func(int) bool { return true }, func() { check(kind+", nothing can be read", heard(r, token, "192.0.2.1")) })
				q.During(func(n int) bool { return n == 1 }, func() { check(kind+", the first query fails", heard(r, token, "192.0.2.1")) })
			}
			exec("ALTER TABLE api_tokens RENAME TO zz_tokens")
			for kind, token := range all {
				check(kind+", the tokens are not there", heard(r, token, "192.0.2.1"))
			}
			exec("ALTER TABLE zz_tokens RENAME TO api_tokens")

			// Twelve failures, more than lock an address out, and none was the app's.
			if answer := heard(r, good, "192.0.2.1"); !strings.HasPrefix(answer, "200 ") {
				t.Errorf("T15-AC2 when all is well again the good token is answered %s, want 200", answer)
			}
		})
	}
}

// Nobody learns from a refusal which token there was, or that it is the address that
// is locked out.
func TestEveryTokenThatIsRefusedHearsTheSame(t *testing.T) { // T15-AC2, C4
	t.Parallel()
	for _, oauthOn := range []bool{false, true} {
		r, s := oauthRouter(t, site, oauthOn)
		good, bad := oneOfEachToken(t, s)
		want := heard(r, bad["unknown"], "192.0.2.1")
		if !strings.HasPrefix(want, fmt.Sprint(http.StatusUnauthorized, " ")) || !strings.Contains(want, "invalid_token") {
			t.Fatalf("T15-AC2 an unknown token is answered %s, want 401 invalid_token", want)
		}
		for kind, token := range bad {
			if got := heard(r, token, "192.0.2.1"); got != want {
				t.Errorf("T15-AC2 %s: %s\nwant it as an unknown one: %s", kind, got, want)
			}
		}
		for range mcpMaxTokenFailures {
			heard(r, bad["unknown"], "192.0.2.2")
		}
		if got := heard(r, good, "192.0.2.2"); got != want {
			t.Errorf("T15-AC2 a good token from an address that is locked out: %s\nwant it as an unknown one: %s", got, want)
		}
		if got := heard(r, good, "192.0.2.3"); !strings.HasPrefix(got, "200 ") {
			t.Errorf("T15-AC2 the good token from elsewhere: %s, want 200", got)
		}
	}
}
