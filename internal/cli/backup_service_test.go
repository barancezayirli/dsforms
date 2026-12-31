package cli

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "formward backup create" on the hosted service: a folder with the main database and one file
// for each organization (ORG-R19). The driver is in offices_test.go.

// wholeName is the start of the name that a whole copy has, and nothing else.
const wholeName = "formward-backup-"

// whole is every entry of the folder for copies that is called as a whole one.
func (o *offices) whole() (names []string) {
	o.t.Helper()
	return slices.DeleteFunc(o.inBackups(), func(name string) bool { return !strings.HasPrefix(name, wholeName) })
}

// inBackups is every entry of that folder, none when it isn't there.
func (o *offices) inBackups() (names []string) {
	o.t.Helper()
	entries, err := os.ReadDir(o.backups)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		o.t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// TestABackupOfTheServiceIsAWholeFolderOfIt: put in the place of the service's own folder it is
// the service, with everything each organization had.
func TestABackupOfTheServiceIsAWholeFolderOfIt(t *testing.T) { // ORG-AC31, ORG-R19
	o := newOffices(t)
	ids := []string{o.box, o.acme, o.pub}
	// Its database is made when somebody opens it for the first time, and not by a copy.
	never, err := o.CreateOrganization("Never zz", o.friend("ann").ID)
	o.must(err)
	was := map[string]kept{}
	for _, id := range ids {
		was[id] = o.kept(o.file(id))
	}
	addresses, usage := o.kept(o.main())["addresses"], o.kept(o.main())["usage"]
	before := dirstate.Of(t, filepath.Join(o.dir, "orgs"))

	var folder string
	said := logged(t, func() { folder = o.copies() })
	holdsWords(t, "the log", said)

	if name := filepath.Base(folder); filepath.Dir(folder) != o.backups || !regexp.MustCompile(`^`+wholeName+`\d{4}-\d\d-\d\d-\d{6}$`).MatchString(name) {
		t.Errorf("ORG-AC31 the copy is %s, want a folder with the time in its name in %s", folder, o.backups)
	}
	if got := o.inBackups(); len(got) != 1 {
		t.Errorf("ORG-AC31 beside it are %q, want the one copy", got)
	}
	var files []string
	o.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, strings.TrimPrefix(path, folder+"/"))
		}
		return err
	}))
	want := []string{"service.db"}
	for _, id := range ids {
		want = append(want, "orgs/"+id+".db")
	}
	slices.Sort(files)
	slices.Sort(want)
	if !slices.Equal(files, want) {
		t.Fatalf("ORG-AC31 the copy has the files %q, want %q", files, want)
	}
	if after := dirstate.Of(t, filepath.Join(o.dir, "orgs")); after != before {
		t.Errorf("ORG-AC31 the databases of the organizations are not as before it:\n%s\nwere:\n%s", after, before)
	}
	if left := namesIn(t, os.Getenv("TMPDIR")); len(left) > 0 {
		t.Errorf("ORG-AC31 it leaves %q in the temporary folder", left)
	}

	for _, id := range ids {
		if diff := differs(content(was[id]), content(o.kept(filepath.Join(folder, "orgs", id+".db")))); diff != "" {
			t.Errorf("ORG-AC31 the copy of %s is not what it had:\n%s", id, diff)
		}
	}
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := service.Open(folder)
	if err != nil {
		t.Fatalf("ORG-AC31 the copy is no folder of the service: %v", err)
	}
	defer again.Close()
	if diff := differs(kept{"addresses": addresses, "usage": usage}, o.kept(filepath.Join(folder, "service.db")), "addresses", "usage"); diff != "" {
		t.Errorf("ORG-AC31 the copy of the main database is not what there was:\n%s", diff)
	}
	if _, err := again.CheckPassword("ada@people.example", passphrase); err != nil {
		t.Errorf("ORG-AC31 nobody can sign in to the copy: %v", err)
	}
	if one, err := again.Organization(never.ID); err != nil || !one.DatabaseToMake {
		t.Errorf("ORG-AC31 who never had a database is %+v, %v in the copy; want that it is still to be made", one, err)
	}
	for _, id := range ids {
		s, err := store.OpenWorkThere(filepath.Join(folder, "orgs", id+".db"))
		if err != nil {
			t.Errorf("ORG-AC31 the copy of %s can't be used: %v", id, err)
			continue
		}
		o.must(s.Close())
	}
}

// friend is one more person with an account.
func (o *offices) friend(name string) access.User {
	o.t.Helper()
	u, err := o.CreateAccount(name+"@people.example", passphrase, "2027-01")
	o.must(err)
	return u
}

// What a copy of the main database holds, and what it is stripped of. A new table is in one of
// the two: does anything in it let somebody in, or do something for them?
var (
	inACopy = strings.Fields("users terms_accepted plans organizations members leavers former_emails addresses exceptions usage rounds to_look_at mail_due limit_emails notice_addresses extras subscription_extras emails_used exports steps_due stripe_mistakes subscriptions deleted_organizations second_subscriptions stripe_warnings changes missing_payments payment_emails stopped_extras service_log daily counted_accounts counted_organizations announcements announced_to announced_before paid_checks paid_night deletion_letters")
	inNone  = strings.Fields("sessions api_tokens oauth_clients oauth_auth_codes oauth_grants oauth_refresh_tokens oauth_looks email_links invites stripe_news checkouts watched_purchases owner_tokens owner_clients owner_auth_codes owner_grants owner_refresh_tokens owner_looks deletions_asked")
)

