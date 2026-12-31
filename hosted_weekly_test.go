package main

import (
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/usage"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/internal/weekly"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Where the hosted service takes the usage data of installs (T70 of phase 6; LCH-R8, LCH-R6, E18). What a report may be is tested in
// internal/weekly, and how one goes to OpenPanel in internal/usage. Anybody on the internet can send something here: what is no
// report is refused, nobody can send many, and the address of whoever sent one is kept nowhere.

const aReport = "{\n  \"version\": \"4.0.0\",\n  \"forms\": 4,\n  \"messages\": 214,\n  \"features\": [\"waitlists\", \"agents\"]\n}"

// reports sends this from a program at ip, as an install does, with more heads by name and value in turn.
func reports(t *testing.T, to http.Handler, method, ip, body string, more ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, site+weekly.Path, strings.NewReader(body))
	heads := []string{"Content-Type", "application/json", "User-Agent", "Formward", "X-Forwarded-For", ip}
	for i, all := 0, append(heads, more...); i+1 < len(all); i += 2 {
		req.Header.Set(all[i], all[i+1])
	}
	w := httptest.NewRecorder()
	to.ServeHTTP(w, req)
	return w
}

// ofInstalls are the reports among what OpenPanel was told until now.
func (c *counting) ofInstalls() []usagetest.Came {
	c.t.Helper()
	return slices.DeleteFunc(c.came(), func(one usagetest.Came) bool { return one.Name != usage.InstallReport })
}

// TestAReportOfAnInstallReachesOpenPanel, as one event of nobody: without a number, and without whoever sent it.
func TestAReportOfAnInstallReachesOpenPanel(t *testing.T) { // LCH-R8, LCH-R6, E18
	t.Parallel()
	c := thatCounts(t)
	for range 2 { // the same install, a week later
		a := reports(t, c, http.MethodPost, "203.0.113.77", aReport, "Referer", "https://zz-install.example/", "Cookie", "zz=zz-cookie", "User-Agent", "zz-browser/9")
		if a.Code != http.StatusNoContent || a.Body.Len() != 0 || len(a.Result().Cookies()) != 0 {
			t.Fatalf("LCH-R8 a report is answered %d, %q, with the cookies %v", a.Code, a.Body, a.Result().Cookies())
		}
	}
	all := c.ofInstalls()
	if len(all) != 2 {
		t.Fatalf("LCH-R8 of two reports %d reached OpenPanel: %+v", len(all), all)
	}
	for _, one := range all {
		if one.Version != "4.0.0" || one.Forms != "4" || one.Messages != "214" || one.Features != "waitlists,agents" {
			t.Errorf("LCH-R8 OpenPanel was told %+v", one)
		}
		if one.Address() != "" || one.Page != "" || one.From != "" {
			t.Errorf("LCH-R6 OpenPanel was told of whoever sent it: %+v", one)
		}
	}
	if all[0].Body != all[1].Body || strings.Contains(all[0].Body, "eviceId") {
		t.Errorf("LCH-R6 two reports of one install are sent as\n%s\nand\n%s\nwant them the same, and no number in them", all[0].Body, all[1].Body)
	}
	for _, one := range all {
		if wrong := one.Wrong(site); wrong != "" {
			t.Errorf("LCH-R6 an event may not be so: %s", wrong)
		}
	}
	for _, no := range []string{"203.0.113", "zz-install", "zz-cookie", "zz-browser"} {
		if strings.Contains(c.panel.Bytes(), no) {
			t.Errorf("LCH-R6 OpenPanel was told %q", no)
		}
	}
}

