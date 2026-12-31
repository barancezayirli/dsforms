package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever runs Formward on a server of their own has no organization, no members and no plan,
// nothing to upgrade to (ORG-R18), and nothing to pay (PAY-R24). What an install says is searched for such words: its
// emails, its tools, its commands and its guides here, and its pages in e2e/pages.spec.ts.

// ofTheServiceAlone are the words for what only the hosted service has.
var ofTheServiceAlone = regexp.MustCompile(`(?i)\b(?:organi[sz]ations?|members?|plans?|upgrad\w*|invit\w*|stripe\w*|prices?|payments?|billing|invoices?)\b|[$€£]\s?\d+(?:[.,]\d\d)?\b`)

// anInstallMaySay are the places with such a word that mean something else, and why. One that
// is met no more has to go.
var anInstallMaySay = []struct{ in, says, why string }{
	{"README.md", "on a $5 VPS", "what a server of one's own costs elsewhere"},
	{"README.md", "**[Upgrading to Formward](docs/upgrading.md)**", "a newer version of the program, not a bigger plan"},
	{"README.md", "**[Upgrading](docs/upgrading.md)**", "a newer version of the program"},
	{"docs/deployment.md", "[Upgrading to Formward](upgrading.md)", "a newer version of the program"},
	{"docs/upgrading.md", "# Upgrading to Formward", "a newer version of the program"},
	{"docs/upgrading.md", "since the upgrade", "a newer version of the program"},
	{"docs/upgrading.md", "before the upgrade", "a newer version of the program"},
	{"the tools", "members of the public", "whoever fills in a form on a website"},
	{"the greeting", "member of the public", "whoever fills in a form on a website"},
}

// mayStay takes out of a text what may be said there, and says which entries of the list it met.
func mayStay(t *testing.T, in, text string) (rest string, met []string) {
	t.Helper()
	for _, may := range anInstallMaySay {
		if may.why == "" {
			t.Errorf("%q in %s is let through, and nobody said why", may.says, may.in)
		}
		if may.in == in && strings.Contains(text, may.says) {
			met = append(met, may.in+": "+may.says)
			text = strings.ReplaceAll(text, may.says, "")
		}
	}
	return text, met
}

// allMet fails for each entry of the list on one of these places that was not met there.
func allMet(t *testing.T, met []string, here func(in string) bool) {
	t.Helper()
	for _, may := range anInstallMaySay {
		if here(may.in) && !slices.Contains(met, may.in+": "+may.says) {
			t.Errorf("%s says %q no more: take it off the list", may.in, may.says)
		}
	}
}

// speaksOfTheService names what a text says that only the hosted service has, each with its line.
func speaksOfTheService(text string) (found []string) {
	for n, line := range strings.Split(text, "\n") {
		for _, at := range ofTheServiceAlone.FindAllStringIndex(line, -1) {
			found = append(found, fmt.Sprintf("%q in line %d, %q", line[at[0]:at[1]], n+1, line[max(0, at[0]-50):min(len(line), at[1]+40)]))
		}
	}
	return found
}

// TestTheWordsOfTheServiceAreKnown: the check itself.
func TestTheWordsOfTheServiceAreKnown(t *testing.T) { // ORG-AC29, ORG-R18, PAY-AC42
	t.Parallel()
	for _, said := range []string{"Your organization is full.", "Organisations", "Ask a member.", "Not in your plan", "Upgrade now", "upgrading", "Invite somebody", "3 invites", "an invitation",
		"The price of it", "Prices", "Stripe", "A payment", "Billing", "your invoices", "$12", "€ 9.50 a month"} {
		if len(speaksOfTheService(said)) != 1 {
			t.Errorf("%q is not taken for words of the service", said)
		}
	}
	for _, said := range []string{"Remember me", "As planned", "The explanation", "Your forms and your people", "A priceless one", "repayments", "$PATH and $1st"} {
		if found := speaksOfTheService(said); len(found) > 0 {
			t.Errorf("%q is taken for words of the service: %v", said, found)
		}
	}
}