// TestNothingInACopyLetsAnybodyIn: no session, token, connected app, link of an email or invite
// that works is in any file of it, nor what is kept of one, not even where a row once was.
func TestNothingInACopyLetsAnybodyIn(t *testing.T) { // ORG-AC31, ORG-R19
	o := newOffices(t)
	hour := time.Hour
	raw := map[string]string{}
	keeps := func(what, secret string, err error) {
		t.Helper()
		o.must(err)
		raw[what] = secret
	}
	session, err := o.CreateSession(o.ada, 24*hour)
	keeps("a session", session, err)
	token, _, err := o.For(o.box).CreateAPIToken(o.ada.ID, "zz-laptop", []string{"read"}, nil, 0)
	keeps("a token", token, err)
	app, err := o.CreateOAuthClient("zz-app", []string{"https://app.example/cb"}, []string{"authorization_code", "refresh_token"})
	o.must(err)
	code := func() string {
		c, err := o.For(o.box).CreateAuthCode(access.AuthCode{ClientID: app.ID, UserID: o.ada.ID, RedirectURI: "https://app.example/cb", CodeChallenge: "x"})
		keeps("a code", c, err)
		return c
	}
	o.puts(o.main(), "oauth_looks", record{"client_id": app.ID, "user_id": o.ada.ID, "until": "2027-03-16 03:30:00"})
	pair, err := o.ExchangeAuthCode(code(), func(access.AuthCode) bool { return true })
	keeps("an app", pair.Access, err)
	keeps("an app for later", pair.Refresh, err)
	code()
	// The agent of whoever runs the service, with all it is kept by.
	agent, err := o.Agents.CreateOAuthClient("zz-agent", []string{"https://agent.example/cb"}, []string{"authorization_code", "refresh_token"})
	o.must(err)
	agents := func() string {
		c, err := o.Agents.CreateAuthCode(access.AuthCode{ClientID: agent.ID, UserID: o.ada.ID, RedirectURI: "https://agent.example/cb", CodeChallenge: "x"})
		keeps("a code of an agent", c, err)
		return c
	}
	let, err := o.Agents.ExchangeAuthCode(agents(), func(access.AuthCode) bool { return true })
	keeps("an agent", let.Access, err)
	keeps("an agent for later", let.Refresh, err)
	agents()
	o.must(access.LookedAt(o.Agents, agent.ID, o.ada.ID, then.Add(24*hour)))
	// What is counted of a day, with the number that an address that refused an email is kept as.
	o.must(o.CountFailedStep(o.box, "refuses@people.example"))
	for purpose, email := range map[service.LinkFor]string{service.ResetPassword: o.eve.Username, service.ChangeEmail: "eve2@people.example"} {
		link, err := o.CreateLink(service.Link{UserID: o.eve.ID, For: purpose, Email: email, Until: then.Add(hour)})
		keeps("a link to "+string(purpose), link, err)
	}
	invite, _, err := o.CreateInvite(service.Invite{Organization: o.box, Email: "new@people.example", Role: service.Admin, By: o.ada.ID, Until: then.Add(24 * hour)})
	keeps("an invite", invite, err)
	o.must(o.RoundDone(then.Add(-24 * hour)))
	o.must(o.MailDue(o.box, then))
	o.must(o.StepsDue(o.box, then))
	o.must(o.NoteLimit(service.LimitEmail{Organization: o.box, Month: "2027-03", Kind: service.OverLimit, Limit: 9}, []string{o.ada.ID}, false))
	o.must(o.NotePayment(o.box, then, []string{o.ada.ID}))
	_, err = o.DB().Exec("INSERT INTO missing_payments (organization_id, subscription, since, invoice, disputed, confirm, tried, refused_kind, refused_brand, refused_last4) "+
		"VALUES (?, 'sub_1', 1, 'in_1', 0, 0, '', '', '', '')", o.box)
	o.must(err)
	more, err := o.exception("7")
	o.must(err)
	o.must(o.SetException(more))
	o.must(support.HasExtra(o.DB(), o.box, "email", plan.Extra{Emails: 9}, time.Time{}))
	// That a file with everything was made, which itself is in no copy (TestACopyOfTheServiceHasNoFile).
	o.puts(o.main(), "exports", record{"id": "zz-export", "organization_id": o.box, "user_id": o.ada.ID, "asked_at": "2027-03-15 03:30:00",
		"state": "ready", "name": "boxworks-2027-03-15.zip", "size": "9", "until": "2027-03-22 23:59:59"})
	_, _, err = o.TakeEmail(o.box)
	o.must(err)
	join, _, err := o.CreateInvite(service.Invite{Organization: o.box, Email: o.mia.Username, Role: service.Member, By: o.ada.ID, Until: then.Add(hour)})
	o.must(err)
	_, err = o.Join(join, o.mia.ID)
	o.must(err)
	o.must(o.RemoveMember(o.box, o.mia.ID, o.ada.ID))
	// A yes is kept; the link that works is not (TestACopyHasNoLinkThatSaysYes).
	asked, err := o.NewNoticeLink(o.box, "sales@people.example", then.Add(time.Hour), false, func() (func(), bool) { return func() {}, true })
	o.must(err)
	_, _, err = o.SayYes(asked.Secret)
	o.must(err)

	// After a restore Stripe is asked anew, so what it told before is none of a copy's (PAY, design §2).
	o.must(o.NoteNews(pay.News{ID: "evt_zz", Kind: "product.updated", About: pay.TheProducts, At: then}))

	_, err = o.KeepMistakes([]pay.Mistake{{Why: "made up"}})
	o.must(err)

	// Who somebody is at Stripe and what they have paid is in a copy: a restore asks Stripe with it.
	o.must(o.KeepCustomer(o.box, "cus_zz"))
	// The address of a payment page lets anybody pay on it who has it.
	o.must(o.KeepCheckout(o.box, service.Checkout{Key: "zz-key", By: o.ada.ID, Plan: "zz-plan", Prices: []string{"price_zz"}, Page: "cs_zz", URL: "https://pay.example/c/cs_zz", Since: then}))
	// What an owner chose of the plan and isn't finished is done after a restore too. The page where the
	// bank wants it confirmed is in no copy (TestACopyKeepsWhatWasChosenWithoutItsPage).
	o.must(o.KeepPaidChange(o.box, service.PaidChange{Key: "zz-change", Kind: service.ChangeLess, Plan: "zz-plan", After: []pay.Price{}, Turn: then}))
	// So does an extra that an owner stopped: it does not go on by a restore.
	o.must(o.KeepStoppedExtras(o.box, []string{"prod_zz"}))
	// A purchase that is looked for is not: after a restore Stripe is asked what there is.
	o.must(o.Watch(o.box, service.PaidChange{Key: "zz-wish", Kind: service.ChangeMore, Turn: then}))
	o.must(o.NoteDeleted("org-gone"))
	// And so is what is still to be paid back, and what whoever runs the service knows.
	o.must(o.NoteSecond(service.Second{Subscription: "sub_zz", Customer: "cus_zz", Organization: o.box}))
	o.must(o.NoteWarned("zz"))
	o.must(o.FirstFormMade(o.box)) // which gives whoever made it a number
	o.must(o.KeepPaidCheck(o.box, service.PaidCheck{Looked: then, Differs: "paid Big, has Small", Month: then}))
	o.must(o.PaidNightDone(then))
	// Whom an email to many has reached is in a copy, so that a restore tells nobody twice.
	_, _, err = o.Tell(service.Telling{Subject: "zz-told", Text: "zz-told"})
	o.must(err)
	o.must(o.NoteHelpers([]service.Seen{{Name: "zz-helper"}}))
	// A deletion that waits for a person's yes is in no copy, and an email of one that was done is.
	_, err = o.AskDeletion(service.AskOrganization, o.box, "zz-reason", service.By{Person: o.eve.ID})
	o.must(err)
	o.puts(o.main(), "deletion_letters", record{"asked": "zz-asked", "user_id": o.ada.ID, "email": o.ada.Username, "name": "Boxworks", "reason": "zz-reason", "at": "2027-03-15 03:30:00"})
	// That it is suspended, why, and by whom: a restore opens no organization that was closed.
	_, err = o.Suspend(o.box, "zz-reason", service.By{Person: o.eve.ID})
	o.must(err)

	was := o.kept(o.main())
	folder := o.copies()
	is := o.kept(filepath.Join(folder, "service.db"))
	for n, r := range is["changes"] { // when the copy was made is in it alone (TestACopyKeepsWhatWasChosenWithoutItsPage)
		if n < len(was["changes"]) {
			r["copied_at"] = was["changes"][n]["copied_at"]
		}
	}
	for table, rows := range was {
		switch keeps, strips := slices.Contains(inACopy, table), slices.Contains(inNone, table); {
		case keeps == strips:
			t.Errorf("ORG-AC31 the table %s of the main database is not known here: may a copy have it?", table)
		case len(rows) == 0:
			t.Errorf("%s has no row, so this tests nothing of it", table)
		case strips && len(is[table]) > 0:
			t.Errorf("ORG-AC31 %d rows of %s are in the copy", len(is[table]), table)
		case keeps && differs(was, is, table) != "":
			t.Errorf("ORG-AC31 the copy differs:\n%s", differs(was, is, table))
		}
	}
	for _, name := range append(slices.Clone(inACopy), inNone...) {
		if _, ok := was[name]; !ok {
			t.Errorf("the main database has no table %s", name)
		}
	}
	secrets := map[string]string{}
	for what, secret := range raw {
		secrets[what] = secret
	}
	for _, table := range inNone {
		for _, r := range was[table] {
			for column, value := range r {
				if strings.Contains(column, "hash") && value != "" {
					secrets[table+"."+column] = value
				}
			}
		}
	}
	if len(secrets) < len(raw)+5 {
		t.Fatalf("only %d secrets are looked for", len(secrets))
	}
	o.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		for what, secret := range secrets {
			if strings.Contains(string(content), secret) {
				t.Errorf("ORG-AC31 %s is still to be read in %s", what, filepath.Base(path))
			}
		}
		return err
	}))
	if diff := differs(was, o.kept(o.main())); diff != "" {
		t.Errorf("ORG-AC31 the service itself lost something by it:\n%s", diff)
	}
}

