package hosted

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// TestThePlansPageWorksOutOnceWhomToAskAndWhatHelps: the page itself and its box of what waits say
// the same of who can change the plan and which plan has more, and it is read once for both.
func TestThePlansPageWorksOutOnceWhomToAskAndWhatHelps(t *testing.T) { // ORG-AC17, ORG-AC23, PAY-AC40, PAY-R23
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 3, 4))
	o.sellsBigger(true)
	o.a.Sells = true
	o.waits("2026-12-20", 5)
	q := dbfail.Watch(t, o.main.DB())
	var code int
	var body string
	q.During(nil, func() { code, body = o.ask("GET", o.at("/plan"), nil) })
	words := readable(mainOf.FindString(body))
	// The way to the plans stands in the box alone, and only where one that is sold has more.
	if code != 200 || !strings.Contains(words, "5 messages are waiting") || !strings.Contains(words, "See plans") {
		t.Fatalf("PAY-AC40 the plan's page (%d) has no box of what waits that leads to the plans: %s", code, words)
	}
	for what, reads := range map[string]string{
		"whom to ask": "internal/service.(*Main).Members ",
		"what helps":  "internal/service.(*Main).WithEachPlan ",
	} {
		n := 0
		for _, who := range q.Who() {
			if strings.HasPrefix(who, reads) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("PAY-R23 %s is read %d times, want once:\n%s", what, n, strings.Join(q.Who(), "\n"))
		}
	}
}