// TestWhatIsNoReportIsRefused, in words of ours that repeat nothing, and OpenPanel is told nothing.
func TestWhatIsNoReportIsRefused(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	c := thatCounts(t)
	with := func(was, is string) string { return strings.Replace(aReport, was, is, 1) }
	n := 0
	for what, tt := range map[string]struct {
		method, body string
		status       int
		heads        []string
	}{
		"nothing":             {"POST", "", 400, nil},
		"no JSON":             {"POST", "zz-word", 400, nil},
		"a field more":        {"POST", with(`"forms"`, `"zz-word": 1, "forms"`), 400, nil},
		"a made-up feature":   {"POST", with("agents", "zz-word"), 400, nil},
		"fewer than none":     {"POST", with("214", "-214"), 400, nil},
		"too many":            {"POST", with("214", "1000000001"), 400, nil},
		"a made-up version":   {"POST", with("4.0.0", "zz-word"), 400, nil},
		"too much":            {"POST", aReport + strings.Repeat(" ", weekly.MostBytes), 413, nil},
		"far too much":        {"POST", strings.Repeat("zz-word", 1<<20), 413, nil},
		"as a form":           {"POST", aReport, 415, []string{"Content-Type", "application/x-www-form-urlencoded"}},
		"as text":             {"POST", aReport, 415, []string{"Content-Type", "text/plain"}},
		"without a kind":      {"POST", aReport, 415, []string{"Content-Type", ""}},
		"packed":              {"POST", aReport, 415, []string{"Content-Encoding", "gzip"}},
		"a page is asked for": {"GET", "", 405, nil},
		"to put it":           {"PUT", aReport, 405, nil},
		"to delete it":        {"DELETE", "", 405, nil},
	} {
		n++
		a := reports(t, c, tt.method, fmt.Sprintf("203.0.113.%d", n), tt.body, tt.heads...)
		if a.Code != tt.status {
			t.Errorf("LCH-R8 %s is answered %d, want %d", what, a.Code, tt.status)
		}
		if strings.Contains(a.Body.String(), "zz-word") || a.Body.Len() > 500 {
			t.Errorf("LCH-R8 the answer to %s repeats it: %.300q", what, a.Body)
		}
	}
	// A page of another website has the browser of its visitor send one: it may not, and can't read the answer.
	n++
	a := reports(t, c, "POST", fmt.Sprintf("203.0.113.%d", n), aReport, "Origin", "https://elsewhere.example", "Sec-Fetch-Site", "cross-site")
	if a.Code != http.StatusForbidden || a.Header().Get(allowedOrigin) != "" {
		t.Errorf("LCH-R8 a browser on another website is answered %d, with %q", a.Code, a.Header())
	}
	if all := c.ofInstalls(); len(all) != 0 {
		t.Errorf("LCH-R8 of what is no report OpenPanel was told %+v", all)
	}
}

// TestAFloodOfReportsKeepsNothingElseOut: one sender is stopped soon, and nobody else for it; from a great many places at once only so
// many are taken, and what customers do is counted all the same, also while OpenPanel is slow.
func TestAFloodOfReportsKeepsNothingElseOut(t *testing.T) { // LCH-R8, E18, E16
	t.Parallel()
	took := func(t *testing.T, c *counting, n int, place func(n int) string) (taken int) {
		t.Helper()
		for i := range n {
			switch a := reports(t, c, http.MethodPost, place(i), aReport); a.Code {
			case http.StatusNoContent:
				taken++
			case http.StatusTooManyRequests:
			default:
				t.Fatalf("LCH-R8 in a flood number %d is answered %d: %.200s", i, a.Code, a.Body)
			}
		}
		return taken
	}
	t.Run("from one place", func(t *testing.T) {
		t.Parallel()
		c := thatCounts(t)
		if n := took(t, c, 100, func(int) string { return "203.0.113.7" }); n < 1 || n > 30 {
			t.Errorf("LCH-R8 of 100 from one place %d are taken", n)
		}
		if n := took(t, c, 100, func(i int) string { return fmt.Sprintf("2001:db8:7:7::%x", i+1) }); n < 1 || n > 30 {
			t.Errorf("LCH-R8 of 100 from one connection of IPv6 %d are taken", n)
		}
		if a := reports(t, c, http.MethodPost, "203.0.113.8", aReport); a.Code != http.StatusNoContent {
			t.Errorf("LCH-R8 after it another place is answered %d", a.Code)
		}
	})
	t.Run("from everywhere, while OpenPanel is slow", func(t *testing.T) {
		t.Parallel()
		c := thatCounts(t)
		letGo := c.panel.Holds(t)
		if n := took(t, c, 2000, func(i int) string { return fmt.Sprintf("10.%d.%d.9", 100+i/250, i%250) }); n > 500 {
			t.Errorf("LCH-R8 of 2000 from as many places %d are taken", n)
		}
		const people = 100
		for range people {
			must(t, c.someone().get(selfHosting), http.StatusOK)
		}
		letGo()
		if visits := c.visits(); len(visits) != people {
			t.Errorf("E16 during a flood %d of %d visits were counted", len(visits), people)
		}
	})
}

