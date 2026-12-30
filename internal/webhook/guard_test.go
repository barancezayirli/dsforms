package webhook_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
)

// On the hosted service a stranger chooses the address that our server calls. These
// tests have a network of their own (internal/ownnet), and read which connections were
// begun in it. Which addresses are inside is tested in internal/reach: here, what the sender
// does with one, and says of it.

// The public addresses of these tests.
const (
	outside, outside2, outsideNew = "93.184.215.14", "151.101.1.69", "2606:4700:4700::1111"
	ownAddress, ownNew            = "116.203.10.20", "2a01:4f8:c0c:1::1"
)

// The words of an address that nobody else may read.
const secretPath, secretToken = "/zzpath/", "zztoken"

func theirs(host string) string { return "http://" + host + secretPath + "?token=" + secretToken }

// guarded is the sender of the hosted service, in a network of the test's own.
type guarded struct {
	t *testing.T
	*ownnet.Net
	*webhook.Sender
}

func newGuarded(t *testing.T) *guarded {
	t.Helper()
	return newGuardedWith(t, nil, ownAddress+"/32", ownNew+"/128")
}

// newGuardedWith is newGuarded with the ranges that are the service's own. here is what
// the computer says of its own addresses, and nil that it has none.
func newGuardedWith(t *testing.T, here func() ([]net.Addr, error), ranges ...string) *guarded {
	t.Helper()
	if here == nil {
		here = func() ([]net.Addr, error) { return nil, nil }
	}
	var own []netip.Prefix
	for _, r := range ranges {
		own = append(own, netip.MustParsePrefix(r))
	}
	n := ownnet.New(t)
	return &guarded{t, n, webhook.NewGuardedSender(reach.Guard{Own: own, Here: here, Lookup: n.Lookup, Connect: n.Connect})}
}

// send sends one message to an address, as plain JSON.
func (g *guarded) send(address string) error { return g.Send(message(address, "generic")) }

func message(address, format string) (store.Form, store.Submission) {
	return store.Form{ID: "f1", Name: "Contact", WebhookURL: address, WebhookFormat: format},
		store.Submission{ID: "s1", FormID: "f1", Data: map[string]string{"message": "Hello there"}}
}

// refuses holds one address to the rule: no connection is begun.
func (g *guarded) refuses(what, address string) {
	g.t.Helper()
	g.Forget()
	err := g.send(address)
	if reached := g.Reached(); err == nil || len(reached) > 0 {
		g.t.Errorf("ORG-AC28 %s, %s: it says %v and went to %q, want an error and nothing begun", what, address, err, reached)
	}
}

// delivers holds one address to the other half: the message goes there, and nowhere else.
func (g *guarded) delivers(what, address string, to ...string) {
	g.t.Helper()
	g.Forget()
	err := g.send(address)
	if reached := g.Reached(); err != nil || !slices.Equal(reached, to) {
		g.t.Errorf("ORG-AC28 %s, %s: it says %v and went to %q, want it delivered to %q", what, address, err, reached, to)
	}
}

// asked are the requests that a server got.
type asked struct {
	mu   sync.Mutex
	list []request
}

type request struct {
	method, host, body string
	header             http.Header
}

func (a *asked) all() []request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.list)
}

// then notes a request before it is answered.
func (a *asked) then(answer http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.list = append(a.list, request{r.Method, r.Host, string(body), r.Header.Clone()})
		a.mu.Unlock()
		if answer != nil {
			answer(w, r)
		}
	}
}

func takesIt(http.ResponseWriter, *http.Request) {}

func on(status int, to string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", to)
		w.WriteHeader(status)
	}
}

