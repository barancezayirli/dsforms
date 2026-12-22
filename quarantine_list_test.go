package main

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// The quarantine as a list (T11): its pages, its numbers and its columns.

func TestEveryAddressInTheQuarantineKeepsThePageAndTheRows(t *testing.T) { // GRD-R20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	manyHeld(t, s, "f1", 130)
	v := admin(t, r)
	list := must(t, v.get("/admin/quarantine?page=2&size=50"), 200)
	order, _ := heldRows(list)
	if len(order) != 50 || order[0] != "f1-51" {
		t.Fatalf("the page has %d rows: %v", len(order), order)
	}
	for _, a := range []answer{list, must(t, v.get("/admin/quarantine?sel=f1-60&from=2&size=50"), 200)} {
		if now, _ := heldRows(a); !slices.Equal(now, order) {
			t.Errorf("GRD-R20 %s has %d rows, %.60q; want the 50 of the second page", a.path, len(now), fmt.Sprint(now))
		}
		messages, pages := 0, map[string]bool{}
		for _, el := range mainOf(a).elements {
			u, err := url.Parse(el.attr("href"))
			if err != nil || el.name != "a" || u.Path != "/admin/quarantine" {
				continue
			}
			q := u.Query()
			switch {
			case q.Has("sel"):
				messages++
				if q.Get("from") != "2" || q.Get("size") != "50" || q.Has("page") {
					t.Errorf(`GRD-R20 %s: a message is linked as %q, want from=2 and size=50, and no "page"`, a.path, el.attr("href"))
				}
			case q.Has("page"):
				pages[q.Get("page")] = true
				if q.Get("size") != "50" || q.Has("from") {
					t.Errorf(`GRD-R20 %s: a page is linked as %q, want size=50, and no "from"`, a.path, el.attr("href"))
				}
			}
		}
		if messages < 50 || !pages["1"] || !pages["3"] {
			t.Errorf("GRD-R20 %s links %d messages, and the pages %v", a.path, messages, slices.Sorted(maps.Keys(pages)))
		}
	}
	// An address that no page has.
	for path, want := range map[string]string{"/admin/quarantine?page=999": "f1-126", "/admin/quarantine?page=-1&size=1000000": "f1-1", "/admin/quarantine?page=%3Cb%3E&size=x": "f1-1"} {
		if order, _ := heldRows(must(t, v.get(path), 200)); len(order) == 0 || len(order) > 25 || order[0] != want {
			t.Errorf("GRD-R20 %s has %d rows, %.60q, want them from %s", path, len(order), fmt.Sprint(order), want)
		}
	}
}

func TestTheNumbersOverTheQuarantine(t *testing.T) { // GRD-AC23, spam.quarantine.3, 14
	t.Parallel()
	r, s := testRouterWith(t, func(d *serverDeps) { d.cfg.SpamThreshold = 6 })
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	a := must(t, v.get("/admin/quarantine"), 200)
	if !strings.Contains(a.words, "Quarantine is clear") || !slices.Contains(hrefs(mainOf(a), "Tune the filter"), "/admin/rules") || slices.Contains(buttonsOf(a), "Empty quarantine") {
		t.Errorf("GRD-AC23 with nothing held: %.300q", mainOf(a).words)
	}
	manyHeld(t, s, "f1", 127)
	held(t, s, "f1", "oldest", 9*24*time.Hour, map[string]string{"name": "Ada"})
	for _, path := range []string{"/admin/quarantine", "/admin/quarantine?page=2", "/admin/quarantine?page=6"} {
		a := must(t, v.get(path), 200)
		if got := readQuarantine(t, a); got["recent"] != "128" || got["awaiting"] != "128" || got["oldest"] != "oldest 9d" || got["share"] != "100% of traffic" {
			t.Errorf("GRD-AC23 the numbers of %s are %v, want 128 held, 100%% of traffic, 128 awaiting, and the oldest 9d", path, got)
		}
		if !strings.Contains(a.words, "128 held") || !strings.Contains(a.words, "Auto-deleted after 30 days · threshold 6") {
			t.Errorf("GRD-AC23 %s does not say how many are held, how long, and the threshold", path)
		}
	}
	for _, n := range []int{128, 1} { // in this order: the second deletes
		want := map[int]string{128: "all 128 held submissions", 1: "1 held submission"}[n]
		if n == 1 {
			if _, err := s.DB().Exec("DELETE FROM submissions WHERE id <> 'oldest'"); err != nil {
				t.Fatal(err)
			}
		}
		asks := ""
		for _, el := range must(t, v.get("/admin/quarantine"), 200).elements {
			if el.name == "form" && strings.HasPrefix(el.attr("action"), "/admin/quarantine/empty") {
				asks = el.attr("data-confirm")
			}
		}
		if !regexp.MustCompile(want+`\b`).MatchString(asks) || !strings.Contains(asks, "This cannot be undone.") {
			t.Errorf("GRD-AC23 emptying %d asks %q, want %q in it, and that it can't be undone", n, asks, want)
		}
	}
}

