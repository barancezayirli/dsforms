package hosted

import (
	"maps"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
)

// TestWhatAPageHasNamedGoesWithItsDay, in the round of the night, and whoever read it with it:
// else the memory keeps everybody who ever looked at a price.
func TestWhatAPageHasNamedGoesWithItsDay(t *testing.T) { // PAY-R9, strict review of T22, 8
	t.Parallel()
	p := newAsking(t).pages
	b := NewBackground(BackgroundOptions{Main: p.main.Main, Work: p.work, Now: p.now,
		Orgs: orgs.New(orgs.Options{Dir: t.TempDir(), Limits: orgs.Limits{Open: 2, Connections: 1}, Now: p.now, Work: p.work, IDs: func() ([]string, error) { return nil, nil }})})
	past, to := b.now().Add(-time.Hour), b.now().Add(24*time.Hour)
	b.mu.Lock()
	b.paying.named = map[string]map[string]time.Time{
		"zz-one/zz-ada": {"price_small": past, "price_mail": past},
		"zz-one/zz-mia": {"price_small": past, "price_big": to},
		"zz-two/zz-ada": {"price_big": to},
	}
	b.mu.Unlock()
	b.Round(t.Context())
	b.mu.Lock()
	defer b.mu.Unlock()
	want := map[string]map[string]time.Time{"zz-one/zz-mia": {"price_big": to}, "zz-two/zz-ada": {"price_big": to}}
	if !maps.EqualFunc(b.paying.named, want, maps.Equal) {
		t.Errorf("after the night the prices that were named are %v, want %v", b.paying.named, want)
	}
}
