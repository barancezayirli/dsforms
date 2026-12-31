package main

// What the hosted service tells OpenPanel of what people do (internal/usage), wired to the parts
// that see it: the main database for the steps, the accounts for a sign-up, the website for visits.

import (
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/website"
)

var _ handler.FirstMessages = (*ofservice.Limits)(nil) // or no first message would be told

// countsSteps makes the Counting of the service, and has it told of each step and each sign-up.
func countsSteps(d hostedDeps, clock func() time.Time, options *ofservice.Options) ofservice.Counting {
	counting := ofservice.NewCounting(d.cfg.Hosted.OpenPanelURL, d.cfg.Hosted.OpenPanelID, d.cfg.Hosted.OpenPanelSecret, d.work, clock)
	d.main.Stepped = counting.Stepped
	options.Counted = counting.Account
	return counting
}

// countsVisits has the website tell of each page that is opened, and leave out whoever said no.
func countsVisits(site *website.Site, counting ofservice.Counting, baseURL string) {
	site.Pause = ofservice.PauseCookie
	site.Seen = func(r *http.Request) { counting.Visit(r, strings.TrimRight(baseURL, "/")) }
}