// TestACopyKeepsWhatWasChosenWithoutItsPage: a change of the plan that waits for the bank is in a
// copy, so that what was noted before is noted again after a restore. Its page isn't, not even where
// it once was: whoever has its address can pay on it.
func TestACopyKeepsWhatWasChosenWithoutItsPage(t *testing.T) { // PAY-AC13, ORG-AC31, ORG-R19
	o := newOffices(t)
	const page = "https://invoice.example/i/zz-secret-page"
	price := func(id string) []pay.Price { return []pay.Price{{ID: "price_" + id, Product: "prod_" + id}} }
	o.must(o.KeepPaidChange(o.box, service.PaidChange{Key: "zz-change", Kind: service.ChangeMore, Plan: "zz-plan", Prices: price("huge"),
		Before: price("small"), After: price("mail"), Turn: then.Add(time.Hour), Page: page, Until: then}))
	was := o.kept(o.main())["changes"]
	folder := o.copies()
	is := o.kept(filepath.Join(folder, "service.db"))["changes"]
	if len(was) != 1 || was[0]["page"] != page || len(is) != 1 {
		t.Fatalf("PAY-AC13 the service has the changes %v, and the copy %v, want one in each", was, is)
	}
	for _, column := range []string{"organization_id", "key", "kind", "plan", "prices", "before", "after", "turn"} {
		if was[0][column] == "" || is[0][column] != was[0][column] {
			t.Errorf("PAY-AC13 %s is %q in the copy, want %q", column, is[0][column], was[0][column])
		}
	}
	if at := fmt.Sprint(then.UnixNano()); is[0]["copied_at"] != at || was[0]["copied_at"] != "0" {
		t.Errorf("PAY-AC13 the row of the copy says %q as the moment of the copy, want %s, and that of the service %q, want none", is[0]["copied_at"], at, was[0]["copied_at"])
	}
	if is[0]["page"] != "" {
		t.Errorf("ORG-AC31 the copy has the page %q", is[0]["page"])
	}
	o.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if strings.Contains(string(content), "zz-secret-page") {
			t.Errorf("ORG-AC31 the page is still to be read in %s", filepath.Base(path))
		}
		return err
	}))
	if now := o.kept(o.main())["changes"]; len(now) != 1 || now[0]["page"] != page {
		t.Errorf("ORG-AC31 the service itself has %v after it", now)
	}
}