// TestARedirectIntoAnInsideNetworkIsRefusedAtThatStep, and nothing of the message, or of
// what the step before said, goes there or on.
func TestARedirectIntoAnInsideNetworkIsRefusedAtThatStep(t *testing.T) { // ORG-AC28, design §3
	t.Parallel()
	const first, second = outside + ":80", outside2 + ":80"
	for what, tt := range map[string]struct {
		statuses []int
		to       string
	}{
		"at once":                              {[]int{307}, "http://10.0.0.5/"},
		"at once, 308":                         {[]int{308}, "http://127.0.0.1:8080/admin"},
		"at once, opened only":                 {[]int{302}, "http://169.254.169.254/latest/meta-data/"},
		"at once, 303":                         {[]int{303}, "http://[::1]/"},
		"by a name":                            {[]int{307}, "http://inside.example/"},
		"by a name with a public address too":  {[]int{307}, "http://both.example/"},
		"after a step":                         {[]int{307, 307}, "http://10.0.0.5/"},
		"after several steps":                  {[]int{307, 308, 307, 308}, "http://[::ffff:10.0.0.5]/"},
		"after a step that opened it":          {[]int{302, 307}, "http://192.168.1.1/"},
		"to the service itself":                {[]int{307}, "http://forms.example/f/f1"},
		"after a step, to the service itself":  {[]int{308, 307}, "http://" + ownAddress + "/f/f1"},
		"to another kind of address":           {[]int{307}, "file:///etc/passwd"},
		"to the same server's name, now other": {[]int{307}, "http://hook.example:81/"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			g := newGuarded(t)
			g.ServeEveryone(takesIt) // whoever is reached takes it, so only the guard is in the way
			g.Name("hook.example", outside, "10.0.0.9")
			g.Name("next.example", outside2)
			g.Name("inside.example", "10.0.0.5")
			g.Name("both.example", outside2+" 10.0.0.5")
			g.Name("forms.example", ownAddress)
			var got asked
			steps := func(w http.ResponseWriter, r *http.Request) {
				var step int
				fmt.Sscanf(r.URL.Path, "/step%d", &step)
				to := tt.to
				if step+1 < len(tt.statuses) {
					to = fmt.Sprintf("http://next.example/step%d", step+1)
				}
				http.SetCookie(w, &http.Cookie{Name: "zzcookie", Value: "zzvalue"})
				w.Header().Set("Location", to)
				w.WriteHeader(tt.statuses[step])
			}
			g.Serve(first, got.then(steps))
			g.Serve(second, got.then(steps))

			sentOn, err := g.Try(message("http://hook.example/step0?token="+secretToken, "generic"))
			if err == nil || sentOn {
				t.Errorf("ORG-AC28 it says %v, sent on %v, want an error", err, sentOn)
			}
			want := []string{first, second}[:min(len(tt.statuses), 2)]
			if reached := slices.Compact(g.Reached()); !slices.Equal(reached, want) {
				t.Errorf("ORG-AC28 connections were begun to %q, want %q alone", reached, want)
			}
			requests := got.all()
			if len(requests) != len(tt.statuses) {
				t.Fatalf("ORG-AC28 %d addresses were asked, want %d", len(requests), len(tt.statuses))
			}
			for _, r := range requests[1:] {
				for name, values := range r.header {
					if all := strings.Join(values, " "); name == "Referer" || name == "Cookie" || strings.Contains(all, "zz") {
						t.Errorf("ORG-AC28 the next address is told %s: %s", name, all)
					}
				}
			}
		})
	}
}

// TestAPublicAddressGetsItsMessageAsBefore: the guard changes nothing for whom it lets
// through.
func TestAPublicAddressGetsItsMessageAsBefore(t *testing.T) { // ORG-AC28
	t.Parallel()
	for format, says := range map[string]string{"slack": `"blocks"`, "discord": `"embeds"`, "generic": `"form_id":"f1"`, "": `"form_id":"f1"`} {
		t.Run("format "+format, func(t *testing.T) {
			t.Parallel()
			g := newGuarded(t)
			g.Name("hook.example", outside)
			var got asked
			g.Serve(outside+":80", got.then(nil))
			sentOn, err := g.Try(message(theirs("hook.example"), format))
			all := got.all()
			if err != nil || sentOn || len(all) != 1 {
				t.Fatalf("ORG-AC28 it says %v, sent on %v, after %d requests, want one", err, sentOn, len(all))
			}
			if r := all[0]; r.method != "POST" || r.host != "hook.example" || !strings.Contains(r.body, "Hello there") || !strings.Contains(r.body, says) ||
				r.header.Get("Content-Type") != "application/json" {
				t.Errorf("ORG-AC28 the address got %+v", r)
			}
		})
	}
	for status, opened := range map[int]bool{302: true, 303: true, 307: false, 308: false} {
		t.Run(fmt.Sprint("sent on with ", status), func(t *testing.T) {
			t.Parallel()
			g := newGuarded(t)
			g.Name("hook.example", outside)
			g.Name("next.example", outsideNew)
			var got asked
			g.Serve(outside+":80", on(status, "http://next.example/"))
			g.Serve("["+outsideNew+"]:80", got.then(nil))
			sentOn, err := g.Try(message(theirs("hook.example"), "generic"))
			all := got.all()
			if err != nil || sentOn != opened || len(all) != 1 {
				t.Fatalf("ORG-AC28 it says %v, sent on %v, and the next address was asked %d times, want sent on %v and once", err, sentOn, len(all), opened)
			}
			if whole := strings.Contains(all[0].body, "Hello there"); whole == opened {
				t.Errorf("ORG-AC28 the next address got %q", all[0].body)
			}
		})
	}
	t.Run("the second address of a name, when nobody is at the first", func(t *testing.T) {
		t.Parallel()
		g := newGuarded(t)
		g.Name("hook.example", outsideNew+" "+outside)
		g.Serve(outside+":80", takesIt)
		g.delivers("a name with two addresses", theirs("hook.example"), "["+outsideNew+"]:80", outside+":80")
	})
	t.Run("a system that gives old addresses in the new style", func(t *testing.T) {
		t.Parallel()
		g := newGuarded(t)
		g.ServeEveryone(takesIt)
		g.Name("hook.example", "::ffff:"+outside) // as net.Resolver.LookupNetIP may
		g.delivers("a mapped address", theirs("hook.example"), outside+":80")
	})
	t.Run("as long as before", func(t *testing.T) {
		t.Parallel()
		const want = 5 * time.Second
		if hosted, install := newGuarded(t).Client.Timeout, webhook.NewSender().Client.Timeout; hosted != want || install != want {
			t.Errorf("ORG-AC28 it waits %s for an answer, and an install %s, want %s", hosted, install, want)
		}
	})
}

