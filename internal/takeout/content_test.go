package takeout_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// someOfAll puts into Acme some of everything that an organization can have.
func (o *office) someOfAll() {
	o.t.Helper()
	s := o.own
	o.must(s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "hello@acme.example", Redirect: "https://acme.example/thanks", WebhookURL: "https://hooks.example/zz-secret", WebhookFormat: "slack", SpamThreshold: 7}))
	o.form(s, "f2", "Quotes")
	o.must(s.SaveFields("f1", fields.Rules{List: []fields.Field{{Name: "name", Kind: fields.Text, Required: true}, {Name: "message", Kind: fields.Long}}}, "website"))
	o.must(s.SaveFreebie(store.Freebie{FormID: "f1", Name: "list.pdf", Subject: "Your list", Since: noon}, strings.NewReader("a list")))
	for i, name := range []string{"Jane", "Jim", "Joan"} {
		o.accepts(s, "f1", fmt.Sprint("m", i+1), time.Duration(i+1)*time.Hour, map[string]string{"name": name, "message": "Hello from " + name})
	}
	o.accepts(s, "f2", "m4", 4*time.Hour, map[string]string{"company": "Lind and Daughters"})
	o.must(s.MarkRead("m2"))
	o.holds(s, "f1", "h1", 5*time.Hour, map[string]string{"name": "Joe", "website": "http://links.example"}, store.NoLimit())
	o.must(s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch", Redirect: "https://acme.example/soon", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}))
	o.must(s.CreateWaitlist(store.Waitlist{ID: "w2", Name: "Nobody yet"}))
	o.joins(s, "w1", "e1", "first@visitors.example", 3*time.Hour, map[string]string{"city": "Oslo"})
	o.joins(s, "w1", "e2", "second@visitors.example", 2*time.Hour, nil)
	_, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "w1", Subject: "Doors open", Body: "Come in.\nIt is warm."}, nil)
	o.must(err)
	_, err = s.DB().Exec("UPDATE deliveries SET status = 'failed', attempts = 5, error = 'no such mailbox' WHERE email = 'second@visitors.example'")
	o.must(err)
	_, err = s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", "every week")
	o.must(err)
}