// TestNoEmailOfAnInstallSpeaksOfTheService: each kind that an install sends, in all its parts.
func TestNoEmailOfAnInstallSpeaksOfTheService(t *testing.T) { // ORG-AC29, ORG-R18, PAY-AC42
	t.Parallel()
	r, s, box, worker := mailRouter(t)
	if err := errors.Join(
		s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}),
		s.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Places", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}),
	); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"h1", "h2"} {
		if _, err := s.TakeHeldSubmission(store.Submission{ID: id, FormID: "f1", Data: map[string]string{"message": "A held one"}, CreatedAt: time.Now()}, 6, 6, nil, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	owner := admin(t, r)
	// One from somebody with a name and, let through, one without: the email says it in other words.
	must(t, newVisitor(t, r).post("/f/f1", url.Values{"name": {"Ada"}, "message": {"A new one"}}), http.StatusFound)
	must(t, owner.post("/admin/quarantine/h1/restore", nil), http.StatusSeeOther)
	must(t, newVisitor(t, r).post("/w/wl", url.Values{"email": {"ada@example.com"}}), http.StatusFound)
	box.Wait(t, 3)
	must(t, sendsLetter(t, owner, owner.get("/admin/waitlists/wl/broadcast"), url.Values{"subject": {"The doors"}, "body": {"They are open."}}), http.StatusFound)
	if _, err := worker.RunOnce(); err != nil {
		t.Fatal(err)
	}
	digest := &handler.Digest{Store: s, Mailer: worker.Mailer, To: "ops@example.com", BaseURL: site, Retention: 30}
	if sent, err := digest.Run(); !sent || err != nil {
		t.Fatalf("the daily summary: sent = %v, %v", sent, err)
	}
	for _, m := range box.Wait(t, 5) {
		e := m.Open(t)
		if found := speaksOfTheService(allOf(e)); len(found) > 0 {
			t.Errorf("ORG-AC29 the email %q says %s", e.Subject, strings.Join(found, "\n\t"))
		}
	}
}

// TestNoToolOfAnInstallSpeaksOfTheService: the greeting, the list, and what each tool answers,
// asked rightly and not.
func TestNoToolOfAnInstallSpeaksOfTheService(t *testing.T) { // ACT-AC50, ORG-AC29, ORG-R18, PAY-AC42
	t.Parallel()
	r, s, token := mcpRouter(t, "read", "write", "delete", "tag", "setup")
	if err := s.CreateForm(store.Form{ID: "zz-acme-f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []store.StepKind{store.StepSlack, store.StepWebhook, store.StepEmail} {
		if _, err := s.AddStep(store.Step{FormID: "zz-acme-f", Kind: kind, On: true, Target: "zz@example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	// comes puts the message there anew, for a tool before may have deleted it: each of its steps
	// has run, and one was done, one failed and one was left out.
	comes := func() {
		t.Helper()
		if err := s.DeleteSubmission("zz-acme-1"); err != nil && !errors.Is(err, store.ErrNotFound) {
			t.Fatal(err)
		}
		if _, err := s.TakeSubmission(store.Submission{ID: "zz-acme-1", FormID: "zz-acme-f", RawData: `{"message":"One"}`, CreatedAt: time.Now()}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		for kind, ended := range map[store.StepKind]string{
			store.StepSlack:   "state = 'done', said = 'Sent'",
			store.StepWebhook: "state = 'failed', why = 'refused', said = 'send webhook: status 404'",
			store.StepEmail:   "state = 'left_out', why = 'no_server'",
		} {
			if _, err := s.DB().Exec("UPDATE runs SET tries = 1, ended_at = '2026-12-21 04:20:00', "+ended+" WHERE submission_id = 'zz-acme-1' AND kind = ?", kind); err != nil {
				t.Fatal(err)
			}
		}
	}
	comes()
	calls := func(body, token string) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, mcpRequest(body, token))
		return w.Body.String()
	}
	var met []string
	check := func(what, text string) {
		t.Helper()
		in := "the tools"
		if what == "the greeting" {
			in = what
		}
		if text == "" {
			t.Errorf("%s is empty", what)
		}
		text, was := mayStay(t, in, text)
		met = append(met, was...)
		if found := speaksOfTheService(text); len(found) > 0 {
			t.Errorf("ORG-AC29 %s says %s", what, strings.Join(found, "\n\t"))
		}
	}
	check("the greeting", calls(initialize, token))
	check("the refusal of a token that is none", calls(initialize, "zz-none"))
	check("the list of the tools", calls(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, token))
	tools := toolsOf(t, r, token)
	if len(tools) < 12 {
		t.Errorf("there are %d tools, so this asks few", len(tools))
	}
	for _, one := range tools {
		for how, args := range map[string]map[string]any{"": one.args(), ", asked wrongly": {"form_id": "zz-nothing", "submission_id": "zz-nothing", "zz": 1}} {
			body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": one.Name, "arguments": args}})
			if err != nil {
				t.Fatal(err)
			}
			if how == "" {
				comes()
			}
			said := calls(string(body), token)
			check("the tool "+one.Name+how, said)
			if one.Name != "get_submission" || how != "" {
				continue
			}
			for _, step := range []string{"done", "It answered with status 404", "No mail server is set up"} {
				if !strings.Contains(said, step) {
					t.Errorf("ACT-AC50 an agent is not told %q of a step of the message, so this asks nothing of them: %s", step, said)
				}
			}
		}
	}
	allMet(t, met, func(in string) bool { return in == "the tools" || in == "the greeting" })
}

// TestNoCommandOfAnInstallSpeaksOfTheService: the help, each command that it names, asked with
// nothing and with a word too few, and what the server writes as it starts.
func TestNoCommandOfAnInstallSpeaksOfTheService(t *testing.T) { // ORG-AC29, ORG-R18, PAY-AC42
	t.Parallel()
	p := newProgram(t, forAnyFolder(t))
	p.start(t)
	p.stop()
	says := map[string]string{"the start": p.logged()}
	run := func(args ...string) string {
		out, _ := p.run(nil, args...).CombinedOutput() // most of them are refused, and say why
		says[strings.Join(args, " ")] = string(out)
		return string(out)
	}
	help := run("help")
	named := regexp.MustCompile(`(?m)^  formward (\w+) <cmd>(?: \[args\])? +(.+)$`).FindAllStringSubmatch(help, -1)
	if len(named) < 3 {
		t.Fatalf("the help names %d commands: %s", len(named), help)
	}
	for _, one := range named {
		run(one[1])
		for _, sub := range strings.Split(one[2], ", ") {
			run(one[1], sub)
			run(one[1], sub, "zz-nobody")
		}
	}
	for _, args := range everyCommand {
		run(args...)
	}
	for what, text := range says {
		if text == "" && what != "user list" {
			t.Errorf("%q says nothing", what)
		}
		if found := speaksOfTheService(text); len(found) > 0 {
			t.Errorf("ORG-AC29 %q says %s", what, strings.Join(found, "\n\t"))
		}
	}
}

// guides are the files that whoever runs an install reads: the first page, each guide that it
// or another guide leads to, and the files that are copied and filled in.
func guides(t *testing.T) (all []string) {
	t.Helper()
	all = []string{"README.md", "SECURITY.md", "docs/index.html", ".env.example"}
	composed, err := filepath.Glob("docker-compose*.yml")
	if err != nil || len(composed) == 0 {
		t.Fatalf("no compose file: %v", err)
	}
	all = append(all, composed...)
	links := regexp.MustCompile(`\]\(([\w./-]+\.md)(?:#[\w-]*)?\)`)
	for i := 0; i < len(all); i++ {
		for _, m := range links.FindAllStringSubmatch(contentOf(t, all[i]), -1) {
			to := path.Join(path.Dir(all[i]), m[1])
			if strings.HasPrefix(to, "docs/") && !slices.Contains(all, to) {
				all = append(all, to)
			}
		}
	}
	return all
}

// TestNoGuideOfAnInstallSpeaksOfTheService: what stands in them for the hosted service alone
// belongs in a guide of its own, which none of these leads to.
func TestNoGuideOfAnInstallSpeaksOfTheService(t *testing.T) { // ORG-AC29, ORG-R18, PAY-AC42
	t.Parallel()
	all := guides(t)
	if len(all) < 12 {
		t.Errorf("only %q are guides", all)
	}
	var met []string
	for _, file := range all {
		text, was := mayStay(t, file, contentOf(t, file))
		met = append(met, was...)
		for _, one := range speaksOfTheService(text) {
			t.Errorf("ORG-AC29 %s has %s", file, one)
		}
	}
	allMet(t, met, func(in string) bool { return strings.Contains(in, ".") })
}

// TestAnUpgradeGainsOnlyWhatTheDesignNames: the program is started on the data of 1.3.0, and
// once again. The first start adds the columns, the tables and the indexes of the designs,
// each empty but for the links in the emails it sends, and the second adds nothing. What the old rows hold is in upgrade_data_test.go.
func TestAnUpgradeGainsOnlyWhatTheDesignNames(t *testing.T) { // LCH-AC15, ORG-AC29, GRD-R3, ACT-R20
	t.Parallel()
	old, before, after := upgraded(t)
	columns := func(file string) (all []string) {
		for table, names := range tables(t, openRead(t, file)) {
			for _, name := range names {
				all = append(all, table+"."+name)
			}
		}
		slices.Sort(all)
		return all
	}
	others := func(file string) (all []string) {
		if err := support.Each(openRead(t, file), "SELECT type || ' ' || name || ' on ' || tbl_name FROM sqlite_master WHERE type != 'table' ORDER BY tbl_name, name", func(row []string) error {
			all = append(all, row[0])
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return all
	}
	since := func(was, is []string) []string {
		return slices.DeleteFunc(slices.Clone(is), func(one string) bool { return slices.Contains(was, one) })
	}
	want := []string{
		"connections.address", "connections.api_key", "connections.key_until", "connections.kind", "connections.lost_at", "connections.lost_why", "connections.since",
		"deliveries.waits_until", // phase 6: until when an email that was not taken waits
		"form_fields.form_id", "form_fields.kind", "form_fields.name", "form_fields.place", "form_fields.required",
		"forms.came_in", "forms.chosen_fields", "forms.had_messages", "forms.made_at", "forms.made_by", "forms.ready_button", "forms.ready_colours", "forms.ready_thanks", "forms.ready_title", "forms.steps_made", "forms.trap",
		"freebie_files.bytes", "freebie_files.file", "freebie_files.freebie_id", "freebie_files.piece",
		"freebies.body", "freebies.file", "freebies.form_id", "freebies.id", "freebies.link", "freebies.link_at", "freebies.link_by", "freebies.link_name", "freebies.link_waits", "freebies.name", "freebies.since", "freebies.size", "freebies.subject",
		"gift_keys.key", "gift_keys.submission_id", "gift_keys.until", "gifts.email", "gifts.form_id", "gifts.freebie_id", "gifts.key", "gifts.name", "gifts.on_page", "gifts.person", "gifts.submission_id", "gifts.until",
		"runs.claimed_until", "runs.ended_at", "runs.for_tag", "runs.id", "runs.kind", "runs.not_before", "runs.place", "runs.said", "runs.state", "runs.step_id", "runs.submission_id", "runs.tries", "runs.why",
		"runs_taken_off.run_id", "runs_taken_off.waitlist_id", // design §2: whom the owner took off, so that no later try adds them
		"settings.name", "settings.value", // whether visitors see the name of the service (ACT-AC40)
		"steps.added_at", "steps.added_by", "steps.added_token", "steps.fields", "steps.form_id", "steps.id", "steps.is_on", "steps.kind", "steps.on_for_tag", "steps.only_tag", "steps.place", "steps.target", "steps.waits",
		"submissions.chat_notice", "submissions.chat_tries", "submissions.chat_until", "submissions.held_until",
		"submissions.send_tries", "submissions.sending_until", "submissions.sent_key", "submissions.unread_text", "submissions.waits_until",
		"tags.by_agent", "tags.form_id", "tags.key", "tags.name", "tags.submission_id", "tags.tagged_at", // phase 5, design §2
		"tally.accepted", "tally.held", "tally.month",
		"waitlist_entries.confirm_owed", "waitlist_entries.leave_key", "waitlist_entries.left_at", "waitlist_entries.send_tries", "waitlist_entries.sending_until", "waitlist_entries.waits_until",
		"waitlist_left.left_at", "waitlist_left.person", "waitlist_left.waitlist_id", // design §2, left_people: who left and was removed
		"waitlists.came_in",
	}
	gained := since(columns(before), columns(after))
	if !slices.Equal(gained, want) {
		t.Errorf("ORG-AC29 it gained the columns %q, want %q", gained, want)
	}
	if lost := since(columns(after), columns(before)); len(lost) > 0 {
		t.Errorf("GRD-R3 it lost %q", lost)
	}
	now := openRead(t, after)
	for _, one := range gained {
		table, column, _ := strings.Cut(one, ".")
		if table == "steps" || one == "forms.steps_made" {
			continue // what each form's settings were made of (upgrade_steps_test.go)
		}
		if one == "forms.trap" { // the trap of every copy of the code that is on a website
			if n := value(t, now, "SELECT count(*) FROM forms WHERE trap <> '_honeypot'"); n != "0" {
				t.Errorf("ORG-AC29 %s is another one in %s rows", one, n)
			}
			continue
		}
		if one == "waitlist_entries.leave_key" {
			continue // below
		}
		if one == "forms.had_messages" { // not by the upgrade: a start empties old quarantine, and notes that it did
			left := value(t, now, "SELECT json_group_array(id) FROM submissions")
			forms := value(t, openRead(t, before), "SELECT count(DISTINCT form_id) FROM submissions WHERE id NOT IN (SELECT value FROM json_each(?))", left)
			if n := value(t, now, "SELECT count(*) FROM forms WHERE had_messages = 1"); n != forms {
				t.Errorf("ORG-AC29 %s is filled in %s rows, and messages of %s forms were deleted since", one, n, forms)
			}
			continue
		}
		if n := value(t, now, "SELECT count(*) FROM "+table+" WHERE coalesce("+column+", '') NOT IN ('', 0, '0')"); n != "0" {
			t.Errorf("ORG-AC29 %s is filled in %s rows", one, n)
		}
	}
	// The upgrade makes nobody a link to leave. It is made with the first email to somebody, and the
	// first start goes on with those that were not sent yet.
	const list = "SELECT coalesce(group_concat(who, ', '), '') FROM (SELECT %s AS who FROM %s ORDER BY who)"
	waited := value(t, openRead(t, before), fmt.Sprintf(list, "DISTINCT b.waitlist_id || ' ' || d.email", "deliveries d JOIN broadcasts b ON b.id = d.broadcast_id WHERE d.status = 'pending'"))
	if waited == "" {
		t.Error("nobody waited for an email, so this tests less than it says")
	}
	if have := value(t, now, fmt.Sprintf(list, "waitlist_id || ' ' || email", "waitlist_entries WHERE leave_key <> ''")); have != waited {
		t.Errorf("ACT-R20, design §2: a link to leave have %q, want those who were sent an email: %q", have, waited)
	}
	was := slices.DeleteFunc(since(others(before), others(after)), func(one string) bool { return strings.Contains(one, " sqlite_autoindex_") }) // a key's, which its table brings
	if want := []string{
		"index idx_deliveries_due on deliveries", // phase 6: those that wait for nothing go first
		"index idx_gift_keys_gift on gift_keys",  // phase 4: the keys of the emails of one gift
		"index idx_gifts_person on gifts",        // phase 4: whether a box has a freebie already
		"index idx_runs_step on runs",            // phase 4: the settings of a form ask which of its steps fail (TestWhichStepsFailIsAskedOfTheirRunsAlone)
		"index idx_runs_waiting on runs",
		"index idx_steps_form_id on steps",
		"trigger forms_had_messages on submissions", // phase 5: a form of which a message was deleted had one
		"index idx_submissions_waiting on submissions",
		"index idx_tags_form on tags",                              // phase 5: how many messages of an inbox have a tag
		"index idx_waitlist_entries_email on waitlist_entries",     // phase 1: one person, however the address is written
		"index idx_waitlist_entries_leave_key on waitlist_entries", // phase 4: each look at a link asks by it
		"index idx_waitlist_entries_owed on waitlist_entries",      // phase 4: the next that is due is asked often
		"index idx_waitlist_entries_waiting on waitlist_entries",
	}; !slices.Equal(was, want) {
		t.Errorf("ORG-AC29 it gained %q beside the columns, want %q", was, want)
	}

	whole := func(file string) string {
		return value(t, openRead(t, file), "SELECT group_concat(type || ' ' || name || ' ' || coalesce(sql, ''), char(10)) FROM (SELECT * FROM sqlite_master ORDER BY type, name)")
	}
	p := asOwned(t, postbox.Open(t))
	again := p.data(oldData)
	if err := os.WriteFile(again, []byte(contentOf(t, after)), 0o600); err != nil {
		t.Fatal(err)
	}
	p.startOld(t, old)
	p.stop()
	inOneFile(t, openOld(t, again))
	if was, is := whole(after), whole(again); was != is {
		t.Errorf("GRD-R3 a second start changed what the file is made of:\n%s\nwas\n%s", is, was)
	}
}

// TestNothingThatAFormDoesSpeaksOfTheService: each page of an install whose form does everything, with each
// step done and with each refused, what a visitor sees, and every email that came of it: with our name before
// visitors and without it. Its messages have tags, what an agent added waits, and agents are on or off.
func TestNothingThatAFormDoesSpeaksOfTheService(t *testing.T) { // ACT-AC50, ORG-AC29, PAY-AC42, TAG-AC18, TAG-R12
	t.Parallel()
	for name, tc := range map[string]struct{ mails, named, agents bool }{
		"all goes well": {true, false, true}, "nothing does, and no mail server": {false, false, false},
		"all goes well, with our name": {true, true, false}, "nothing does, and no mail server, with our name": {false, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mails := tc.mails
			o, c := wholeWay(t, mails, priceList, func(d *serverDeps) { d.cfg.MCPEnabled, d.cfg.MCPOAuth = tc.agents, tc.agents })
			c.v.showsName("ACT-AC50", tc.named)
			if !mails {
				for _, who := range []string{"slack", "discord", "webhook", "twenty"} {
					o.answers(who, http.StatusNotFound)
				}
			}
			v, page := fillsInThere(t, c.r, 1, "f1", typedBy("Elif Demir", "elif@example.com"))
			id := value(t, c.s.DB(), "SELECT id FROM submissions")
			c.tries(id)
			check := func(what, text string) {
				t.Helper()
				// The one price is that of the list that is given.
				text = strings.NewReplacer("Price list 2027", "", "the price list, please", "").Replace(text)
				if found := speaksOfTheService(text); len(found) > 0 {
					t.Errorf("ACT-AC50 %s says %s", what, strings.Join(found, "\n\t"))
				}
			}
			// What agents set up and did, so that the pages of it are looked at too.
			agentAdds(t, c.s, "f1", "", "webhook https://hooks.example.com/zz")
			agentAdds(t, c.s, "f1", "Sales lead", "email orders@boxworks.example")
			c.sql("UPDATE freebies SET link_waits = 'https://boxworks.example/guide', link_name = 'Price list 2027', link_by = '" + formBuilder + "', link_at = datetime('now')")
			hasTags(t, c.s, id, "Support")
			if _, err := c.s.Tag(id, "Sales lead", true, time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, _, err := c.s.CreateAPIToken(theAdmin(t, c.s).ID, "Sorter", []string{"read", "tag", "setup"}, nil, 0); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"build-a-form.md", "sort-by-intent.md", "spam-that-learns.md"} {
				check(file, must(t, c.v.get("/admin/skills/"+file), http.StatusOK).body)
			}
			all := append(everyPage(c, id), theBranding, filterOf("f1", "Sales lead"), filterOf("f1", "zz-nobody"))
			areAllPages(t, c.r, all)
			for _, path := range all {
				a := must(t, c.v.get(path), http.StatusOK)
				check(path, a.words)
				if strings.Contains(a.body, "/admin/plan") {
					t.Errorf("ACT-AC50 %s leads to a plan", path)
				}
			}
			for _, path := range []string{page.path, "/f/f1/thanks", "/f/f1/form"} {
				a := must(t, v.get(path), http.StatusOK)
				check(path, a.words)
				saysItOnce(t, "ACT-AC50", a, tc.named)
			}
			got := o.box.Got()
			for _, m := range got {
				e := m.Open(t)
				check("the email "+e.Subject, allOf(e))
			}
			if want := map[bool]int{true: 3}[mails]; len(got) != want {
				t.Errorf("ACT-AC50 there are %d emails, want %d", len(got), want)
			}
		})
	}
}

// areAllPages fails for each page behind the sign-in that is none of these addresses.
func areAllPages(t *testing.T, r http.Handler, paths []string) {
	t.Helper()
	apart := []string{
		"/admin/login",
		"/admin/forms/{id}/export", "/admin/waitlists/{id}/export", "/admin/backups/export", "/admin/skills/{file}", // files
		"/admin/waitlists/{id}/broadcasts/{bid}", // the letters have their own test
	}
	any := regexp.MustCompile(`\\\{\w+\\\}`)
	if err := chi.Walk(r.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method != http.MethodGet || !strings.HasPrefix(route, "/admin") || slices.Contains(apart, route) {
			return nil
		}
		is := regexp.MustCompile("^" + any.ReplaceAllString(regexp.QuoteMeta(route), `[^/]+`) + `(\?.*)?$`)
		if !slices.ContainsFunc(paths, is.MatchString) {
			t.Errorf("nobody looks at the page %s: name it in everyPage", route)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