// failure is one reason why a message does not arrive on the hosted service.
type failure struct {
	address string
	logged  string // a word of the reason that an install gives, or "" for a refusal
	soon    bool   // the sender gives up at once
}

// failures are all reasons there are, in a network of the test's own.
func failures(g *guarded) map[string]failure {
	stop := make(chan struct{})
	silent := func(http.ResponseWriter, *http.Request) { <-stop }
	g.Name("hook.example", outside)
	g.Name("inside.example", "10.0.0.5")
	g.Name("both.example", outside+" 10.0.0.5")
	g.Name("forms.example", ownAddress)
	g.Name("nowhere.example", "")
	at := func(port int, h http.HandlerFunc) string {
		address := fmt.Sprintf("%s:%d", outside, port)
		g.Serve(address, h)
		return theirs(fmt.Sprintf("hook.example:%d", port))
	}
	says := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			fmt.Fprintf(w, "no zzword at http://%s%s", r.Host, r.URL)
		}
	}
	all := map[string]failure{
		"a refused number":            {theirs("10.0.0.5"), "", false},
		"a refused name":              {theirs("inside.example"), "", false},
		"a name with both":            {theirs("both.example"), "", false},
		"the service's own":           {theirs("forms.example"), "", false},
		"sent on to a refused one":    {at(81, on(307, theirs("inside.example"))), "", false},
		"a closed port":               {theirs("hook.example:82"), "refused", false},
		"sent on to a closed port":    {at(83, on(307, theirs("hook.example:82"))), "refused", false},
		"an unknown name":             {theirs("zznobody.example"), "name", false},
		"a name without any address":  {theirs("nowhere.example"), "name", false},
		"no answer in time":           {at(84, silent), "in time", true},
		"404":                         {at(85, says(404)), "404", false},
		"500":                         {at(86, says(500)), "500", false},
		"moved for good":              {at(87, on(301, "http://zzelsewhere.example/")), "moved", false},
		"in circles":                  {at(88, on(307, theirs("hook.example:88"))), "too many times", false},
		"a certificate nobody trusts": {strings.Replace(theirs("example.com"), "http:", "https:", 1), "certificate", false},
		"not an address":              {"http://127.0.0.1:zzport" + secretPath, "could not be reached", false},
	}
	g.Name("example.com", outside)
	g.ServeTLS(outside+":443", func(string) {}, takesIt)
	g.t.Cleanup(func() { close(stop) }) // before the servers close, which wait for it
	return all
}