// TestWithoutOpenPanelAReportIsTakenAndDropped.
func TestWithoutOpenPanelAReportIsTakenAndDropped(t *testing.T) { // LCH-R8, LCH-R16, E18
	t.Parallel()
	h := theService(t, nil)
	if a := reports(t, h, http.MethodPost, "203.0.113.7", aReport); a.Code != http.StatusNoContent {
		t.Errorf("LCH-R16 without OpenPanel a report is answered %d", a.Code)
	}
	if a := reports(t, h, http.MethodPost, "203.0.113.8", "zz-word"); a.Code != http.StatusBadRequest {
		t.Errorf("LCH-R16 without OpenPanel what is no report is answered %d", a.Code)
	}
}

// TestTheAddressOfAnInstallIsKeptNowhere: neither in the log nor in any file of the service, whatever it sent.
func TestTheAddressOfAnInstallIsKeptNowhere(t *testing.T) { // LCH-R8, LCH-R6, E18
	said := ownprocess.LogOf(t)
	c := thatCounts(t)
	const place, sixth = "203.0.113.213", "2001:db8:abcd:ef01::213"
	for _, from := range []string{place, sixth} {
		for i := range 60 { // the last of them are too many
			reports(t, c, http.MethodPost, from, []string{aReport, "zz-word", strings.Repeat("zz-word", weekly.MostBytes)}[i%3])
		}
	}
	c.panel.Answers(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusInternalServerError) })
	reports(t, c, http.MethodPost, "203.0.113.214", aReport)
	support.Comes(t, "the log to say that OpenPanel took none", func() (any, bool) { return said.String(), strings.Contains(said.String(), "usage:") })
	c.panel.Answers(nil)
	c.came()
	looked := 0
	for _, no := range []string{"203.0.113.21", "2001:db8:abcd:ef01", "zz-word"} {
		if strings.Contains(said.String(), no) {
			t.Errorf("LCH-R8 the log says %q", no)
		}
	}
	if err := filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		looked++
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		content, err := io.ReadAll(f)
		for _, no := range []string{"203.0.113.21", "2001:db8:abcd:ef01"} {
			if strings.Contains(string(content), no) {
				t.Errorf("LCH-R8 %s holds %q", filepath.Base(path), no)
			}
		}
		return err
	}); err != nil || looked == 0 {
		t.Fatalf("%d files of the service were looked at: %v", looked, err)
	}
}

// TestTheHostedServiceHasNoPageOfUsageData, and an install takes no reports.
func TestTheHostedServiceHasNoPageOfUsageData(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	for _, path := range []string{ada.root + theUsageData, theUsageData} {
		for _, a := range []answer{ada.get(path), ada.post(path, map[string][]string{"send": {"on"}})} {
			if a = ada.lands(a); a.status != http.StatusNotFound || strings.Contains(a.words, "Send usage data") {
				t.Errorf("E18 an owner on the hosted service is answered %d at %s", a.status, path)
			}
		}
	}
	r, _ := testRouter(t)
	if a := reports(t, r, http.MethodPost, "203.0.113.7", aReport); a.Code != http.StatusNotFound {
		t.Errorf("E18 an install that is sent a report answers %d", a.Code)
	}
}