// TestTheFileHasEverythingOfAnOrganization, each message, held one, sign-up and email with the
// form or the waitlist that it is of.
func TestTheFileHasEverythingOfAnOrganization(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	o := newOffice(t)
	o.someOfAll()
	f := o.takes()

	forms := f.sheet("forms.csv")
	one := forms.row("id", "f1")
	for column, want := range map[string]string{"name": "Contact", "notifies": "hello@acme.example", "redirect": "https://acme.example/thanks",
		"webhook": "set", "webhook_format": "slack", "spam_threshold": "7"} {
		if got := forms.cell(one, column); got != want {
			t.Errorf("PAY-AC34 the form has %q as its %s, want %q", got, column, want)
		}
	}
	if got := forms.cell(forms.row("id", "f2"), "webhook"); got != "" {
		t.Errorf("PAY-AC34 of a form without a webhook the file says %q", got)
	}

	quotes := forms.row("id", "f2")
	if got := []string{forms.cell(one, "accepts"), forms.cell(one, "trap"), forms.cell(quotes, "accepts"), forms.cell(quotes, "trap")}; !slices.Equal(got, []string{"chosen fields", "website", "any field", "_honeypot"}) {
		t.Errorf("ACT-R12 what the forms accept, and their traps, are %q", got)
	}
	if got := f.sheet("fields.csv").rows; fmt.Sprint(got) != "[[f1 Contact 1 name text true] [f1 Contact 2 message long false]]" {
		t.Errorf("ACT-R12 the chosen fields are %q", got)
	}

	in := f.messages("f1")
	if got := in.all("id"); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"m1", "m2", "m3"}) {
		t.Errorf("PAY-AC34 the first form has the messages %q, want its three", got)
	}
	jim := in.row("id", "m2")
	for column, want := range map[string]string{"form": "Contact", "submitted_at": "2031-03-10T10:00:00Z", "ip": "203.0.113.5", "read": "true"} {
		if got := in.cell(jim, column); got != want {
			t.Errorf("PAY-AC34 a message has %q as its %s, want %q", got, column, want)
		}
	}
	if in.field(jim, "name") != "Jim" || in.field(jim, "message") != "Hello from Jim" || in.cell(in.row("id", "m1"), "read") != "false" {
		t.Errorf("PAY-AC34 the messages are %q", in.rows)
	}
	other := f.messages("f2")
	if len(other.rows) != 1 || other.field(other.rows[0], "company") != "Lind and Daughters" || other.cell(other.rows[0], "form") != "Quotes" {
		t.Errorf("PAY-AC34 the second form has %q", other.rows)
	}

	held := f.held("f1")
	joe := held.row("id", "h1")
	if held.cell(joe, "form") != "Contact" || held.field(joe, "name") != "Joe" || held.cell(joe, "score") != "9" || held.cell(joe, "threshold") != "5" ||
		held.cell(joe, "held_since") != "2031-03-10T07:00:00Z" {
		t.Errorf("PAY-AC34 the held one is %q", joe)
	}
	for _, why := range []string{"website", "http://links.example"} {
		if got := held.cell(joe, "reasons"); !strings.Contains(got, why) {
			t.Errorf("PAY-AC34 why it is held is %q, without %q", got, why)
		}
	}
	if len(held.rows) != 1 || len(f.held("f2").rows) != 0 {
		t.Errorf("PAY-AC34 the forms have %d and %d held ones, want 1 and 0", len(held.rows), len(f.held("f2").rows))
	}

	lists := f.sheet("waitlists.csv")
	launch := lists.row("id", "w1")
	if lists.cell(launch, "name") != "Launch" || lists.cell(launch, "redirect") != "https://acme.example/soon" ||
		lists.cell(launch, "confirm_subject") != "You are in" || lists.cell(launch, "confirm_body") != "Thank you." {
		t.Errorf("PAY-AC34 the waitlist is %q", launch)
	}
	people := f.people("w1")
	for _, one := range []struct{ email, position, joined string }{{"first@visitors.example", "1", "2031-03-10T09:00:00Z"}, {"second@visitors.example", "2", "2031-03-10T10:00:00Z"}} {
		row := people.row("email", one.email)
		if people.cell(row, "position") != one.position || people.cell(row, "joined_at") != one.joined || people.cell(row, "waitlist") != "Launch" {
			t.Errorf("PAY-AC34 a sign-up is %q, want number %s of %q at %s", row, one.position, "Launch", one.joined)
		}
	}
	if got := people.field(people.row("position", "1"), "city"); got != "Oslo" || len(people.rows) != 2 {
		t.Errorf("PAY-AC34 the first of %d people is from %q, want Oslo, and two", len(people.rows), got)
	}

	sent, to := f.sheet("sent.csv"), f.sheet("sent-to.csv")
	letter := sent.row("id", "b1")
	if sent.cell(letter, "waitlist") != "Launch" || sent.cell(letter, "subject") != "Doors open" || sent.cell(letter, "body") != "Come in.\nIt is warm." {
		t.Errorf("PAY-AC34 what was sent is %q", letter)
	}
	failed := to.row("email", "second@visitors.example")
	if to.cell(failed, "sent_id") != "b1" || to.cell(failed, "status") != "failed" || to.cell(failed, "error") != "no such mailbox" || len(to.rows) != 2 {
		t.Errorf("PAY-AC34 whom it was sent to is %q", to.rows)
	}

	rules := f.sheet("rules.csv")
	if len(rules.rows) != 1 || !slices.Equal(rules.rows[0][:5], []string{"block", "domain", "spam.example", "every week", "0"}) {
		t.Errorf("PAY-AC34 the rules are %q", rules.rows)
	}
	members := f.sheet("members.csv")
	if got := members.all("email"); len(got) != 2 || members.cell(members.row("email", o.ada.Username), "role") != "owner" || members.cell(members.row("email", o.mia.Username), "role") != "member" {
		t.Errorf("PAY-AC34 the members are %q", members.rows)
	}
	f.says("PAY-AC34", "Organization: Acme", "Made: 2031-03-10T12:00:00Z")
}

