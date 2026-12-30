package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Whatever came with a request, or was typed by a person before, stands in a line of the log in quotes, with what
// is no letter written out, so that a line says who wrote which part of it and ends where the program ended it.

const (
	quoteIn    = `zz"typed` // in quotes it is written as zz\"typed
	typedWords = quoteIn + "\x1b[2K\r\n" + ownLine
	ownLine    = "zz-stands-alone"
	typedURL   = "https://" + quoteIn + ".example/x"
	keptURL    = "https://kept-" + quoteIn + ".example/x"
)

// heldAsTyped are the columns that hold what a person typed, or an app or a browser sent.
var heldAsTyped = map[string]string{
	"users.username": typedWords, "organizations.name": quoteIn + "\x1b[2K", "api_tokens.name": typedWords, "oauth_clients.name": typedWords,
	"forms.name": typedWords, "forms.email_to": typedWords, "forms.redirect": keptURL, "forms.webhook_url": keptURL, "forms.trap": typedWords, "forms.ready_title": typedWords, "forms.ready_button": typedWords, "forms.ready_thanks": typedWords, "submissions.sent_key": quoteIn, "form_fields.name": quoteIn,
	"freebies.name": quoteIn, "freebies.link": keptURL, "freebies.subject": typedWords, "freebies.body": typedWords, "gifts.name": typedWords, "gifts.email": typedWords,
	"waitlists.name": typedWords, "waitlists.redirect": keptURL, "waitlists.confirm_subject": typedWords, "waitlists.confirm_body": typedWords,
	"submissions.ip": typedWords, "waitlist_entries.ip": typedWords, "waitlist_entries.email": typedWords, "spam_signals.match_text": typedWords,
	"filter_rules.value": quoteIn, "filter_rules.note": typedWords, "broadcasts.subject": typedWords, "broadcasts.body": typedWords,
}

// areTyped writes such words into each of them that a database has, but for some.
func areTyped(t *testing.T, db *sql.DB, but ...string) {
	t.Helper()
	for column, words := range heldAsTyped {
		table, name, _ := strings.Cut(column, ".")
		if value(t, db, "SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", table, name) == "0" || slices.Contains(but, column) {
			continue
		}
		if _, err := db.Exec("UPDATE "+table+" SET "+name+" = ? || rowid", words); err != nil { // no two are alike
			t.Fatalf("%s: %v", column, err)
		}
	}
}

// numbered is what differs in lines of one kind.
var numbered = regexp.MustCompile(`[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}(?:,[0-9a-f-]+)*|\d+`)

// inQuotes fails where a line has such words as they came.
func (w *logged) inQuotes(what string, lines []string) {
	w.t.Helper()
	for _, line := range lines {
		is := ""
		switch {
		case strings.HasPrefix(line, ownLine):
			is = "a line of the log begins with what was typed"
		case strings.Contains(line, quoteIn):
			is = "a line of the log has what was typed, and not in quotes"
		case strings.Contains(line, "\x1b"):
			is = "a line of the log has a character that is no letter"
		}
		if alike := is + numbered.ReplaceAllString(line, "0"); is != "" && !w.met[alike] {
			w.met[alike] = true
			w.t.Errorf("ORG-AC34 %s, %s: %.300q", what, is, line)
		}
	}
}

// readsHeader is where the source reads a header of a request.
var readsHeader = regexp.MustCompile(`\br\.Header\.Get\("([^"]+)"\)`)