// TestOneSentenceForWhateverWentWrong: more would tell a stranger what is there. The log
// has the reason, without the address. It is not parallel, since the log is one for the
// whole program.
func TestOneSentenceForWhateverWentWrong(t *testing.T) { // ORG-AC28, ORG-R17, design §3
	logged := ownprocess.LogOf(t)
	g := newGuarded(t)
	patience := g.Client.Timeout
	sentences := map[string]string{}
	for what, f := range failures(g) {
		t.Run(what, func(t *testing.T) {
			logged.Reset()
			g.Client.Timeout = patience
			if f.soon {
				g.Client.Timeout = 50 * time.Millisecond
			}
			err := g.send(f.address)
			if err == nil {
				t.Fatal("ORG-AC28 the message counts as delivered")
			}
			sentences[err.Error()] = what
			for where, text := range map[string]string{"the sentence": err.Error(), "the log": logged.String()} {
				for _, word := range []string{"zz", ".example", "example.com", "10.0.0.5", outside, ownAddress, "192.0.2.53", "://"} {
					if strings.Contains(text, word) {
						t.Errorf("ORG-AC28 %s has %q in it: %q", where, word, text)
					}
				}
			}
			log := logged.String()
			if n := strings.Count(log, "\n"); n != 1 {
				t.Errorf("ORG-AC28 the log has %d lines, want one: %q", n, log)
			}
			if f.logged != "" && !strings.Contains(log, f.logged) {
				t.Errorf("ORG-AC28 the log does not say %q: %q", f.logged, log)
			}
			if f.logged == "" {
				for _, other := range []string{"connection refused", "was not found", "in time", "status", "moved", "too many", "certificate", "could not be reached"} {
					if strings.Contains(log, other) {
						t.Errorf("ORG-AC28 the log gives a refused address another reason, %q: %q", other, log)
					}
				}
			}
		})
	}
	if len(sentences) != 1 {
		t.Errorf("ORG-AC28 whoever set the address up can tell these apart: %q", sentences)
	}
	for sentence := range sentences {
		if strings.TrimSpace(sentence) == "" || strings.ContainsAny(sentence, "\n0123456789") {
			t.Errorf("ORG-AC28 the sentence is %q", sentence)
		}
	}
}

// TestAStepToARefusedAddressFailsAtOnce, and says so in the words that whoever saves such an
// address reads: no try will make it a public one. What may be over by the next try is tried again,
// a name that can't be looked up too.
func TestAStepToARefusedAddressFailsAtOnce(t *testing.T) { // ACT-AC12, ACT-AC49, E4, E14
	t.Parallel()
	g := newGuarded(t)
	g.Client.Timeout = 2 * time.Second // of one that never answers
	all := failures(g)
	does := func(g *guarded, address string) steps.Outcome {
		form, sub := message(address, "")
		return g.Do(t.Context(), store.Run{ID: "r1", Kind: store.StepWebhook, Target: address}, steps.Message{Form: form, Submission: sub})
	}
	for what, want := range map[string]steps.Is{
		"a refused number":            steps.Refused,
		"a refused name":              steps.Refused,
		"a name with both":            steps.Refused,
		"the service's own":           steps.Refused,
		"sent on to a refused one":    steps.Refused,
		"404":                         steps.Refused,
		"an unknown name":             steps.Failed,
		"a name without any address":  steps.Failed,
		"a closed port":               steps.Failed,
		"sent on to a closed port":    steps.Failed,
		"no answer in time":           steps.Failed,
		"500":                         steps.Failed,
		"a certificate nobody trusts": steps.Failed,
	} {
		f, there := all[what]
		if !there {
			t.Fatalf("%q is no failure any more, so this tests nothing", what)
		}
		g.Forget()
		out := does(g, f.address)
		if out.Is != want || out.Err == nil {
			t.Errorf("E4 a step to %s ends as %+v, want %v and why", what, out, want)
		}
		if refused := f.logged == ""; refused != (out.Said == reach.ErrRefused.Error()) {
			t.Errorf("E14 a step to %s says %q, want %q of those that are refused and of no other", what, out.Said, reach.ErrRefused)
		}
		if went := g.Reached(); f.logged == "" && slices.ContainsFunc(went, func(to string) bool { return !strings.HasPrefix(to, outside+":") }) {
			t.Errorf("E14 a step to %s went to %q", what, went)
		}
		for _, word := range []string{"zz", ".example", "10.0.0.5", outside, ownAddress, "://"} {
			if strings.Contains(out.Said, word) || out.Err != nil && strings.Contains(out.Err.Error(), word) {
				t.Errorf("ACT-R5 a step to %s says %q, %v, which has %q in it", what, out.Said, out.Err, word)
			}
		}
	}

	noResolver := newGuarded(t)
	noResolver.Sender = webhook.NewGuardedSender(reach.Guard{Here: func() ([]net.Addr, error) { return nil, nil }, Connect: noResolver.Connect,
		Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			return nil, &net.DNSError{Err: "server misbehaving", Name: host, Server: "192.0.2.53:53", IsTemporary: true}
		}})
	unread := newGuardedWith(t, func() ([]net.Addr, error) { return nil, errors.New("zz no such interface") })
	unread.Name("hook.example", outside)
	for what, g := range map[string]*guarded{"while no name can be looked up": noResolver, "while the service's own addresses can't be read": unread} {
		if out := does(g, theirs("hook.example")); out.Is != steps.Failed || out.Said == reach.ErrRefused.Error() || len(g.Reached()) > 0 {
			t.Errorf("E4 a step %s ends as %+v and went to %q, want it to be tried again", what, out, g.Reached())
		}
	}
}