// TestACopyHasNoLinkThatSaysYes: the row of the address is there, and nothing of the links that
// were sent to it, not even where they once were: of the newest, and of the one before it that is
// noted as sent.
func TestACopyHasNoLinkThatSaysYes(t *testing.T) { // ORG-AC31, ORG-AC36, ORG-R19
	o := newOffices(t)
	secrets := map[string]string{}
	for _, which := range []string{"the link before", "the newest link"} {
		asked, err := o.NewNoticeLink(o.box, "sales@people.example", then.Add(time.Hour), true, func() (func(), bool) { return func() {}, true })
		o.must(err)
		if which == "the link before" {
			o.must(asked.Sent())
		}
		secrets[which], secrets["the hash of "+which] = asked.Secret, access.LinkHash(asked.Secret)
	}
	asked := func(path string) []record {
		return slices.DeleteFunc(o.kept(path)["notice_addresses"], func(r record) bool { return r["email"] != "sales@people.example" })
	}
	rows := asked(o.main())
	if len(rows) != 1 || rows[0]["link_hash"] != secrets["the hash of the newest link"] || rows[0]["sent_hash"] != secrets["the hash of the link before"] {
		t.Fatalf("the rows of the addresses are %v, want one with both links", rows)
	}
	folder := o.copies()
	if rows := asked(filepath.Join(folder, "service.db")); len(rows) != 1 {
		t.Errorf("ORG-AC31 of the address the copy has %v", rows)
	}
	o.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		for what, secret := range secrets {
			if strings.Contains(string(content), secret) {
				t.Errorf("ORG-AC31 %s is still to be read in %s", what, filepath.Base(path))
			}
		}
		return err
	}))
}

// exception is one of Boxworks for so many messages.
func (o *offices) exception(messages string) (e service.Exception, err error) {
	change, err := readSettings([]string{"messages=" + messages}, nil)
	e.Organization, e.Why, e.LastDay, e.Change = o.box, "zz-why", then.AddDate(1, 0, 0), change
	return e, err
}

// TestACopyIsForTheAccountOfTheServiceAlone, whatever the rights are that files get here.
func TestACopyIsForTheAccountOfTheServiceAlone(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	defer syscall.Umask(syscall.Umask(0))
	folder := o.copies()
	if info, err := os.Stat(o.backups); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("ORG-AC31 the folder of the copies, which it made, has the rights %v, %v", info.Mode(), err)
	}
	o.must(filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		want := fs.FileMode(0o600)
		if d.IsDir() {
			want = fs.ModeDir | 0o700
		}
		if err == nil && info.Mode() != want {
			t.Errorf("ORG-AC31 %s has the rights %v, want %v", path, info.Mode(), want)
		}
		return err
	}))
}

