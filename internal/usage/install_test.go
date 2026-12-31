package usage

import (
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/internal/weekly"
)

// The reports of installs on their way to OpenPanel (T70 of phase 6; LCH-R8, E16, E18): each is an event of nobody, and however many
// come they take no place from visits and steps.

var aReport = weekly.Report{Version: "4.0.0", Forms: 4, Messages: 214, Features: []weekly.Feature{weekly.Waitlists, weekly.Agents}}

// TestAReportIsAnEventOfNobody: it goes as from a server, without a number, so no visitor is counted for it, and two of one install are
// not known to be of one. What number OpenPanel gives back for it is nothing to us, and the log has no word of it.
func TestAReportIsAnEventOfNobody(t *testing.T) { // LCH-R8, LCH-R6, E18
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	const many = 20
	for range many {
		if !c.Install(aReport) {
			t.Fatal("E18 a report is not taken where nothing waits")
		}
		c.fence()
	}
	c.Install(weekly.Report{Version: "dev"})
	c.fence()
	all := c.came()
	if len(all) != many+1 {
		t.Fatalf("E18 of %d reports %d came", many+1, len(all))
	}
	c.allMayBeSent()
	for _, one := range all[:many] {
		if one.Name != "install_report" || one.Version != "4.0.0" || one.Forms != "4" || one.Messages != "214" || one.Features != "waitlists,agents" {
			t.Errorf("E18 a report is sent as %s", one.Body)
		}
		if one.Body != all[0].Body {
			t.Errorf("LCH-R6 two reports that say the same are not the same: %s and %s", one.Body, all[0].Body)
		}
	}
	if none := all[many]; none.Version != "dev" || none.Forms != "0" || none.Messages != "0" || none.Features != "" {
		t.Errorf("E18 the report of an install with nothing is sent as %s", none.Body)
	}
	if said.String() != "" {
		t.Errorf("E18 all were taken, and the log says %.400s", said)
	}
}

// TestReportsTakeNoPlaceFromVisits: while OpenPanel answers nothing, only a few wait, and at least 200 visits have room beside them.
// A visit that has room may never be put out by a report either.
func TestReportsTakeNoPlaceFromVisits(t *testing.T) { // LCH-R8, E16, E18
	t.Parallel()
	c := newCounts(t)
	letGo := c.panel.Holds(t)
	c.Step(SignedUp, numbered(0), "") // which is on its way, and is held up
	took := 0
	for range 1000 {
		if c.Install(aReport) {
			took++
		}
	}
	if took < 1 || took > 56 {
		t.Errorf("E18 of 1000 reports %d wait, want a few", took)
	}
	const visits = 200
	for n := range visits {
		c.Visit(someone(n), ourSite+"/pricing", "")
	}
	for range 1000 {
		c.Install(aReport)
	}
	letGo()
	c.fence()
	all := c.came()
	if n := len(slices.DeleteFunc(slices.Clone(all), func(one usagetest.Came) bool { return !one.IsVisit() })); n != visits {
		t.Errorf("E16 beside a flood of reports %d of %d visits were counted", n, visits)
	}
	// Once those are gone there is room again.
	if !c.Install(aReport) {
		t.Error("E18 after the flood no report is taken any more")
	}
}

// TestWithoutACounterAReportIsTaken, and nobody is told: the hosted service of a test, or one without OpenPanel.
func TestWithoutACounterAReportIsTaken(t *testing.T) { // LCH-R8, LCH-R16
	t.Parallel()
	var none *Counter
	if !none.Install(aReport) {
		t.Error("LCH-R16 without OpenPanel a report is not taken")
	}
}