var quarantineNumbers = regexp.MustCompile(`\bHeld \(30d\) (\S+) (.*?) ?Awaiting review (\S+) (.*?) ?Retention 30d then deleted automatically`)

func readQuarantine(t *testing.T, a answer) numbers {
	t.Helper()
	m := quarantineNumbers.FindStringSubmatch(a.words)
	if m == nil {
		t.Errorf("GRD-AC23 %s has no Held (30d), Awaiting review and Retention, each with its figure under it: %.300q", a.path, mainOf(a).words)
		return numbers{}
	}
	return numbers{"recent": m[1], "share": m[2], "awaiting": m[3], "oldest": m[4]}
}

func TestTheQuarantineIsNeverFalseWhicheverQueryFails(t *testing.T) { // GRD-AC43, GRD-AC23, GRD-D22, spam.quarantine.12, design E9
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	r, s := testRouter(t)
	fillAmounts(t, s) // 21 held, 8 of them in the last 30 days, beside 12 that were not
	var id string
	if err := s.DB().QueryRow("SELECT id FROM submissions WHERE is_held = 1 ORDER BY created_at LIMIT 1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	path := "/admin/quarantine?sel=" + id
	truth := numbers{"recent": "8", "awaiting": "21"}
	if got := readQuarantine(t, must(t, v.get(path), 200)); got["recent"] != "8" || got["share"] != "40% of traffic" || got["awaiting"] != "21" || got["oldest"] != "oldest 120d" {
		t.Errorf("GRD-AC23 the numbers are %v", got)
	}
	cantBeRead := regexp.MustCompile(`(?i)reasons?\b[^.]*\b(?:can't|could not|couldn't|cannot) be read`)
	q := watchQueries(t, s)
	for _, whole := range []bool{true, false} {
		shown, noReasons, unknown := 0, 0, 0
		q.eachRefused(v, func() answer {
			if whole {
				return v.get(path)
			}
			return opened(v, path)
		}, func(where string, a answer) {
			if a.status == 401 { // the sign-in check of a panel
				return
			}
			if a.status != 200 {
				inTheLook(t, "GRD-AC23 "+where, a, 500, "Something went wrong")
				return
			}
			panel := a
			if whole {
				panel = heldPanel(t, a)
				got := readQuarantine(t, a)
				neverFalse(t, where, a, numbers{"recent": got["recent"], "awaiting": got["awaiting"]}, truth)
				if got["recent"] == dash {
					unknown++
				}
				for name, want := range map[string]string{"share": "40% of traffic", "oldest": "oldest 120d"} {
					if is := got[name]; is != want && regexp.MustCompile(`\d`).MatchString(is) {
						t.Errorf("GRD-D22 %s: it says %q, want %q or no number", where, is, want)
					}
				}
			} else if !strings.Contains(a.words, notAll) {
				t.Errorf("GRD-AC23 %s: no warning", where)
			}
			if noLongerHeld.MatchString(a.words) || strings.Contains(a.words, "Quarantine is clear") {
				t.Errorf("GRD-AC23 %s: it says of a held message that there is none", where)
			}
			shown++
			if !strings.Contains(panel.words, "name A seller message [url=http://example.com]") {
				t.Errorf("GRD-AC43 %s does not show what was written: %q", where, panel.words)
			}
			switch why := strings.Contains(panel.words, "Link markup"); {
			case cantBeRead.MatchString(panel.words) == why:
				t.Errorf("GRD-AC43 %s: want the reasons, or that they can't be read: %q", where, panel.words)
			case !why:
				noReasons++
			}
		})
		if shown < 3 || noReasons == 0 || whole && unknown == 0 {
			t.Errorf("GRD-AC43 the whole page %v: the message was shown %d times, %d without its reasons, and %d times a number was a dash; want each", whole, shown, noReasons, unknown)
		}
	}
}

func TestTheQuarantineAndTheRulesHaveOneMainHeadingAndNamedColumns(t *testing.T) { // GRD-AC23, T7's screen check
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	one := func(when string) {
		t.Helper()
		for _, path := range []string{"/admin/quarantine", "/admin/quarantine?sel=a", "/admin/quarantine?sel=never-was", "/admin/rules"} {
			if n := mainHeadings(must(t, v.get(path), 200)); n != 1 {
				t.Errorf("GRD-AC23 %s, %s has %d main headings, want one", when, path, n)
			}
		}
	}
	one("with nothing in it")
	held(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada Lind"})
	for _, rule := range [][3]string{{"block", "ip", "203.0.113.9"}, {"allow", "email", "ada@example.com"}, {"block", "keyword", "guest post"}} {
		if _, err := s.AddFilterRule(rule[0], rule[1], rule[2], ""); err != nil {
			t.Fatal(err)
		}
	}
	one("filled")
	if mainHeadings(opened(v, "/admin/quarantine?sel=a")) != 0 {
		t.Error("GRD-AC23 the panel has a main heading, over that of the page around it")
	}
	a := must(t, v.get("/admin/quarantine"), 200)
	everyColumnHasAName(t, "GRD-AC23", a)
	everyColumnHasAName(t, "GRD-AC23", must(t, v.get("/admin/rules"), 200))
	_, rows := heldRows(a)
	marked := 0
	for _, el := range rows["a"].elements {
		if el.name == "input" && !strings.Contains(el.attr("aria-label"), "Ada Lind") {
			t.Errorf("GRD-AC23 the tick box of a row is called %q, and not by who wrote", el.attr("aria-label"))
		}
		if el.name == "a" && el.attr("aria-current") == "true" {
			marked++
		}
	}
	if marked != 1 {
		t.Errorf(`GRD-AC23 the row of the open message is marked for a screen reader (aria-current="true") %d times, want once`, marked)
	}
}

func TestAPageOfLongHeldMessagesStaysSmall(t *testing.T) { // GRD-AC23, as T9's A5
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	big := strings.Repeat("w", 60<<10)
	for i := range 25 {
		held(t, s, "f1", fmt.Sprintf("h%d", i), time.Duration(i+1)*time.Minute, []map[string]string{
			{"name": "Ada", "message": big}, {"name": big}, {"rating": big}, {"name": "Ada", "k" + big: "5"}, {"email": big + "@example.com"},
		}[i%5])
	}
	v := admin(t, r)
	for i := range 5 {
		path := fmt.Sprintf("/admin/quarantine?sel=h%d", i)
		a := must(t, v.get(path), 200)
		if len(a.body) >= 1<<20 {
			t.Errorf("GRD-AC23 %s is %d KB, want less than 1 MB", path, len(a.body)>>10)
		}
		if !strings.Contains(heldPanel(t, a).words, big) {
			t.Errorf("GRD-AC43 %s does not show all of the open message", path)
		}
		if _, rows := heldRows(a); len(rows) != 25 {
			t.Errorf("GRD-AC23 %s lists %d messages, want 25", path, len(rows))
		} else {
			for id, row := range rows {
				if strings.Contains(row.body, strings.Repeat("w", 201)) {
					t.Errorf("GRD-AC23 %s: the row %s has more than 200 characters of a long text", path, id)
				}
			}
		}
	}
}

func TestTheRowsOnAPageOfTheQuarantineAreChosenAndKept(t *testing.T) { // GRD-R20, T11's decisions
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	manyHeld(t, s, "f1", 130)
	v := admin(t, r)
	// chosen is what the choice of rows shows, and all that it offers.
	chosen := func(a answer) (is string, offers []string) {
		t.Helper()
		for i, el := range a.elements {
			if el.name != "form" || el.attr("action") != "/admin/quarantine" || strings.EqualFold(el.attr("method"), "post") {
				continue
			}
			for _, in := range a.elements[i+1:] {
				if in.form != el.form {
					break
				}
				if in.name == "option" {
					offers = append(offers, in.attr("value"))
				}
			}
			return fieldsOf(a, el.form).Get("size"), offers
		}
		return "no choice of rows", nil
	}
	for path, want := range map[string]struct {
		size string
		rows int
	}{
		"/admin/quarantine": {"25", 25}, "/admin/quarantine?size=50": {"50", 50}, "/admin/quarantine?size=100&page=2": {"100", 30}, "/admin/quarantine?size=7": {"25", 25},
		"/admin/quarantine?sel=f1-60&from=2&size=50": {"50", 50}, "/admin/quarantine?sel=never-was&size=50": {"50", 50},
	} {
		a := must(t, v.get(path), 200)
		is, offers := chosen(a)
		if order, _ := heldRows(a); is != want.size || !slices.Equal(offers, []string{"25", "50", "100"}) || len(order) != want.rows {
			t.Errorf("GRD-R20 %s shows %d messages, and the choice %q of %q; want %d, and %s of 25, 50 and 100", path, len(order), is, offers, want.rows, want.size)
		}
	}
	for _, button := range []string{"Not spam", "Delete"} {
		page := must(t, v.get("/admin/quarantine?page=2&size=50"), 200)
		order, _ := heldRows(page)
		if len(order) != 50 {
			t.Fatalf("the second page has %d messages, want 50", len(order))
		}
		a := must(t, said(t, v, press(t, v, page, pickedBar, button, order[3])), 200)
		is, _ := chosen(a)
		if now, _ := heldRows(a); is != "50" || len(now) != 50 || now[0] != order[0] || slices.Contains(now, order[3]) {
			t.Errorf("GRD-R20 after %q in the bar: %d messages, %.40q, and the choice %q; want the 50 of the same page without the one", button, len(now), fmt.Sprint(now), is)
		}
	}
}