// free fails when somebody who writes to a file would have to wait now.
func free(t *testing.T, what, path string) {
	t.Helper()
	if err := turnAt(t, path); err != nil {
		t.Errorf("ORG-AC31 whoever writes to %s would wait for the copy: %v", what, err)
	}
}

// turnAt is why nobody could write to a database at this moment, or nil.
func turnAt(t *testing.T, path string) error {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(0)&_txlock=immediate&mode=rw")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	return tx.Rollback()
}

// TestACopyIsMadeBesideTheOpenService: whenever it is looked at, a visitor's message could be
// written, and nothing has a copy's name that is not whole. Forms and organizations are made
// meanwhile: every form in the copy has its address in it, and an organization whose database is
// not in it is named.
func TestACopyIsMadeBesideTheOpenService(t *testing.T) { // ORG-AC31, ORG-R19
	o := newOffices(t)
	ids := []string{o.box, o.acme, o.pub}
	for _, id := range ids { // as they are with visitors at each
		defer o.opens(id).Close()
	}
	forms, made := 0, []string{}
	owner := o.friend("ann")
	p := beginsInSteps(t, "backup", "create")
	looks := 0
	p.halts([]string{o.backups}, func() bool {
		if p.midway(o.main(), o.file(o.box), o.file(o.acme), o.file(o.pub)) {
			return true
		}
		looks++
		for _, id := range ids {
			free(t, "an organization", o.file(id))
		}
		if whole := o.whole(); len(whole) > 0 {
			o.isWhole(filepath.Join(o.backups, whole[0]), ids)
		}
		for _, name := range o.inBackups() {
			if info, err := os.Stat(filepath.Join(o.backups, name)); err == nil && info.Mode().Perm() != 0o700 {
				t.Errorf("ORG-AC31 while it is made %s has the rights %v", name, info.Mode())
			}
		}
		if turnAt(t, o.main()) != nil {
			return true // it was halted in a write of a moment, and nobody waits for that here
		}
		// As a page does it: the address, then the form. Each organization in turn.
		id := ids[forms%len(ids)]
		forms++
		form := fmt.Sprint("n", forms)
		o.adds(id, service.AForm, form)
		o.puts(o.file(id), "forms", record{"id": form, "name": "zz"})
		if len(made) < 3 { // some of them come after it asked who there is
			one, err := o.CreateOrganization("Late zz", owner.ID)
			o.must(err)
			s := o.opens(one.ID)
			o.must(s.Close())
			o.does(o.main(), "UPDATE organizations SET to_make = 0, made_by = id WHERE id = '"+one.ID+"'") // or she can make no other
			made = append(made, one.ID)
		}
		return true
	})
	out, errOut, code := p.said()
	if code != 0 {
		t.Fatalf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
	}
	if looks < 5 {
		t.Fatalf("it was looked at %d times, so this tests little", looks)
	}
	whole := o.whole()
	if len(whole) != 1 {
		t.Fatalf("ORG-AC31 the folder has %q, want one copy", o.inBackups())
	}
	folder := filepath.Join(o.backups, whole[0])
	o.isWhole(folder, ids)
	addresses := strings.Fields(o.says(filepath.Join(folder, "service.db"), "SELECT id FROM addresses"))
	for _, id := range ids {
		for _, form := range strings.Fields(o.says(filepath.Join(folder, "orgs", id+".db"), "SELECT id FROM forms")) {
			if !slices.Contains(addresses, form) {
				t.Errorf("ORG-AC31 the form %s is in the copy, and has no address in it", form)
			}
		}
	}
	has := strings.Fields(o.says(filepath.Join(folder, "service.db"), "SELECT id FROM organizations"))
	for _, id := range made {
		_, err := os.Stat(filepath.Join(folder, "orgs", id+".db"))
		// One that the copy of the main database has not either is not of this copy at all.
		if missing := err != nil && slices.Contains(has, id); missing != strings.Contains(out+errOut, id) {
			t.Errorf("ORG-AC31 the database of an organization made meanwhile is missing: %v, and it says %q %q", missing, out, errOut)
		}
	}
	holdsWords(t, "what it says", out+errOut)
}

// isWhole fails when a folder is not a whole copy of these organizations.
func (o *offices) isWhole(folder string, ids []string) {
	o.t.Helper()
	files := []string{filepath.Join(folder, "service.db")}
	for _, id := range ids {
		files = append(files, filepath.Join(folder, "orgs", id+".db"))
	}
	for _, path := range files {
		if _, err := os.Stat(path); err != nil {
			o.t.Errorf("ORG-AC31 %s has the name of a whole copy: %v", filepath.Base(folder), err)
			continue
		}
		if state := o.says(path, "PRAGMA integrity_check"); state != "ok" {
			o.t.Errorf("ORG-AC31 in a copy %s is %q", filepath.Base(path), state)
		}
	}
}

// hasOnly says so where a copy has more or less than the databases of these: a part of one that could
// not be copied, or what SQLite kept beside it.
func (o *offices) hasOnly(folder string, ids ...string) {
	o.t.Helper()
	var want []string
	for _, id := range ids {
		want = append(want, id+".db")
	}
	slices.Sort(want)
	if got := namesIn(o.t, filepath.Join(folder, "orgs")); !slices.Equal(got, want) {
		o.t.Errorf("ORG-AC31 the copy has %q for the organizations, want %q", got, want)
	}
}

