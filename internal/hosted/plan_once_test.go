package hosted

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// The plan's page works out whom to ask once, also where it has a box of what waits.
func TestThePlansPageAsksOnceWhatIsSold(t *testing.T) {
	t.Parallel()
	o := newTeam(t)
	o.on("2026-12-22T09:00:00Z")
	o.has("Small", small(5, 3, 1000))
	o.waits("2026-12-20", 5)
	asked := func() (n int) {
		q := dbfail.Watch(t, o.main.DB())
		q.During(func(int) bool { return false }, func() { o.planPage() })
		for _, who := range q.Who() {
			if strings.Contains(who, "(*Main).Members ") {
				n++
			}
		}
		return n
	}
	if n := asked(); n != 1 {
		t.Errorf("the members, which whom to ask goes by, are read %d times, want once", n)
	}
}
