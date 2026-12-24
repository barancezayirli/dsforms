package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Each open organization of the hosted service has servers of its own, and hundreds are open at
// once (design E12): none may cost anything before an agent asks, nor much after.

// asksFor is a request with a token of these rights, as the endpoint's middleware leaves it.
func asksFor(t *testing.T, scopes Scopes, formBound bool) (r *http.Request) {
	t.Helper()
	verify := func(context.Context, string, *http.Request) (*auth.TokenInfo, error) {
		return &auth.TokenInfo{Scopes: scopes.Strings(), UserID: "ada", Extra: map[string]any{FormsKey: FormAccess{All: !formBound, IDs: []string{"f1"}}}}, nil
	}
	let := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})
	asks := httptest.NewRequest("POST", "/mcp", nil)
	asks.Header.Set("Authorization", "Bearer "+testToken)
	let(http.HandlerFunc(func(_ http.ResponseWriter, in *http.Request) { r = in })).ServeHTTP(httptest.NewRecorder(), asks)
	if r == nil {
		t.Fatal("the request was not let in")
	}
	return r
}

// TestNothingIsBuiltUntilAnAgentAsks: all servers together cost less than a single one that is
// built. It stands alone, since it counts what the whole process allocates.
func TestNothingIsBuiltUntilAnAgentAsks(t *testing.T) { // ORG-AC30, E12
	one := New(nil, "test", Options{})
	single := testing.AllocsPerRun(5, func() { one.build(AllScopes, false) })
	all := testing.AllocsPerRun(5, func() { New(nil, "test", Options{}) })
	if all >= single {
		t.Errorf("E12 with nobody asking the servers of one organization cost %v allocations, and building one costs %v: want less", all, single)
	}
}

// TestEachSetOfRightsHasOneServer: whoever asks first, and however many ask at once.
func TestEachSetOfRightsHasOneServer(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	s := New(nil, "test", Options{})
	of := map[*mcp.Server]string{}
	for _, scopes := range scopeSubsets() {
		for _, formBound := range []bool{false, true} {
			key, r := serverKey(scopes, formBound), asksFor(t, scopes, formBound)
			got, together := make([]*mcp.Server, 16), make(chan struct{})
			var all sync.WaitGroup
			for n := range got {
				all.Go(func() {
					<-together
					got[n] = s.serverFor(r)
				})
			}
			close(together)
			all.Wait()
			if got[0] == nil {
				t.Fatalf("a token with the rights %q has no server", key)
			}
			for _, other := range append(got, s.serverFor(r)) {
				if other != got[0] {
					t.Fatalf("E12 two that ask at once with the rights %q have two servers", key)
				}
			}
			if before, there := of[got[0]]; there {
				t.Errorf("the rights %q and %q have the same server", before, key)
			}
			of[got[0]] = key
		}
	}
}

// eachMayKeep is how much memory the servers of one organization may keep once an agent asked
// with every right: a twentieth of what design E12 leaves each of 500 (500 MB together).
const eachMayKeep = 50 << 10

// TestTheServersOfManyShareWhatIsTheSame: the description of the tools is what is large, and it
// is the same for all. It stands alone, since it measures the memory of the whole process.
func TestTheServersOfManyShareWhatIsTheSame(t *testing.T) { // ORG-AC30, E12
	const many = 50
	r := asksFor(t, AllScopes, false)
	asked := func() *Server {
		s := New(nil, "test", Options{})
		if s.serverFor(r) == nil {
			t.Fatal("it has no server")
		}
		return s
	}
	inUse := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC() // what the first one found, and what waited for it
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	kept := []*Server{asked()} // what is shared is there from here on
	before := inUse()
	for range many {
		kept = append(kept, asked())
	}
	after := inUse()
	runtime.KeepAlive(kept)
	if each := (int64(after) - int64(before)) / many; each > eachMayKeep {
		t.Errorf("E12 each of %d organizations keeps %d KB for its agents, want at most %d", many, each>>10, eachMayKeep>>10)
	} else {
		t.Logf("each keeps %d bytes", each)
	}
}