// TestACopyWaitsForNobodyWhoWrites: a visitor's message that is being written holds it up as
// little as a copy of an install is held up.
func TestACopyWaitsForNobodyWhoWrites(t *testing.T) { // ORG-AC31, ORG-AC29
	o := newOffices(t)
	letGo := []func(){dbfail.HoldTurn(t, o.file(o.box)), dbfail.HoldTurn(t, o.file(o.pub))}
	p := begins(t, "backup", "create")
	ended := make(chan struct{})
	go func() { defer close(ended); p.awaits(0) }()
	select {
	case <-ended:
	case <-time.After(20 * time.Second): // it would be 30 for a turn
		t.Error("ORG-AC31 after 20 seconds the copy still waits for who writes")
	}
	for _, let := range letGo {
		let()
	}
	<-ended
	if out, errOut, code := p.said(); code != 0 {
		t.Errorf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
	}
}

// TestAnOrganizationThatCanNotBeReadIsNamed, and the others are copied. What there is has a name
// that says that it is not whole.
func TestAnOrganizationThatCanNotBeReadIsNamed(t *testing.T) { // ORG-AC31
	for name, breaks := range map[string]func(path string) error{
		// Of the computer, and of this one alone: a right that is missing, a sector that can't be read.
		"a folder stands in its place": func(path string) error { return errors.Join(os.Remove(path), os.Mkdir(path, 0o700)) },
		"a file of it can't be opened": func(path string) error { return os.MkdirAll(path+"-wal/zz", 0o700) },
		"its copy is not sound": func(path string) error {
			db, err := sql.Open("sqlite", "file:"+path+"?_pragma=ignore_check_constraints(1)")
			if err != nil {
				return err
			}
			_, err = db.Exec("UPDATE broadcasts SET status = 'zz'")
			return errors.Join(err, db.Close())
		},
		"it is no database": func(path string) error { return os.WriteFile(path, []byte(strings.Repeat("no database ", 900)), 0o600) },
		"it is gone":        os.Remove,
		"its pages are damaged": func(path string) error {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i := 3 * 4096; i < len(content); i++ {
				content[i] = 'z'
			}
			return os.WriteFile(path, content, 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffices(t)
			o.must(breaks(o.file(o.box)))
			var out, errOut string
			var code int
			said := logged(t, func() { out, errOut, code = run("backup", "create") })
			if code != 1 || !strings.Contains(errOut, o.box) || !strings.Contains(errOut, "not whole") {
				t.Errorf("ORG-AC31 it ended with %d and %q, want 1, who can't be read, and that it is not whole", code, errOut)
			}
			for _, other := range []string{o.acme, o.pub} {
				if strings.Contains(out+errOut, other) {
					t.Errorf("ORG-AC31 it names one that is copied: %q %q", out, errOut)
				}
			}
			if strings.Contains(out, "created") {
				t.Errorf("ORG-AC31 it speaks of success: %q", out)
			}
			n := 0
			for _, line := range strings.Split(errOut, "\n") {
				if strings.Contains(line, o.box) {
					n++
				}
			}
			if n != 1 || strings.Contains(out, o.box) {
				t.Errorf("ORG-AC31 %d lines name it, and it says %q %q; want one, with the reason", n, out, errOut)
			}
			holdsWords(t, "what it says", said+out+errOut)
			left := o.inBackups()
			if len(left) != 1 || !strings.HasPrefix(left[0], "not-whole-") || !strings.Contains(errOut, left[0]) {
				t.Fatalf("ORG-AC31 the folder has %q, and it says %q; want one that is called not-whole-…, and named", left, errOut)
			}
			folder := filepath.Join(o.backups, left[0])
			o.isWhole(folder, []string{o.acme, o.pub})
			o.hasOnly(folder, o.acme, o.pub)
			// It was told to the owner, so it stays until they take it away or it is too old (backup_age_test.go).
			old := time.Now().Add(-48 * time.Hour)
			o.must(os.Chtimes(folder, old, old))
			if _, _, code := run("backup", "create"); code != 1 {
				t.Errorf("ORG-AC31 the next one ends with %d", code)
			}
			if _, err := os.Stat(folder); err != nil {
				t.Errorf("ORG-AC31 the next one took away what there was: %v", err)
			}
		})
	}
}

// TestEachThatCanNotBeReadHasItsOwnReason: two of them, and the reason of the other in neither line.
func TestEachThatCanNotBeReadHasItsOwnReason(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	breaks := map[string]func(){
		o.box: func() { o.must(os.WriteFile(o.file(o.box), []byte(strings.Repeat("no database ", 900)), 0o600)) },
		o.pub: func() { o.must(errors.Join(os.Remove(o.file(o.pub)), os.Mkdir(o.file(o.pub), 0o700))) },
	}
	of := func(errOut, id string) string {
		for _, line := range strings.Split(errOut, "\n") {
			if strings.Contains(line, "organization "+id) {
				return line
			}
		}
		t.Errorf("ORG-AC31 it says %q, and nothing of %s", errOut, id)
		return ""
	}
	alone := map[string]string{}
	for id, breaks := range breaks {
		content, err := os.ReadFile(o.file(id))
		o.must(err)
		breaks()
		_, errOut, _ := run("backup", "create")
		alone[id] = of(errOut, id)
		o.must(errors.Join(os.RemoveAll(o.file(id)), os.WriteFile(o.file(id), content, 0o600)))
		o.at(now().Add(time.Minute))
	}
	for _, breaks := range breaks {
		breaks()
	}
	_, errOut, code := run("backup", "create")
	for id, want := range alone {
		if got := of(errOut, id); got != want || code != 1 {
			t.Errorf("ORG-AC31 of one of two it says %q, and alone it said %q", got, want)
		}
	}
	if alone[o.box] == strings.ReplaceAll(alone[o.pub], o.pub, o.box) {
		t.Errorf("both have the reason %q, so this tests little", alone[o.box])
	}
}