// headersRead are those that a request is read for, from the source, and those that every browser sends.
func headersRead(t *testing.T) map[string]bool {
	t.Helper()
	all := map[string]bool{"User-Agent": true, "Referer": true, "Origin": true, "Cookie": true, "Accept-Language": true}
	for _, folder := range astcheck.Folders(t, ".") {
		files, err := filepath.Glob(filepath.Join(folder, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range readsHeader.FindAllStringSubmatch(string(text), -1) {
				if !strings.HasSuffix(file, "_test.go") {
					all[http.CanonicalHeaderKey(m[1])] = true
				}
			}
		}
	}
	for _, one := range []string{"X-Forwarded-For", "X-Real-Ip", "Content-Type", "Accept", "Authorization"} {
		if !all[one] {
			t.Errorf("no request is seen to be read for %s, so this looks at too little", one)
		}
	}
	return all
}

// decides are the headers that say how the rest is read, or who asks: each is typed by itself.
var decides = []string{"Content-Type", "Origin", "Cookie", "Accept", "Authorization"}

// unreadable are bodies that a reader gives up on, but for the app that has such words for a name alone, each with
// how it says it is sent.
var unreadable = map[string][2]string{
	"a form with a sign that is none":     {urlencoded, "a=%z" + quoteIn},
	"parts whose head is none":            {"multipart/form-data; boundary=b", "--b\r\n" + quoteIn + "\x1b\r\n\r\nx\r\n--b--\r\n"},
	"parts with a name that is none":      {"multipart/form-data; boundary=b", "--b\r\nContent-Disposition: form-data; name=" + quoteIn + "; \x1b\r\n\r\nx\r\n--b--\r\n"},
	"parts that end too early":            {"multipart/form-data; boundary=b", "--b\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n" + quoteIn},
	"parts between which nothing stands":  {"multipart/form-data; boundary=" + quoteIn, "x"},
	"a file whose name is typed":          {"multipart/form-data; boundary=b", "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"zz\\\"typed\"\r\nContent-Type: " + quoteIn + "\r\n\r\n" + quoteIn + "\r\n--b--\r\n"},
	"a kind that is none":                 {quoteIn, quoteIn},
	"a program's words that are none":     {"application/json", `{"` + quoteIn + `": ` + quoteIn + `}`},
	"a program's words of another kind":   {"application/json", `{"client_name": {"zz\"typed": 1}, "redirect_uris": "zz\"typed", "method": "zz\"typed", "jsonrpc": "zz\"typed"}`},
	"an app with an address that is none": {"application/json", `{"client_name": "zz\"typed\n", "redirect_uris": ["https://zz\"typed.example/x", "zz\"typed:/x"], "grant_types": ["zz\"typed"], "scope": "zz\"typed"}`},
	"an app that is let register":         {"application/json", `{"client_name": "zz\"typed\u001b[2K\r\nzz-stands-alone", "redirect_uris": ["` + callback + `"]}`},
}

// TestWhatWasTypedStandsInQuotesInTheLog: every route is called with such words in every header, under every name,
// in place of each value that is sent, and as a body that can't be read, where each name that is kept is typed so
// too; and every tool of an agent is.
func TestWhatWasTypedStandsInQuotesInTheLog(t *testing.T) { // ORG-AC34, decided at the end of phase 3
	t.Parallel()
	names, headers := namesRead(t), headersRead(t)
	eachLogged(t, inFour, func(t *testing.T, w *logged) {
		w.eachCall(func(name, method string, c call) { w.walksTyped(name, method, c, names, headers) })
		if w.agent != "" {
			for _, one := range toolsOf(t, w, w.agent) {
				for _, c := range callsOfTools[one.Name] {
					w.typesInTool(one, w.fill(c, one.Name, everywhere("own")).args)
				}
			}
		}
		if w.asked < 300/w.of {
			t.Errorf("only %d requests were made", w.asked)
		}
	})
}

func (w *logged) walksTyped(name, method string, c call, names, headers map[string]bool) {
	w.t.Helper()
	own := w.fill(c, name, everywhere("own"))
	if own.fields.Has("action") { // the button that lets an app in
		own.fields.Set("action", "approve")
	}
	path, query, _ := strings.Cut(own.at, "?")
	had, err := url.ParseQuery(query)
	if err != nil {
		w.t.Fatal(err)
	}
	send := func(all, fields url.Values, as func(*http.Request)) func() {
		return func() {
			w.sends(method, request{at: path + "?" + all.Encode(), fields: fields, as: as}, w.root, "")
		}
	}
	from := 0
	comesFrom := func(r *http.Request) { // each from another, or the next is one too many
		from++
		r.Header.Set("X-Forwarded-For", fmt.Sprint(quoteIn, "-", w.asked, "-", from))
	}
	for _, words := range []string{typedWords, typedURL} {
		more, fields := maps.Clone(had), maps.Clone(own.fields)
		for one := range names {
			if !had.Has(one) && !own.fields.Has(one) {
				more[one], fields[one] = []string{words}, []string{words}
			}
		}
		everyOther := send(more, fields, comesFrom)
		if words == typedWords {
			w.inTrouble(name+" with words under every other name", everyOther, w.inQuotes)
		} else {
			w.once(name+" with an address of a page under every other name", everyOther, w.inQuotes)
		}
		for _, all := range []url.Values{had, own.fields} {
			for _, one := range slices.Sorted(maps.Keys(all)) {
				more, fields := maps.Clone(had), maps.Clone(own.fields)
				if more.Has(one) {
					more[one] = []string{words}
				}
				if fields.Has(one) {
					fields[one] = []string{words}
				}
				w.once(name+" with words as "+one, send(more, fields, comesFrom), w.inQuotes)
			}
		}
	}
	w.once(name+" with words in the headers", send(had, own.fields, func(r *http.Request) {
		for one := range headers {
			if !slices.Contains(decides, one) {
				r.Header.Set(one, fmt.Sprint(quoteIn, "-", w.asked))
			}
		}
	}), w.inQuotes)
	for _, one := range decides {
		w.once(name+" with words as the header "+one, send(had, own.fields, func(r *http.Request) { r.Header.Set(one, quoteIn) }), w.inQuotes)
	}
	w.once(name+" with an address that is none", func() {
		w.sends(method, request{at: own.at, fields: own.fields, as: func(r *http.Request) { r.URL.RawQuery = "a=%z" + quoteIn }}, w.root, "")
	}, w.inQuotes)
	if method != http.MethodPost {
		return
	}
	for what, one := range unreadable {
		w.once(name+" with "+what, func() {
			w.sends(method, request{at: own.at, as: func(r *http.Request) {
				comesFrom(r)
				sent, err := http.NewRequest(method, site, strings.NewReader(one[1]))
				if err != nil {
					w.t.Fatal(err)
				}
				r.Body, r.ContentLength = sent.Body, sent.ContentLength
				r.Header.Set("Content-Type", one[0])
			}}, w.root, "")
		}, w.inQuotes)
	}
}

// typesInTool uses a tool with such words for each thing that it takes, which it has or not.
func (w *logged) typesInTool(one tool, args string) {
	w.t.Helper()
	w.inTrouble("the tool "+one.Name, func() { w.usesATool(w.agent, one.Name, args) }, w.inQuotes)
	for of := range one.Input.Properties {
		takes := map[string]any{}
		if err := json.Unmarshal([]byte(args), &takes); err != nil {
			w.t.Fatal(err)
		}
		takes[of] = typedWords
		typed, err := json.Marshal(takes)
		if err != nil {
			w.t.Fatal(err)
		}
		w.once("the tool "+one.Name+" with words as "+of, func() { w.usesATool(w.agent, one.Name, string(typed)) }, w.inQuotes)
	}
}

// namesVisitor are the posts of a visitor of which a line of the log names the address they came from.
var namesVisitor = map[string]struct {
	to     string // the kind of what it is sent to
	fields url.Values
}{
	"an email that is none":                  {"form", fieldsWith("email", "zz", "message", "Hello")},
	"nothing in it":                          {"form", fieldsWith("_subject", "Hello")},
	"a filled trap":                          {"form", fieldsWith("message", "Hello", "_honeypot", "zz")},
	"a message that is held":                 {"form", fieldsWith("message", "<a href=\"https://zz.example\">zz</a>")},
	"a form that leads elsewhere":            {"form", fieldsWith("message", "Hello", "_redirect", "https://elsewhere.example/x")},
	"a filled trap of a waitlist":            {"waitlist", fieldsWith("email", "zz@people.example", "_honeypot", "zz")},
	"a waitlist's form that leads elsewhere": {"waitlist", fieldsWith("email", "zz@people.example", "_redirect", "https://elsewhere.example/x")},
}

// asVisitor is one of those posts from such an address, given by a proxy, and what the log says of it.
func (w *logged) asVisitor(of, header, from string) (said string) {
	w.t.Helper()
	one, prefix := namesVisitor[of], map[string]string{"form": "/f/", "waitlist": "/w/"}
	fields := maps.Clone(one.fields)
	if filled := fields["_honeypot"]; filled != nil && one.to == "form" { // its trap is typed too
		delete(fields, "_honeypot")
		fields[w.ids["own"]["trap"]] = filled
	}
	w.once(of, func() {
		w.sends(http.MethodPost, request{at: prefix[one.to] + w.ids["own"][one.to], fields: fields, as: func(r *http.Request) {
			if header == "" {
				r.RemoteAddr = from
			} else {
				r.Header.Set(header, from)
			}
		}}, "", "")
	}, func(_ string, lines []string) { // what a message sets off says nothing of where it came from
		said = strings.Join(slices.DeleteFunc(lines, func(line string) bool { return !strings.Contains(line, " from ") }), "\n")
	})
	return said
}

// TestTheLogNamesAVisitorByAnAddress: each line that says where a post came from has it as it came where it is an
// address, and otherwise the same words for all that is none.
func TestTheLogNamesAVisitorByAnAddress(t *testing.T) { // ORG-AC34, decided at the end of phase 3
	t.Parallel()
	eachLogged(t, nil, func(t *testing.T, w *logged) {
		if w.agent == "" {
			return // it has no form
		}
		for of := range namesVisitor {
			for _, one := range []struct{ header, from, is string }{
				{"X-Forwarded-For", "203.0.113.9", "203.0.113.9"},
				{"X-Forwarded-For", "2001:db8::9, 203.0.113.1", "2001:db8::9"},
				{"X-Forwarded-For", "fe80::9%eth0", "fe80::9%eth0"},
				{"X-Forwarded-For", "203.0.113.10:4711", "203.0.113.10:4711"},
				{"X-Forwarded-For", "[2001:db8::a]:4711", "[2001:db8::a]:4711"},
				{"X-Real-IP", "203.0.113.11", "203.0.113.11"},
				{"", "203.0.113.12:4711", "203.0.113.12"},
				{"", "[fe80::c%en0]:4711", "fe80::c%en0"},
			} {
				if said := w.asVisitor(of, one.header, one.from); !strings.Contains(said, " from "+one.is) || strings.Count(said, "\n") > 0 {
					t.Errorf("ORG-AC34 %s from %s is logged as %q, want one line that names %s", of, one.from, said, one.is)
				}
			}
			words := "" // those for what is no address
			for _, from := range []string{"", "zz", "unknown", "999.1.1.1", "203.0.113.9 (honeypot)", "203.0.113.9:zz", "zz@people.example", quoteIn, "203.0.113.9\tzz", "<b>zz</b>", strings.Repeat("zz ", 3000)} {
				header := "X-Forwarded-For"
				if from == "" {
					from = " , 203.0.113.9" // the first is empty
				}
				said := w.asVisitor(of, header, from)
				if words == "" {
					words = said
				}
				if said != words || strings.Count(said, "\n") > 0 || !strings.Contains(said, " from (") {
					t.Errorf("ORG-AC34 %s from %.60q is logged as %.300q, want one line with the same words in brackets for all, as %.300q", of, from, said, words)
					break // the others of it say the same
				}
			}
			for _, from := range []string{"fe80::9%" + quoteIn, "fe80::9%eth0 zz from 203.0.113.9", "[fe80::9%zz said]:4711"} { // anything may stand for a zone
				if said := w.asVisitor(of, "X-Forwarded-For", from); said == "" || strings.Contains(said, "zz said") || strings.Contains(said, quoteIn) || strings.Contains(said, "eth0 zz") {
					t.Errorf("ORG-AC34 %s from %q is logged as %q", of, from, said)
					break
				}
			}
		}
	})
}

// TestOnlyTheLogAsksForAnAddress: what is no address is kept with a message and a sign-up as it came, and shown so. An
// install counts each by itself, and the service all of them as one place.
func TestOnlyTheLogAsksForAnAddress(t *testing.T) { // ORG-AC34, ORG-AC29, decided at the end of phase 3
	t.Parallel()
	const one, other, real = "zz said by one", "zz said by another", "203.0.113.9"
	for name, program := range map[string]func(t *testing.T) (r http.Handler, in func(func(s *store.Store)), form, list, page string, v *visitor){
		"an install": func(t *testing.T) (http.Handler, func(func(s *store.Store)), string, string, string, *visitor) {
			r, s, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 2, 1 })
			v := newVisitor(t, from{real, r})
			must(t, v.signIn(v.get("/admin/login"), "admin", "admin"), http.StatusFound)
			return r, func(do func(s *store.Store)) { do(s) }, "f1", "w1", "/admin/forms/f1/submissions/", v
		},
		"the service": func(t *testing.T) (http.Handler, func(func(s *store.Store)), string, string, string, *visitor) {
			h := theService(t, func(d *hostedDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 2, 1 })
			ada := h.as(h.ada, h.acme)
			h.in(h.acme, func(s *store.Store) {
				if _, err := s.DB().Exec("DELETE FROM submissions; DELETE FROM waitlist_entries"); err != nil {
					t.Fatal(err)
				}
			})
			return h, func(do func(s *store.Store)) { h.in(h.acme, do) }, "zz-acme-f", "zz-acme-w", ada.root + "/admin/forms/zz-acme-f/submissions/", ada
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, in, form, list, page, v := program(t)
			sends := func(from, path, fields string) int {
				return newVisitor(t, r).sendsFrom(from, path, "none", urlencoded, strings.NewReader(fields)).status
			}
			first, second := sends(one, "/f/"+form, "message=Hello"), sends(one, "/w/"+list, "email=zz@people.example")
			if first != http.StatusFound || second != http.StatusFound {
				t.Fatalf("a message and a sign-up are answered %d and %d", first, second)
			}
			in(func(s *store.Store) {
				var id, of, signedUp string
				if err := s.DB().QueryRow("SELECT id, ip FROM submissions WHERE form_id = ?", form).Scan(&id, &of); err != nil {
					t.Fatal(err)
				}
				if err := s.DB().QueryRow("SELECT ip FROM waitlist_entries WHERE waitlist_id = ?", list).Scan(&signedUp); err != nil {
					t.Fatal(err)
				}
				if of != one || signedUp != one {
					t.Errorf("ORG-AC34 the message is kept with %q and the sign-up with %q, want %q", of, signedUp, one)
				}
				page += id
			})
			plainly(must(t, v.get(page), http.StatusOK)).saysAll(t, "ORG-AC34 the message", one)

			for range 2 { // to the last that it may send
				sends(one, "/f/"+form, "message=Hello")
			}
			want := map[string]int{one: http.StatusTooManyRequests, other: http.StatusFound, real: http.StatusFound}
			if name == "the service" {
				want[other] = http.StatusTooManyRequests
			}
			for from, status := range want {
				if got := sends(from, "/f/"+form, "message=Hello"); got != status {
					t.Errorf("ORG-AC34 after %q sent all that it may, %q is answered %d, want %d", one, from, got, status)
				}
			}
		})
	}
}

