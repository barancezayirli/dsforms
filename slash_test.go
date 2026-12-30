package main

import (
	"encoding/json"
	"html"
	"maps"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever types the address of an install with a "/" at its end, as a browser copies it, is shown code that works (T63 of
// phase 6). What the setting is read as is in internal/config.

// ofTheInstall are the whole addresses of the install in a text.
var ofTheInstall = regexp.MustCompile(regexp.QuoteMeta(site) + `[^\s"'<>\\)]*`)

// TestAnAddressWithASlashAtItsEndGivesNoneWithTwo looks at every page of an install, its emails and what an agent is told.
func TestAnAddressWithASlashAtItsEndGivesNoneWithTwo(t *testing.T) { // LCH-R3
	t.Parallel()
	box := postbox.Open(t)
	p := installed(t, patient)
	p.last = append(mailingBy(box), "BASE_URL="+site+"/", "MCP_ENABLED=true", "MCP_OAUTH=true")
	p.sql(t, support.EmailTo("", "me@example.com"),
		"INSERT INTO waitlists (id, name, confirm_subject, confirm_body) VALUES ('launch', 'Launch', 'You are in', 'Thank you.')")
	said, err := p.run(nil, "token", "create", "ada", "laptop", "read,write,setup").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	token := tokenIn(t, string(said))
	running := p.start(t)
	at, err := url.Parse(running)
	if err != nil {
		t.Fatal(err)
	}
	through := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(at); r.Out.Host = r.In.Host }}

	where := map[string]string{} // each address, and what shows it
	reads := func(what, text string) {
		for _, one := range ofTheInstall.FindAllString(html.UnescapeString(text), -1) {
			if where[one] == "" {
				where[one] = what
			}
		}
	}
	v := newVisitor(t, through)
	if a := v.signIn(v.get("/admin/login"), "ada", passphrase); a.status != http.StatusFound || a.to != "/admin/forms" || len(a.cookies) == 0 || !a.cookies[0].Secure {
		t.Fatalf("LCH-R3 the sign-in answers %d, to %q, with %v; want a cookie for https alone", a.status, a.to, a.cookies)
	}
	eachPage(t, v, func(path, _ string, a answer) { reads(path, a.body) })

	// A page of the install's own may be led to after a message, and none of a stranger's.
	stranger := newVisitor(t, through)
	for next, want := range map[string]string{site + "/success?position=3": site + "/success?position=3", "https://evil.example/x": ""} {
		a := stranger.post("/f/ada", url.Values{"message": {"Hello"}, "email": {"eve@example.org"}, "_redirect": {next}})
		if a.status != http.StatusFound || want != "" && a.to != want || strings.Contains(a.to, "evil") {
			t.Errorf("LCH-R3 a message that asks to be led to %s is answered %d, to %q", next, a.status, a.to)
		}
	}
	must(t, stranger.post("/w/launch", url.Values{"email": {"eve@example.org"}}), http.StatusFound)
	for _, mail := range box.Wait(t, 3) {
		letter := mail.Open(t)
		reads("the email "+letter.Subject, letter.Text+" "+strings.Join(letter.Page.Links(), " "))
	}

	client := &http.Client{Transport: support.Through(at.Host)}
	for tool, args := range map[string]map[string]any{"get_form": {"form_id": "ada"}, "set_freebie": {"form_id": "ada", "link": "https://files.example/list.pdf", "link_name": "The list", "subject": "Your list", "text": "Here it is."}} {
		status, answer, err := support.Ask(client.Do, site, token, tool, args)
		if err != nil || status != http.StatusOK {
			t.Fatalf("%s: %d, %v", tool, status, err)
		}
		all, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		reads("the tool "+tool, string(all))
	}
	challenge := v.send(mcpRequest(initialize, ""))
	reads("the question of a token", challenge.header.Get("WWW-Authenticate"))
	for _, path := range []string{"/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server"} {
		reads(path, must(t, stranger.get(path), http.StatusOK).body)
	}

	for one, what := range where {
		path := strings.TrimPrefix(one, site)
		if path == "" {
			continue // as the metadata says who it is
		}
		if !strings.HasPrefix(path, "/") || strings.Contains(path, "//") {
			t.Errorf("LCH-R3 %s shows %s", what, one)
		} else if a := v.get(path); a.status == http.StatusNotFound {
			t.Errorf("LCH-R3 %s shows %s, where nothing is", what, one)
		}
	}
	for _, want := range []string{"/embed.js", "/f/ada", "/w/launch", "/mcp", "/oauth/authorize", "/admin/forms/ada/freebie"} {
		if where[site+want] == "" {
			t.Errorf("LCH-R3 nothing shows %s", site+want)
		}
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(where)), func(one string) bool { return strings.HasPrefix(one, site+"/w/launch/leave/") }) {
		t.Error("LCH-R3 no email has the link to leave the waitlist")
	}
}