// TestACopyWhosePlaceGoesAway ends there: that no organization can be written is not said of each.
func TestACopyWhosePlaceGoesAway(t *testing.T) { // ORG-AC31
	for name, at := range map[string]func(o *offices) point{
		"at the start": func(o *offices) point { return point{there: filepath.Join(o.backups, "*")} },
		"between two organizations": func(o *offices) point {
			return point{there: filepath.Join(o.backups, "*", "orgs", "*.db"), in: filepath.Join(o.dir, "orgs", "*.db")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffices(t)
			p := beginsTo(t, at(o), "backup", "create")
			p.arrives()
			for _, name := range o.inBackups() {
				o.must(os.RemoveAll(filepath.Join(o.backups, name)))
			}
			p.goesOn()
			out, errOut, code := p.ends()
			if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") {
				t.Errorf("ORG-AC31 it ended with %d, %q and %q; want an error of the place", code, out, errOut)
			}
			for _, id := range []string{o.box, o.acme, o.pub} {
				if strings.Contains(errOut, "organization "+id+" could not be copied") {
					t.Errorf("ORG-AC31 its place is gone, and it says of an organization that it can't be copied: %q", errOut)
				}
			}
			if left := o.inBackups(); len(left) > 0 {
				t.Errorf("ORG-AC31 it leaves %q", left)
			}
		})
	}
}

// TestACopyWaitsForTheAddressesOfARestore: a copy that had begun before it comes to the
// organization when the restore is between its two databases: the forms are there, and their
// addresses are not yet.
func TestACopyWaitsForTheAddressesOfARestore(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.at(later.Add(time.Minute))
	beside := beginsTo(t, point{there: filepath.Join(s.backups, unfinished+"*")}, "backup", "create")
	beside.arrives()
	copies, met := s.inBackups(), false
	var errOut string
	var code int
	refusesCommits(func(path string) bool {
		if path != s.main() || len(s.inBackups()) == len(copies) || met {
			return false
		}
		met = true
		beside.goesOn()
		has := func(name string) bool {
			for _, one := range s.inBackups() {
				if _, err := os.Stat(filepath.Join(s.backups, one, name)); err == nil && !slices.Contains(s.whole(), one) {
					return true
				}
			}
			return false
		}
		// It comes to the main database, and there it waits, or it doesn't.
		if err := support.Until("the copy to have every organization", func() (bool, string, error) {
			beside.awaits(syscall.WNOHANG)
			return beside.ended || has("orgs/"+s.box+".db") && has("orgs/"+s.acme+".db") && has("orgs/"+s.pub+".db"), fmt.Sprint(s.inBackups()), nil
		}); err != nil {
			t.Error(err)
		}
		beside.waitsOrEnds()
		return false
	}, func() { _, errOut, code = run("org", "restore", s.box, s.given) })
	if code != 0 || !met {
		t.Fatalf("ORG-AC31 the restore ended with %d and %q, and a copy went on beside it: %v", code, errOut, met)
	}
	if out, errOut, code := beside.ends(); code != 0 {
		t.Fatalf("ORG-AC31 the copy ended with %d, %q and %q", code, out, errOut)
	}
	whole := s.whole()
	folder := filepath.Join(s.backups, whole[len(whole)-1])
	if folder == s.given {
		t.Fatalf("there is no copy but the first: %q", whole)
	}
	box := s.kept(inside(t, folder, s.box+".db"))
	addresses := strings.Fields(s.says(filepath.Join(folder, "service.db"), "SELECT id FROM addresses WHERE gone = 0"))
	for _, id := range strings.Fields(box.ids("forms") + " " + box.ids("waitlists")) {
		if !slices.Contains(addresses, id) {
			t.Errorf("ORG-AC31 in the copy %s has no address", id)
		}
	}
}

