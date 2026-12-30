package handler

import (
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// OverviewStore is what the dashboard needs from storage.
//
// Read-only by construction: every method is a query, so the dashboard cannot
// mutate anything even by mistake.
type OverviewStore interface {
	AddressRules(forms []string) (map[string]fields.Rules, error)
	HeldSince(days int, forms access.FormScope) (held, total int, err error)
	ListWaitlists() ([]store.WaitlistSummary, error)
	PerFormStats(forms access.FormScope) ([]store.FormStats, error)
	RecentSubmissions(n int) ([]store.RecentSubmission, error)
	SubmissionsPerDay(days int, forms access.FormScope) ([]store.DayCounts, error)
	TopSpamSignals(days int, forms access.FormScope) ([]store.SignalTally, error)
	Tally(month string) (store.Tally, error)
	Waiting(forms access.FormScope) ([]store.WaitingDay, error)
}

// OverviewHandler renders the admin home: what arrived, what is waiting, and
// what got blocked, in one view. Before this the landing page was the forms
// list, which answered none of those questions.
type OverviewHandler struct {
	Base
	Store OverviewStore

	// Limiter is read for the rate-limit panel. It is in-process and resets on
	// restart; the panel's copy says so rather than implying persistence that
	// does not exist.
	Limiter *ratelimit.Limiter

	RateBurst     int
	RatePerMinute int
}

// dash is what a number that can't be read is shown as. Never 0: that is a
// claim.
const dash = "—"

// figure is a number on a page that may not have been read.
type figure int

// unknownFigure is a figure that could not be read.
const unknownFigure figure = -1

// String is the number, or the dash.
func (f figure) String() string {
	if f == unknownFigure {
		return dash
	}
	return sender.Count(int(f))
}

// shown is n as a page shows it, or the dash when it was not read.
func shown(n int, read bool) string {
	if !read {
		return dash
	}
	return sender.Count(n)
}

// kpi is one of the four headline numbers, as the number part takes it.
type kpi struct {
	Label  string
	Value  string
	Delta  string
	Sub    string
	Accent bool
	Link   string // where Sub leads; no number of Overview has one
}

// period is one choice of the range switcher.
type period struct {
	Days   int
	Picked bool
}

// signalBar is one row of the "Top spam signals" panel.
type signalBar struct {
	Label   string
	Icon    string
	Hits    int
	Weight  int
	Percent int
}

// formRow is one row of the "By form" table.
type formRow struct {
	store.FormStats
	ReadRate int
}

// recentRow is one entry in the activity feed.
type recentRow struct {
	store.RecentSubmission
	Name    string
	Initial string
	Preview string
	Age     string
}

type overviewData struct {
	PageData
	Greeting string
	Summary  string
	Range    int
	Periods  []period

	// FirstDay is a new install: there is neither a form nor a waitlist, and
	// both were read.
	FirstDay bool
	// What was read. A panel says "nothing" only when it knows that.
	SignalsRead, FormsRead, RecentRead bool

	KPIs []kpi

	Bars       []Bar
	BarWidth   float64
	Grid       []Grid
	TickLabels []string

	Signals   []signalBar
	Forms     []formRow
	Recent    []recentRow
	Activity  []ratelimit.Activity
	RateLabel string
	Waits     map[string]any // what waits, of the whole organization
}

// ranges are the periods the header switcher offers.
var overviewRanges = []int{7, 30, 90}

// Page renders the overview.
func (h *OverviewHandler) Page(w http.ResponseWriter, r *http.Request) {
	days := 30
	if v := r.URL.Query().Get("range"); v != "" {
		for _, allowed := range overviewRanges {
			if v == itoa(allowed) {
				days = allowed
			}
		}
	}

	data := overviewData{
		PageData: h.Shell(w, r, "Home", "home"),
		Range:    days,
		BarWidth: BarWidth(),
	}
	for _, p := range overviewRanges {
		data.Periods = append(data.Periods, period{Days: p, Picked: p == days})
	}
	data.Greeting = greeting(time.Now()) + ", " + data.CurrentUser.Username
	// Shell has said by now whether the counts of the menu were read.
	navRead := !data.Degraded
	failed := func(what string, err error) bool {
		if err == nil {
			return false
		}
		log.Printf("overview: %s: %v", what, err)
		data.Degraded = true
		return true
	}

	series, err := h.Store.SubmissionsPerDay(days, access.AllForms())
	seriesRead := !failed("submissions per day", err)
	accepted := make([]int, 0, len(series))
	held := make([]int, 0, len(series))
	maxTotal, totalAccepted := 0, 0
	for _, d := range series {
		accepted = append(accepted, d.Accepted)
		held = append(held, d.Held)
		totalAccepted += d.Accepted
		maxTotal = max(maxTotal, d.Accepted+d.Held)
	}
	if seriesRead {
		data.Bars = StackedBars(accepted, held, ChartWidth, ChartHeight)
		data.BarWidth = barWidthFor(len(data.Bars), ChartWidth)
		data.Grid = GridLines(maxTotal)
		data.TickLabels = tickLabels(series)
	}

	// The previous window of the same length, so the delta is a comparison
	// rather than a number floating on its own.
	prev, err := h.Store.SubmissionsPerDay(days*2, access.AllForms())
	prevRead := !failed("previous window", err)
	prevAccepted := 0
	if len(prev) >= days {
		for _, d := range prev[:len(prev)-days] {
			prevAccepted += d.Accepted
		}
	}
	change := dash
	if seriesRead && prevRead {
		change = deltaLabel(totalAccepted, prevAccepted)
	}

	heldRecent, trafficRecent, err := h.Store.HeldSince(days, access.AllForms())
	heldRead := !failed("held since", err)
	share := dash
	if heldRead {
		share = itoa(Percent(heldRecent, trafficRecent)) + "%"
	}

	nav := data.Nav
	data.KPIs = []kpi{
		{
			Label: "Submissions",
			Value: shown(totalAccepted, seriesRead),
			Delta: change,
			Sub:   "vs. " + shown(prevAccepted, prevRead) + " previous " + itoa(days) + "d",
		},
		{
			Label:  "Unread",
			Value:  shown(nav.Unread, navRead),
			Accent: navRead && nav.Unread > 0,
			Sub:    "across every form",
		},
		{
			Label: "Spam held",
			Value: shown(heldRecent, heldRead),
			Delta: share,
			Sub:   shown(nav.Held, navRead) + " awaiting review",
		},
		{
			Label: "Waitlist",
			Value: shown(nav.Waitlist, navRead),
			Sub:   "signups across every list",
		},
	}

	tallies, err := h.Store.TopSpamSignals(days, access.AllForms())
	if data.SignalsRead = !failed("top signals", err); data.SignalsRead {
		maxHits := 0
		for _, t := range tallies {
			maxHits = max(maxHits, t.Hits)
		}
		for _, t := range tallies {
			p := Percent(t.Hits, maxHits)
			data.Signals = append(data.Signals, signalBar{
				Label: screen.RuleLabel(t.Check), Icon: RuleIcon(t.Check),
				Hits: t.Hits, Weight: t.Weight, Percent: p,
			})
		}
	}

	stats, err := h.Store.PerFormStats(access.AllForms())
	if data.FormsRead = !failed("per-form stats", err); data.FormsRead {
		for _, st := range stats {
			data.Forms = append(data.Forms, formRow{
				FormStats: st,
				ReadRate:  Percent(st.Read, st.Received),
			})
		}
	}
	if data.FormsRead && len(data.Forms) == 0 {
		// A waitlist without a form is in use too.
		waitlists, err := h.Store.ListWaitlists()
		data.FirstDay = !failed("waitlists", err) && len(waitlists) == 0
	}

	recent, err := h.Store.RecentSubmissions(5)
	if data.RecentRead = !failed("recent", err); data.RecentRead {
		forms := make([]string, len(recent))
		for i, rs := range recent {
			forms[i] = rs.FormID
		}
		rules, err := h.Store.AddressRules(forms)
		data.Degraded = logged("overview: the fields of the forms", err) || data.Degraded
		for _, rs := range recent {
			who := rules[rs.FormID].Writer(rs.Data)
			name := who.Label()
			data.Recent = append(data.Recent, recentRow{
				RecentSubmission: rs,
				Name:             name,
				Initial:          Initial(name),
				Preview:          who.Preview(),
				Age:              Age(rs.CreatedAt),
			})
		}
	}

	waiting, err := h.whatWaits(h.Store.Waiting, access.AllForms())
	failed("waiting", err)
	waits, whole := h.waits(r, h.Store.Tally, waiting, nil)
	data.Waits, data.Degraded = waits, data.Degraded || !whole

	if h.Limiter != nil {
		data.Activity = h.Limiter.Snapshot(5)
	}
	data.RateLabel = sender.Count(h.RateBurst) + " burst · " + sender.Count(h.RatePerMinute) + " / min"

	data.Summary = plural(len(data.Forms), "form")
	if !data.FormsRead {
		data.Summary = dash + " forms"
	}
	if !h.Hosted {
		data.Summary += " on this instance"
	}
	switch {
	case !navRead:
		data.Summary += " · " + dash + " submissions held in quarantine"
	case nav.Held > 0:
		data.Summary += " · " + plural(nav.Held, "submission") + " held in quarantine"
	}
	if data.FirstDay {
		data.Summary = "" // there is nothing to count yet
	}

	h.Render(w, "home.html", data)
}

// greeting picks a time-of-day salutation from the server's clock.
func greeting(t time.Time) string {
	switch h := t.Hour(); {
	case h < 12:
		return "Good morning"
	case h < 18:
		return "Good afternoon"
	default:
		return "Good evening"
	}
}

// deltaLabel renders a period-over-period change, or "—" when there is no
// previous period to compare against. Showing "+100%" for a first week would be
// arithmetic rather than information. "0%" says that nothing changed, so a
// change too small for a whole per cent says "<1%".
func deltaLabel(now, prev int) string {
	if prev == 0 {
		return dash
	}
	diff := now - prev
	sign := "+"
	if diff < 0 {
		sign = "-"
	}
	switch by := Percent(max(diff, -diff), prev); {
	case diff == 0:
		return "0%"
	case by == 0:
		return "<1%"
	default:
		return sign + sender.Count(by) + "%"
	}
}

// tickLabels picks five evenly-spaced date labels for the chart's x axis.
func tickLabels(series []store.DayCounts) []string {
	if len(series) == 0 {
		return nil
	}
	const ticks = 5
	out := make([]string, 0, ticks)
	for i := 0; i < ticks; i++ {
		idx := i * (len(series) - 1) / (ticks - 1)
		out = append(out, series[idx].Day.Format("Jan 2"))
	}
	return out
}