// TestTheFileHasAsManyAsThePagesCount: more than fit on a page, or in one read.
func TestTheFileHasAsManyAsThePagesCount(t *testing.T) { // PAY-AC34
	t.Parallel()
	const many = 1203
	o := newOffice(t)
	o.form(o.own, "f1", "Contact")
	o.must(o.own.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Launch"}))
	for _, query := range []string{
		`INSERT INTO submissions (id, form_id, data, created_at) SELECT 'm' || n, 'f1', json_object('name', 'Person ' || n), datetime('2031-03-01', '+' || n || ' seconds') FROM i`,
		`INSERT INTO submissions (id, form_id, data, created_at, is_held, held_at) SELECT 'h' || n, 'f1', '{}', '2031-03-02 00:00:00', 1, '2031-03-02 00:00:00' FROM i`,
		`INSERT INTO waitlist_entries (id, waitlist_id, email, created_at) SELECT 'e' || n, 'w1', n || '@visitors.example', datetime('2031-03-01', '+' || n || ' seconds') FROM i`,
	} {
		_, err := o.own.DB().Exec("WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?) "+query, many)
		o.must(err)
	}
	f := o.takes()
	for what, s := range map[string]sheet{"messages": f.messages("f1"), "held ones": f.held("f1")} {
		each := map[string]bool{}
		for _, id := range s.all("id") {
			each[id] = true
		}
		if len(s.rows) != many || len(each) != many {
			t.Errorf("PAY-AC34 the file has %d %s, %d of them different, want %d", len(s.rows), what, len(each), many)
		}
	}
	people := f.people("w1")
	for i, row := range people.rows {
		if n := fmt.Sprint(i + 1); people.cell(row, "position") != n || people.cell(row, "email") != n+"@visitors.example" {
			t.Fatalf("PAY-AC34 row %s of the waitlist is %q", n, row)
		}
	}
	if len(people.rows) != many {
		t.Errorf("PAY-AC34 the file has %d people, want %d", len(people.rows), many)
	}
}

// TestAnOrganizationWithNothingGetsTheSameFiles, each with the names of its columns alone.
func TestAnOrganizationWithNothingGetsTheSameFiles(t *testing.T) { // PAY-AC34
	t.Parallel()
	o := newOffice(t)
	f := o.takes()
	if !slices.Equal(f.names, always) {
		t.Errorf("PAY-AC34 the file of an empty organization has %q, want %q", f.names, always)
	}
	for _, name := range always {
		if !strings.HasSuffix(name, ".csv") || name == "members.csv" {
			continue
		}
		if s := f.sheet(name); len(s.rows) != 0 || len(s.header) != s.fixed {
			t.Errorf("PAY-AC34 with nothing there %s has the columns %q and the rows %q", name, s.header, s.rows)
		}
	}
	f.says("PAY-AC34", "Waiting messages: 0", "Waiting sign-ups: 0", "Held messages over the plan: 0")

	o.form(o.own, "f1", "Contact")
	f = o.takes()
	if in, held := f.messages("f1"), f.held("f1"); len(in.rows)+len(held.rows) != 0 {
		t.Errorf("PAY-AC34 a form without messages has %q and %q", in.rows, held.rows)
	}
}

// TestTheFileSaysWhenItWasMade by the clock of the computer, where the service has no other one.
func TestTheFileSaysWhenItWasMade(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	o := newOffice(t)
	o.Now = nil // as the program has it
	from := time.Now().Add(-time.Second)
	about := o.takes().all["about.txt"]
	_, made, _ := strings.Cut(about, "Made: ")
	made, _, _ = strings.Cut(made, "\n")
	if at, err := time.Parse(time.RFC3339, strings.TrimSpace(made)); err != nil || at.Before(from) || at.After(time.Now()) {
		t.Errorf("PAY-AC34 the file says that it was made %q, want now: %v", made, err)
	}
}

// TestWhatWaitsIsOnlyANumber: of a message over the limit of the month, of such a sign-up, and of
// a held one over the allowance for spam nothing is told but how many there are.
func TestWhatWaitsIsOnlyANumber(t *testing.T) { // PAY-AC34, ORG-AC19, ORG-AC21
	t.Parallel()
	o := newOffice(t)
	o.someOfAll()
	none := store.Allow(noon, 0, 0, 14)
	hers := map[string]string{"name": "qq-wanda", "email": "qq-wanda@waits.example", "message": "qq-waits", "qq-field": "qq-x"}
	for _, id := range []string{"qq-w1", "qq-w2"} {
		sub := o.message("f1", id, time.Minute, hers)
		sub.IP = "2001:db8:99::1"
		if out, err := o.own.TakeSubmission(sub, none); err != nil || out != store.Waits {
			t.Fatalf("%s is %q, %v", id, out, err)
		}
	}
	for _, id := range []string{"qq-h1", "qq-h2", "qq-h3"} {
		sub := o.message("f1", id, time.Minute, hers)
		sub.IP = "2001:db8:99::2"
		out, err := o.own.TakeHeldSubmission(sub, 9, 5, []store.SpamSignal{{Check: screen.CheckBlocked, Field: "qq-field", Match: "qq-rule", Weight: 5}}, none)
		if err != nil || out != store.HeldHidden {
			t.Fatalf("%s is %q, %v", id, out, err)
		}
	}
	if j, err := o.own.TakeEntry(store.WaitlistEntry{ID: "qq-e1", WaitlistID: "w1", Email: "qq-willy@waits.example", RawData: `{"qq-field":"qq-y"}`, IP: "2001:db8:99::3"}, none); err != nil || !j.Waits {
		t.Fatalf("the sign-up is %+v, %v", j, err)
	}
	f := o.takes()
	f.says("PAY-AC34", "Waiting messages: 2", "Waiting sign-ups: 1", "Held messages over the plan: 3")
	f.hasNone("PAY-AC34", "qq-", "waits.example", "2001:db8:99:")
	if in, held, people := f.messages("f1"), f.held("f1"), f.people("w1"); len(in.rows) != 3 || len(held.rows) != 1 || len(people.rows) != 2 {
		t.Errorf("PAY-AC34 beside what waits there are %d messages, %d held ones and %d people; want 3, 1 and 2", len(in.rows), len(held.rows), len(people.rows))
	}
}

// TestTheFileHasNothingOfAnotherOrganization: Boxworks has forms and waitlists of the same names,
// and Mia is in both. Nothing says so.
func TestTheFileHasNothingOfAnotherOrganization(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	o := newOffice(t)
	o.someOfAll()
	alone := o.takes()
	s := o.others
	o.form(s, "zz-f", "Contact")
	o.accepts(s, "zz-f", "zz-m", time.Hour, map[string]string{"name": "Jane", "message": "zz-hello"})
	o.holds(s, "zz-f", "zz-h", time.Hour, map[string]string{"name": "Joe", "message": "zz-offer"}, store.NoLimit())
	o.must(s.CreateWaitlist(store.Waitlist{ID: "zz-w", Name: "Launch"}))
	o.joins(s, "zz-w", "zz-e", "first@visitors.example", time.Hour, map[string]string{"city": "zz-town"})
	_, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "zz-spam.example", "")
	o.must(err)
	f := o.takes()
	f.hasNone("PAY-AC34", "zz-boxworks", "zz-f", "zz-m", "zz-h", "zz-offer", "zz-town", "zz-spam", "zz-ben", o.box, o.ben.ID)
	for _, name := range f.names {
		if f.all[name] != alone.all[name] {
			t.Errorf("PAY-AC34 with another organization there %s is\n%.400q\nand was\n%.400q", name, f.all[name], alone.all[name])
		}
	}
}

