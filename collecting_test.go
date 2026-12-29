package main

import (
	"net/http"
	"os"
	"regexp"
	"runtime/metrics"
	"strconv"
	"testing"
)

// collection is what Go says of each time it collects (GODEBUG=gctrace=1): how much memory was
// still in use after it, by how much it lets the program grow before the next, and what else
// that growth is a part of. All in MB, rounded.
var collection = regexp.MustCompile(`(?m)^gc \d+ @.* \d+->\d+->(\d+) MB, (\d+) MB goal, (\d+) MB stacks, (\d+) MB globals`)

// TestTheServiceCollectsItsMemorySooner: it holds hundreds of databases open, and what it no
// longer uses is kept as long as Go lets it grow. Whoever set GOGC decided that for themselves,
// and Go's own number is a decision too. It is the program itself that is asked, each time in a
// process of its own: nothing of these tests runs with another setting.
func TestTheServiceCollectsItsMemorySooner(t *testing.T) { // E12
	t.Parallel()
	built := forAnyFolder(t)
	for what, tc := range map[string]struct {
		hosted  bool
		set     []string
		percent int
	}{
		"the service":                          {hosted: true, percent: 50},
		"the service with an empty GOGC":       {hosted: true, set: []string{"GOGC="}, percent: 50},
		"the service with Go's own number set": {hosted: true, set: []string{"GOGC=100"}, percent: 100},
		"the service with more set":            {hosted: true, set: []string{"GOGC=200"}, percent: 200},
		"the service with less set":            {hosted: true, set: []string{"GOGC=25"}, percent: 25},
		"an install":                           {percent: 100},
		"an install with less set":             {set: []string{"GOGC=25"}, percent: 25},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			if tc.hosted {
				p.last = p.hosting()
			} else {
				p = p.set("mine.db")
			}
			p.last = append(append(p.last, "GODEBUG=gctrace=1"), tc.set...)
			// What Go says is rounded to a MB, of about twenty.
			if got := p.growsBy(t); got < tc.percent*2/3 || got > tc.percent*3/2 {
				t.Errorf("E12 %s grows by %d percent before it collects, want %d", what, got, tc.percent)
			}
		})
	}
}

// growsBy runs the program, asks it for pages, and says by how many percent it lets its memory
// grow before it collects: the last that it said.
func (p *program) growsBy(t *testing.T) (percent int) {
	t.Helper()
	site := p.start(t)
	for range 600 {
		resp, err := http.Get(site + "/admin/login")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("the page to sign in answers %d, want 200", resp.StatusCode)
		}
	}
	said := p.logged()
	all := collection.FindAllStringSubmatch(said, -1)
	if len(all) < 2 {
		t.Fatalf("it collected %d times, want at least 2 to compare. It said:\n%s", len(all), said)
	}
	mb := func(collected []string, n int) int {
		v, err := strconv.Atoi(collected[n])
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	before, last := all[len(all)-2], all[len(all)-1]
	held := mb(before, 1)
	return (mb(last, 2) - held) * 100 / (held + mb(last, 3) + mb(last, 4))
}

// TestAServiceInsideATestLeavesItsProcessAsItWas: the setting is one for the whole process, so
// it belongs to the start of the program and not to a service that a test makes in its own.
func TestAServiceInsideATestLeavesItsProcessAsItWas(t *testing.T) { // E12
	want := uint64(100)
	if set, err := strconv.ParseUint(os.Getenv("GOGC"), 10, 64); err == nil {
		want = set
	}
	theService(t, nil)
	by := []metrics.Sample{{Name: "/gc/gogc:percent"}}
	metrics.Read(by)
	if got := by[0].Value.Uint64(); got != want {
		t.Errorf("E12 the tests grow by %d percent before they collect, want %d as they began", got, want)
	}
}