// TestAProxyOfTheEnvironmentIsNotUsedByTheGuard, or only the proxy's address would be
// checked. An install goes through it, as before. What the environment says is read once
// in a process, so this one is in a process of its own.
func TestAProxyOfTheEnvironmentIsNotUsedByTheGuard(t *testing.T) { // ORG-AC28, ORG-AC29
	if !ownprocess.Is(t) {
		return
	}
	var got asked
	proxy := httptest.NewServer(got.then(nil))
	defer proxy.Close()
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(name, proxy.URL)
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	if err := webhook.NewSender().Send(message(theirs("hook.example"), "generic")); err != nil || len(got.all()) != 1 {
		t.Fatalf("ORG-AC29 an install says %v, and its proxy was asked %d times, want once", err, len(got.all()))
	}

	g := newGuarded(t)
	g.ServeEveryone(takesIt)
	g.Name("hook.example", outside)
	g.delivers("beside a proxy", theirs("hook.example"), outside+":80")
	g.refuses("beside a proxy", theirs("10.0.0.5"))
	g.Forget()
	if err := g.send("https://hook.example/"); err == nil || !slices.Equal(g.Reached(), []string{outside + ":443"}) {
		t.Errorf("ORG-AC28 over https it says %v and went to %q, want to %s:443 alone", err, g.Reached(), outside)
	}
}

// TestAnInstallsWebhookIsNotGuarded: a program in the home network gets it, a failure
// gives its reason, and the sender itself writes nothing to the log. It is not parallel,
// since the log is one for the whole program.
func TestAnInstallsWebhookIsNotGuarded(t *testing.T) { // ORG-AC29, ORG-R18
	logged := ownprocess.LogOf(t)
	var got asked
	srv := httptest.NewServer(got.then(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	closed := httptest.NewServer(nil)
	closed.Close()
	for what, tt := range map[string]struct{ address, says string }{
		"a program at home": {srv.URL, ""},
		"404":               {srv.URL + "/gone", "send webhook: status 404"},
		"nobody is there":   {closed.URL, "send webhook: connection refused"},
	} {
		err := webhook.NewSender().Send(message(tt.address, "generic"))
		if said := fmt.Sprint(err); said != cmp.Or(tt.says, "<nil>") {
			t.Errorf("ORG-AC29 %s: it says %q, want %q", what, said, tt.says)
		}
	}
	if n := len(got.all()); n != 2 {
		t.Errorf("ORG-AC29 the program at home was asked %d times, want 2", n)
	}
	if logged.String() != "" {
		t.Errorf("ORG-AC29 the sender wrote to the log: %q", logged)
	}
}

// TestNothingIsSentWhileTheComputersAddressesCantBeRead: which address is its own is not
// known then. It is not parallel, since the log is one for the whole program.
func TestNothingIsSentWhileTheComputersAddressesCantBeRead(t *testing.T) { // ORG-AC28, L1
	logged := ownprocess.LogOf(t)
	for what, here := range map[string]func() ([]net.Addr, error){
		"an error":               func() ([]net.Addr, error) { return nil, errors.New("zz no cards at 10.0.0.5") },
		"an error, with some":    func() ([]net.Addr, error) { return ownnet.Cards("127.0.0.1/8"), errors.New("zz") },
		"one without an address": func() ([]net.Addr, error) { return []net.Addr{&net.IPNet{}}, nil },
		"one of another kind":    func() ([]net.Addr, error) { return []net.Addr{&net.UnixAddr{Name: "zz", Net: "unix"}}, nil },
	} {
		t.Run(what, func(t *testing.T) {
			now := here
			g := newGuardedWith(t, func() ([]net.Addr, error) { return now() })
			g.ServeEveryone(takesIt)
			g.refuses("a public address", theirs(outside))
			logged.Reset()
			told := g.send(theirs(outside))
			log := logged.String()
			if !strings.Contains(log, "could not be read") || strings.Contains(log, "zz") || strings.Contains(log, outside) || strings.Contains(log, "10.0.0.5") {
				t.Errorf("ORG-AC28 the log says %q, want that the computer's addresses could not be read, and no address", log)
			}
			if refused := g.send(theirs("10.0.0.5")); told == nil || refused == nil || told.Error() != refused.Error() {
				t.Errorf("ORG-AC28 it says %v, and of an inside address %v, want one sentence", told, refused)
			}
			now = func() ([]net.Addr, error) { return ownnet.Cards("127.0.0.1/8"), nil }
			g.delivers("when they can be read again", theirs(outside), outside+":80")
		})
	}
}