// TestNothingInTheFileOpensAnything: no password, session, token, connected app or link, nor what
// is kept of one, and no address of a chat: whoever has that writes there.
func TestNothingInTheFileOpensAnything(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	o := newOffice(t)
	o.someOfAll()
	secrets := []string{"zz-secret", "hooks.example"}
	keeps := func(raw string, err error) {
		t.Helper()
		o.must(err)
		secrets = append(secrets, raw)
	}
	keeps(o.CreateSession(o.ada, time.Hour))
	token, _, err := o.For(o.acme).CreateAPIToken(o.ada.ID, "zz-secret-laptop", []string{"read"}, nil, 0)
	keeps(token, err)
	_, err = o.CreateOAuthClient("zz-secret-app", []string{"https://app.example/cb"}, []string{"authorization_code"})
	o.must(err)
	// What is kept of each stands in a column that is called so.
	for _, q := range []string{"SELECT password FROM users", "SELECT token_hash FROM sessions", "SELECT token_hash FROM api_tokens", "SELECT id FROM oauth_clients"} {
		rows, err := o.DB().Query(q)
		o.must(err)
		n := len(secrets)
		for rows.Next() {
			var one string
			o.must(rows.Scan(&one))
			secrets = append(secrets, one)
		}
		o.must(rows.Err())
		if len(secrets) == n {
			t.Fatalf("%q finds nothing, so this looks for too little", q)
		}
	}
	// An invite that waits: its link, and to whom it went.
	link, _, err := o.CreateInvite(service.Invite{Organization: o.acme, Email: "zz-secret-guest@people.example", Role: service.Member, By: o.ada.ID, Until: noon.Add(time.Hour)})
	keeps(link, err)
	f := o.takes()
	f.hasNone("PAY-AC34", secrets...)
	f.says("PAY-AC34", "Webhook addresses are not in this file, only whether a form has one.", "Passwords, access tokens and connected apps are not in this file.")
}
