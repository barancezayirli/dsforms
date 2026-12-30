package mcpserver

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A call to tag ends (T53): when it is given up, and when it has had its time.

// tagging is a store that says after each tag that one more was put.
type tagging struct {
	*store.Store
	then func(put int)
	put  *atomic.Int32
}

func (s tagging) Tag(id, name string, byAgent bool, now time.Time) (bool, error) {
	added, err := s.Store.Tag(id, name, byAgent, now)
	s.then(int(s.put.Add(1)))
	return added, err
}

type toldOf struct{ ids []string }

func (r *toldOf) Tagged(ids []string) { r.ids = append(r.ids, ids...) }

func TestACallToTagEnds(t *testing.T) { // TAG-AC7
	t.Parallel()
	start := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	for why, ends := range map[string]func(givesUp context.CancelFunc, later *atomic.Int64){
		"it is given up":  func(givesUp context.CancelFunc, _ *atomic.Int64) { givesUp() },
		"it has had 30 s": func(_ context.CancelFunc, later *atomic.Int64) { later.Store(int64(longestTagging)) },
	} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()
			h := twoForms(t, "tag")
			ids := numbered(5)
			h.takes(t, "mine", start, ids...)
			ctx, givesUp := context.WithCancel(context.Background())
			defer givesUp()
			var later atomic.Int64
			runner := &toldOf{}
			h.server.opts.Runner = runner
			h.server.opts.Now = func() time.Time { return start.Add(time.Duration(later.Load())) }
			h.server.store = tagging{h.store, func(put int) {
				if put == 2 {
					ends(givesUp, &later)
				}
			}, new(atomic.Int32)}
			req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{
				Scopes: []string{"tag"}, Extra: map[string]any{FormsKey: FormAccess{All: true}},
			}}}
			out, failed := h.server.tag(ctx, req, tagSubmissionsIn{SubmissionIDs: ids, Tag: "Lead"})
			if !failed || out.Changed != 2 || len(out.Results) != len(ids) {
				t.Fatalf("TAG-AC7 %s: failed %v, %+v; want an error with a row for each, and 2 changed", why, failed, out)
			}
			for i, row := range out.Results {
				done := i < 2
				if row.SubmissionID != ids[i] || row.OK != done || (row.Message == "Not tried. Call again for this one.") == done || (h.tagsOn(t, ids[i]) != nil) != done {
					t.Errorf("TAG-AC7 %s: row %d is %+v, and it has %q", why, i, row, h.tagsOn(t, ids[i]))
				}
			}
			if !slices.Equal(runner.ids, ids[:2]) {
				t.Errorf("TAG-AC7 %s: the runner is told of %q, want those that were done", why, runner.ids)
			}
		})
	}
}

func TestANameIsCutBetweenSigns(t *testing.T) { // T58
	t.Parallel()
	// The letter and its mark are the last that fits and the first that does not.
	name := strings.Repeat("a", 9) + "e\u0301"
	if got := truncate(name, 10); got != strings.Repeat("a", 9) {
		t.Errorf("T58 %+q cut at 10 is %+q, want the letter gone with its mark", name, got)
	}
}
