package webhook

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// A step to Slack, to Discord and to a webhook (T32 of phase 4; ACT-AC8, ACT-AC12, E4 to E6).

// inbox is an address that keeps what it is sent and answers as a test says.
type inbox struct {
	url    string
	mu     sync.Mutex
	bodies []string
	runs   []string
}

func anInbox(t *testing.T, answer http.HandlerFunc) *inbox {
	t.Helper()
	in := new(inbox)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		in.mu.Lock()
		in.bodies, in.runs = append(in.bodies, string(body)), append(in.runs, r.Header.Get("Formward-Run"))
		in.mu.Unlock()
		if answer != nil {
			answer(w, r)
		}
	}))
	t.Cleanup(site.Close)
	in.url = site.URL + "/zz-secret"
	return in
}

var told = steps.Message{Form: store.Form{ID: "f1", Name: "Contact"}, Submission: store.Submission{ID: "m1", FormID: "f1",
	Data: map[string]string{"name": "Jane", "message": "A price, please"}, CreatedAt: time.Date(2027, 3, 15, 9, 0, 0, 0, time.UTC)}}

func TestAStepSendsWhatTheFormDidBefore(t *testing.T) { // ACT-AC8, ACT-R4
	t.Parallel()
	for kind, format := range map[store.StepKind]string{store.StepSlack: "slack", store.StepDiscord: "discord", store.StepWebhook: "generic"} {
		in := anInbox(t, nil)
		s := NewSender()
		before := told.Form
		before.WebhookURL, before.WebhookFormat = in.url, format
		if err := s.Send(before, told.Submission); err != nil {
			t.Fatal(err)
		}
		// The form says something else by now: the run alone decides where it goes, and how.
		m := told
		m.Form.WebhookURL, m.Form.WebhookFormat = "http://127.0.0.1:1/zz-other", "slack"
		if out := s.Do(t.Context(), store.Run{ID: "r1", Kind: kind, Target: in.url}, m); out.Is != steps.Done || out.Said == "" {
			t.Errorf("ACT-AC8 %s ends as %+v, want done, with a sentence", kind, out)
		}
		if len(in.bodies) != 2 || in.bodies[0] != in.bodies[1] {
			t.Errorf("ACT-AC8 %s was sent %q; want twice the same", kind, in.bodies)
		}
	}
}

// TestEveryTryOfARunHasOneNumber: so whoever gets a webhook twice can tell.
func TestEveryTryOfARunHasOneNumber(t *testing.T) { // ACT-AC14, E5, E6
	t.Parallel()
	in := anInbox(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	s := NewSender()
	for _, run := range []string{"r1", "r1", "r2"} {
		s.Do(t.Context(), store.Run{ID: run, Kind: store.StepWebhook, Target: in.url, Tries: len(in.runs) + 1}, told)
	}
	if got := fmt.Sprint(in.runs); got != "[r1 r1 r2]" {
		t.Errorf("ACT-AC14 the tries have the numbers %s, want [r1 r1 r2]", got)
	}
}

// TestWhichAnswersAreTriedAgain: an address that is gone and a key that is refused are not.
func TestWhichAnswersAreTriedAgain(t *testing.T) { // ACT-AC12, E4
	t.Parallel()
	says := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, "zz-words of a stranger")
		}
	}
	for name, tc := range map[string]struct {
		answer http.HandlerFunc
		want   steps.Is
	}{
		"taken":                 {says(200), steps.Done},
		"taken, without a word": {says(204), steps.Done},
		"not allowed":           {says(401), steps.Refused},
		"forbidden":             {says(403), steps.Refused},
		"not there":             {says(404), steps.Refused},
		"gone":                  {says(410), steps.Refused},
		"it took too long":      {says(408), steps.Failed},
		"too many":              {says(429), steps.Failed},
		"broken":                {says(500), steps.Failed},
		"away":                  {says(503), steps.Failed},
		"it hangs up":           {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, steps.Failed},
	} {
		for _, kind := range []store.StepKind{store.StepSlack, store.StepWebhook} {
			t.Run(fmt.Sprint(name, ", ", kind), func(t *testing.T) {
				t.Parallel()
				in := anInbox(t, tc.answer)
				out := NewSender().Do(t.Context(), store.Run{ID: "r1", Kind: kind, Target: in.url}, told)
				if out.Is != tc.want || out.Said == "" {
					t.Errorf("ACT-AC12 it ends as %+v, want %v, with a sentence", out, tc.want)
				}
				for _, never := range []string{"zz-secret", "zz-words", strings.TrimPrefix(in.url, "http://")} {
					if strings.Contains(out.Said, never) {
						t.Errorf("ACT-R5 it says %q, which has %q in it", out.Said, never)
					}
				}
			})
		}
	}
	t.Run("nobody is there", func(t *testing.T) {
		t.Parallel()
		site := httptest.NewServer(nil)
		site.Close()
		if out := NewSender().Do(t.Context(), store.Run{ID: "r1", Kind: store.StepWebhook, Target: site.URL}, told); out.Is != steps.Failed {
			t.Errorf("ACT-AC12 it ends as %+v, want to be tried again", out)
		}
	})
}

// TestAStepThatIsCutOffEnds: at a stop, or when its time is up, it doesn't go on.
func TestAStepThatIsCutOffEnds(t *testing.T) { // ACT-AC5, ACT-AC14
	t.Parallel()
	came := make(chan struct{})
	ends := make(chan struct{})
	in := anInbox(t, func(http.ResponseWriter, *http.Request) { close(came); <-ends })
	defer close(ends)
	ctx, stop := context.WithCancel(t.Context())
	go func() { <-came; stop() }()
	if out := NewSender().Do(ctx, store.Run{ID: "r1", Kind: store.StepWebhook, Target: in.url}, told); out.Is != steps.Failed {
		t.Errorf("ACT-AC14 it ends as %+v, want one that did not work", out)
	}
	if ctx.Err() == nil {
		t.Error("ACT-AC14 it ended before it was cut off")
	}
}