// TestTheLogOfAnInstallNamesAUserInOneLine, in quotes where the name has what is no letter, each time that it names
// who did something.
func TestTheLogOfAnInstallNamesAUserInOneLine(t *testing.T) { // ORG-AC34, decided at the end of phase 3
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	for _, name := range []string{"jonas", "Zoë Müller", "zz\r\n2027/01/02 03:04:05 zz", "zz\x1b[2K", `zz" and "zz`, "zz\u2028zz"} {
		w := loggedInstall(t, name)
		w.reads(said)
		met := ""
		w.eachCall(func(route, method string, c call) {
			if !strings.Contains(route, "/admin/tokens") && route != "POST /oauth/authorize" || method != http.MethodPost {
				return
			}
			asks := []request{w.fill(c, route, everywhere("own"))}
			if route == "POST /oauth/authorize" {
				no := asks[0]
				no.fields = maps.Clone(no.fields)
				no.fields.Set("action", "deny")
				asks = append(asks, no)
			}
			for _, one := range asks {
				w.once(route, func() { w.sends(method, one, "", "") }, func(_ string, lines []string) {
					all := strings.Join(lines, "\n")
					if all == "" {
						return // it was someone else's, or nothing of that
					}
					met += all + "\n"
					quoted := strings.Contains(all, strconv.Quote(name))
					plain := name == "jonas" || name == "Zoë Müller"
					if len(lines) != 1 || !quoted && !(plain && strings.Contains(all, name)) {
						t.Errorf("ORG-AC34 %s by %q is logged as %q, want one line that has the name in quotes", route, name, lines)
					}
				})
			}
		})
		for _, one := range []string{"tokens: created", "tokens: revoked", "tokens: disconnected", " approved ", " denied "} {
			if !strings.Contains(met, one) {
				t.Errorf("no line says %q of %q, so this looks at too little: %s", one, name, met)
			}
		}
	}
}