// TestACopyThatIsKilled leaves nothing with a copy's name that is not whole, at whatever step, and
// has one organization open at once.
// The next one takes away what is unfinished and more than a day old, and nothing else.
func TestACopyThatIsKilled(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	ids := []string{o.box, o.acme, o.pub}
	unfinished := map[string]bool{}
	steps := 0
	last := filepath.Join(o.backups, "*", "orgs", ids[2]+".db")
	// As the copy itself is opened: the vacuum that writes it has it for itself, and would keep it so.
	p := beginsTo(t, point{there: last, in: last}, "backup", "create")
	p.halts([]string{o.dir, o.backups}, func() bool {
		steps++
		open := 0
		for _, id := range ids {
			if _, err := os.Stat(o.file(id) + "-shm"); err == nil {
				open++
			}
		}
		if open > 1 {
			t.Errorf("ORG-AC31 %d organizations are open for the copy at once", open)
		}
		for _, name := range o.whole() {
			o.isWhole(filepath.Join(o.backups, name), ids)
		}
		for _, name := range o.inBackups() {
			if !strings.HasPrefix(name, wholeName) {
				unfinished[name] = true
			}
		}
		there, err := filepath.Glob(last)
		o.must(err)
		return len(there) == 0 // it is killed once some of it is there, and goes no further by itself
	})
	p.kill()
	left := o.inBackups()
	if len(left) != 1 || strings.HasPrefix(left[0], wholeName) || len(unfinished) != 1 {
		t.Fatalf("killed after %d steps it leaves %q, and wrote into %v; want one unfinished folder", steps, left, unfinished)
	}
	aged := func(name string, age time.Duration) {
		t.Helper()
		when := time.Now().Add(-age)
		o.must(os.Chtimes(filepath.Join(o.backups, name), when, when))
	}
	works(t, "backup", "create")
	if got := o.inBackups(); !slices.Contains(got, left[0]) || len(got) != 2 {
		t.Fatalf("ORG-AC31 the next one leaves %q, want the unfinished one, which another may still write, and its own", got)
	}
	theirs := []string{"notes.txt", left[0] + "-mine", "my" + left[0]}
	for _, name := range theirs {
		o.must(os.Mkdir(filepath.Join(o.backups, name), 0o700))
		aged(name, 48*time.Hour)
	}
	aged(left[0], 25*time.Hour)
	for _, name := range o.whole() {
		aged(name, 1000*time.Hour)
		theirs = append(theirs, name)
	}
	o.at(later)
	theirs = append(theirs, filepath.Base(o.copies()))
	slices.Sort(theirs)
	if got := o.inBackups(); !slices.Equal(got, theirs) {
		t.Errorf("ORG-AC31 a day later the folder has\n%q, want\n%q", got, theirs)
	}
}

// TestACopyThatCanNotBeWritten: an error with the reason, no word of success, and nothing under
// a copy's name.
func TestACopyThatCanNotBeWritten(t *testing.T) { // ORG-AC31
	fails := func(t *testing.T, o *offices, reason string) {
		t.Helper()
		before := o.everything()
		out, errOut, code := run("backup", "create")
		if code != 1 || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, reason) || strings.Contains(out, "created") {
			t.Errorf("ORG-AC31 it ended with %d, %q and %q; want 1 and an error with %q", code, out, errOut, reason)
		}
		if diff := o.changedSince(before); diff != "" {
			t.Errorf("ORG-AC31 the service changed:\n%s", diff)
		}
	}
	t.Run("no folder is set", func(t *testing.T) {
		o := newOffices(t)
		t.Setenv("BACKUP_LOCAL_DIR", "")
		fails(t, o, "BACKUP_LOCAL_DIR")
	})
	t.Run("a file is in its place", func(t *testing.T) {
		o := newOffices(t)
		o.must(os.WriteFile(o.backups, []byte("mine"), 0o600))
		fails(t, o, "not a directory")
	})
	t.Run("the folder can't be written", func(t *testing.T) {
		o := newOffices(t)
		o.must(os.Mkdir(o.backups, 0o700))
		defer mayNotWrite(t, o.backups)()
		fails(t, o, "permission denied")
		if left := o.inBackups(); len(left) > 0 {
			t.Errorf("ORG-AC31 it leaves %q", left)
		}
	})
	t.Run("the disk is full", func(t *testing.T) {
		if !ownprocess.Is(t) { // the limit is one for a whole process, and holds for the log of go test too
			return
		}
		o := newOffices(t)
		big := strings.Repeat("zz ", 1_000_000)
		o.puts(o.file(o.pub), "submissions", record{"id": "m-big", "form_id": "f-" + o.pub, "data": big})
		o.does(o.file(o.pub), "PRAGMA wal_checkpoint(TRUNCATE)")
		limits(t, 2<<20) // for all of it but this one organization, which can be read
		fails(t, o, "Error creating backup")
		if got := o.inBackups(); len(got) > 0 {
			t.Errorf("ORG-AC31 with no room for it there is %q, which takes what is left", got)
		}
	})
}

// limits is how large a file may be from now on, as on a full disk.
func limits(t *testing.T, bytes uint64) {
	t.Helper()
	ownprocess.FilesUpTo(t, bytes)
}

// TestTwoCopiesOfOneSecond: neither is lost, and neither is changed by the other.
func TestTwoCopiesOfOneSecond(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	first := o.copies()
	was := dirstate.Of(t, first)
	out, errOut, code := run("backup", "create")
	if after := dirstate.Of(t, first); after != was {
		t.Errorf("ORG-AC31 the second one changed the first:\n%s\nwas:\n%s", after, was)
	}
	if whole := o.whole(); code == 0 && len(whole) != 2 || code != 0 && (len(whole) != 1 || !strings.HasPrefix(errOut, "Error")) {
		t.Errorf("ORG-AC31 the second one ended with %d, %q and %q, and there are %q", code, out, errOut, whole)
	}
	for _, name := range o.inBackups() {
		if !strings.HasPrefix(name, wholeName) {
			t.Errorf("ORG-AC31 it leaves %s", name)
		}
	}
}
