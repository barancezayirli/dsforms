package handler

import (
	"net/http"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/weekly"
)

// usageStands is data whose usage data stands so.
type usageStands struct{ is weekly.State }

func (u usageStands) UsageData() (weekly.State, error) { return u.is, nil }
func (u usageStands) SendUsageData(bool) error         { return nil }

// TestTheDayOfTheLastReportHasItsYearOnceThatIsOver: "December 15" is this year's. The day is in UTC, as every day of a page.
func TestTheDayOfTheLastReportHasItsYearOnceThatIsOver(t *testing.T) { // LCH-AC8, settings.analytics.on, T70
	t.Parallel()
	s, err := store.New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	east := time.FixedZone("", 14*3600)
	this := time.Now().UTC().Year()
	was := strconv.Itoa(this - 1)
	for _, tt := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(this, time.January, 1, 0, 0, 0, 0, time.UTC), "last sent, January 1"},
		{time.Date(this-1, time.December, 31, 23, 59, 59, 0, time.UTC), "last sent, December 31, " + was},
		{time.Date(this, time.January, 1, 5, 0, 0, 0, east), "last sent, December 31, " + was},
		{time.Date(this-1, time.December, 15, 9, 30, 0, 0, time.UTC), "last sent, December 15, " + was},
		{time.Date(this-3, time.March, 2, 9, 30, 0, 0, time.UTC), "last sent, March 2, " + strconv.Itoa(this-3)},
	} {
		h := &UsageDataHandler{Store: usageStands{weekly.State{On: true, Sent: "{}", SentAt: tt.at, Tried: tt.at, Last: weekly.Arrived}},
			Base: Base{Nav: s, Everyone: roles.Everything(), SecretKey: testSecretKey, BaseURL: "https://forms.example", Templates: allTemplates(t)}}
		r := chi.NewRouter()
		r.With(auth.RequireAuth(s, "", nil)).Get("/admin/settings/usage", h.Page)
		w := doAdminRequest(t, s, r, http.MethodGet, "/admin/settings/usage", "")
		if w.Code != http.StatusOK {
			t.Fatalf("the page is answered %d", w.Code)
		}
		if got := regexp.MustCompile(`last sent[^<]*`).FindString(w.Body.String()); got != tt.want {
			t.Errorf("LCH-AC8 a report of %v is %q, want %q", tt.at, got, tt.want)
		}
	}
}
