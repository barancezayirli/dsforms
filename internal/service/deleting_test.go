package service_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// Somebody deletes their account (T30 of phase 3, PAY-R22). What the pages say of it, and what
// is done in the organizations' own databases, is tested in hosted_deleting_test.go.

// checked is the account as its password lets somebody in.
func (w *world) checked(email string) access.User {
	w.t.Helper()
	u, err := w.CheckPassword(email, passphrase)
	w.must(err)
	return u
}

// ---- who may ----

// TestTheOnlyOwnerOfAnOrganizationStays: of one or of three, each is named, and nothing of the
// account goes. Once each has another owner, or is no more, it goes at once.
func TestTheOnlyOwnerOfAnOrganizationStays(t *testing.T) { // PAY-AC38, PAY-R22, ORG-R8
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	named := func(what string, want ...string) {
		t.Helper()
		all, err := w.OnlyOwnerOf(ada.ID)
		w.must(err)
		var names []string
		for _, one := range all {
			if one.ID == "" {
				t.Errorf("PAY-AC38 %s: %q has no id, so no page can lead there", what, one.Name)
			}
			names = append(names, one.Name)
		}
		if !slices.Equal(names, want) {
			t.Errorf("PAY-AC38 %s she is the only owner of %q, want %q", what, names, want)
		}
	}
	named("in none")
	made := func(name string) string {
		id := w.organization(name, ada)
		w.must(w.PutOnPlan(id, big)) // or she could make no other
		return id
	}
	// By name as a person has it: "alder" stands before "Boxworks".
	shared, birch, alder := made("Zelkova"), made("Boxworks"), made("alder")
	cedar := made("Cedar")
	for _, id := range []string{shared, birch} {
		w.joins(id, ada, omar, service.Owner)
	}
	w.joins(alder, ada, omar, service.Admin) // who is no owner
	w.joins(cedar, ada, mia, service.Member)
	id := w.organization("Of Omar", omar) // of which she is a member alone
	w.joins(id, omar, ada, service.Member)
	named("with two that have another owner", "alder", "Cedar")

	refused := func(what string) {
		t.Helper()
		is(t, "PAY-AC38 the only owner of "+what, w.DeleteAccount(w.checked(ada.Username)), service.ErrLastOwner)
	}
	before := dbfail.Keep(t, w.DB())
	refused("two")
	if changed := before.Changed(); changed != "" {
		t.Errorf("PAY-AC38 refused, and changed all the same:\n%s", changed)
	}
	w.must(w.SetRole(shared, omar.ID, service.Admin, ada.ID))
	named("with one that has another owner", "alder", "Cedar", "Zelkova")
	refused("three")
	for _, id := range []string{shared, alder} {
		w.must(w.SetRole(id, omar.ID, service.Owner, ada.ID))
	}
	named("with one left", "Cedar")
	refused("one")
	_, err := w.DB().Exec("DELETE FROM organizations WHERE id = ?", cedar)
	w.must(err)
	named("with none left")
	w.must(w.DeleteAccount(w.checked(ada.Username)))
	for _, id := range []string{shared, birch, alder} {
		same(t, "PAY-AC38 who is left", w.people(id), "omar=owner")
	}
	same(t, "PAY-AC38 the accounts", w.accounts(), []string{"mia@x.example", "omar@x.example"})
}

// TestTheLastAccountOfTheServiceCanGo: an install keeps its last one, or nobody could sign in.
// Here somebody signs up.
func TestTheLastAccountOfTheServiceCanGo(t *testing.T) { // PAY-AC38
	t.Parallel()
	w := newWorld(t)
	w.account("ada")
	w.must(w.DeleteAccount(w.checked("ada@x.example")))
	same(t, "PAY-AC38 how many accounts are left", len(w.accounts()), 0)
	w.account("mia")
	same(t, "PAY-AC38 the first one after it signs in", w.tries("mia@x.example", passphrase), "in")
}

// TestAnAccountIsDeletedForThePasswordOfNow: whoever chose a new one since, by a link in an
// email, did it because somebody else knew the old one.
func TestAnAccountIsDeletedForThePasswordOfNow(t *testing.T) { // PAY-AC38
	t.Parallel()
	w := newWorld(t)
	mia := w.account("mia")
	known := w.checked(mia.Username)
	_, err := w.SetPasswordByLink(w.link(mia.ID, service.ResetPassword, time.Hour), hers)
	w.must(err)
	is(t, "PAY-AC38 with the password of before", w.DeleteAccount(known), access.ErrWrongPassword)
	same(t, "PAY-AC38 the new one signs in", w.tries(mia.Username, hers), "in")

	// Another email since is the same person still.
	now, err := w.CheckPassword(mia.Username, hers)
	w.must(err)
	w.must(w.moves(mia, "moved"))
	w.must(w.DeleteAccount(now))
	same(t, "PAY-AC38 how many are left", len(w.accounts()), 0)
	is(t, "PAY-AC38 once more", w.DeleteAccount(now), service.ErrNotFound)
}

// ---- what goes with it ----

// parting is somebody in two organizations who has everything that an account can have.
type parting struct {
	*world
	ada, mia                 access.User // mia goes
	one, two, elsewhere      string      // she owns one with ada, is an admin of two, and is not in elsewhere
	session, token, tokenTwo string
	app                      access.TokenPair
	code, reset, change      string
	sent, toHer              string // the links of an invite she sent, and of one to her
	yes, asked               string // the links of what her address was asked elsewhere: she said yes to the first
}

const (
	herFirst = "mia@x.example"  // the address she signed up with
	herNow   = "mia2@x.example" // and has now
	herNext  = "mia3@x.example" // and would have, once she opens the link that is sent there
)

func aParting(t *testing.T) *parting {
	t.Helper()
	w := newWorld(t)
	p := &parting{world: w, ada: w.account("ada"), mia: w.account("mia")}
	omar := w.account("omar")
	p.one = w.organization("Hers", p.mia) // she made it, and goes
	w.joins(p.one, p.mia, p.ada, service.Owner)
	p.two = w.organization("Of Omar", omar)
	w.joins(p.two, omar, p.mia, service.Admin)
	w.must(w.moves(p.mia, "mia2"))
	p.mia.Username = herNow
	p.elsewhere = w.organization("Elsewhere", w.account("eve"))
	eve := w.anOwnerOf(p.elsewhere)

	var err error
	p.session, err = w.CreateSession(p.mia, time.Hour)
	w.must(err)
	p.token, p.tokenTwo = w.token(p.one, p.mia), w.token(p.two, p.mia)
	client, pair := w.app(p.one, p.mia)
	p.app = pair
	p.code = w.code(p.two, p.mia, client)
	_, err = w.DB().Exec("INSERT INTO oauth_looks (client_id, user_id, until) VALUES (?, ?, '2099-01-01 00:00:00')", client, p.mia.ID)
	w.must(err)
	// As an agent that she let run the service leaves it: with a token, a code, a connected app and its question open.
	w.lets(p.mia)
	p.reset = w.link(p.mia.ID, service.ResetPassword, time.Hour)
	p.change, err = w.CreateLink(service.Link{UserID: p.mia.ID, For: service.ChangeEmail, Email: herNext, Until: w.now.Add(time.Hour)})
	w.must(err)
	p.sent = w.invites(p.two, p.mia, "ivy@x.example", service.Member)
	p.toHer = w.invites(p.elsewhere, eve, herNow, service.Member)
	for id, link := range map[string]*string{p.elsewhere: &p.yes, w.organization("Asks", w.account("lea")): &p.asked} {
		asked, err := w.NewNoticeLink(id, herNow, noon.Add(time.Hour), false, oneMore)
		w.must(err)
		w.must(asked.Sent())
		*link = asked.Secret
	}
	_, _, err = w.SayYes(p.yes)
	w.must(err)
	if _, _, err = w.AskExport(p.one, p.mia.ID); err != nil {
		t.Fatal(err)
	}
	w.must(second(w.Suspend(p.elsewhere, "Made up.", service.By{Person: p.mia.ID}))) // as whoever runs the service
	w.must(w.KeepCheckout(p.one, service.Checkout{Key: "key-1", By: p.mia.ID, Plan: big, Prices: []string{"price_1"}, Page: "cs_1", URL: "https://pay.example/c/cs_1", Until: noon.Add(time.Hour), Since: noon}))
	w.must(w.NoteLimit(service.LimitEmail{Organization: p.one, Month: "2027-03", Kind: service.OverLimit, Limit: 9}, []string{p.ada.ID, p.mia.ID}, false))
	w.must(w.NotePayment(p.one, noon, []string{p.ada.ID, p.mia.ID}))
	w.must(w.FirstFormMade(p.one)) // which gives her, who made it, a number
	_, _, err = w.Tell(service.Telling{Subject: "zz-told", Text: "zz-told"})
	w.must(err)
	// A deletion of her account that was asked for, one that her agent asked for, and an email that is still to
	// reach her of one.
	q, err := w.AskDeletion(service.AskAccount, p.mia.ID, "Made up.", service.By{Person: p.ada.ID})
	w.must(err)
	_, err = w.AskDeletion(service.AskOrganization, p.elsewhere, "Made up.", service.By{Person: p.mia.ID})
	w.must(err)
	_, err = w.DB().Exec("INSERT INTO deletion_letters (asked, user_id, email, name, reason, at) VALUES (?, ?, ?, '', 'Made up.', '2027-03-01 00:00:00')", q.ID, p.mia.ID, herNow)
	w.must(err)
	return p
}

// TestAnAccountGoesWithAllThatIsItsAlone: in the write that deletes it.
func TestAnAccountGoesWithAllThatIsItsAlone(t *testing.T) { // PAY-AC39, PAY-R22, ORG-D15
	t.Parallel()
	p := aParting(t)
	gets := func(id, address string) bool {
		t.Helper()
		stands, err := p.NoticeAddress(id, address)
		p.must(err)
		return stands.Gets(p.now.Add(time.Minute))
	}
	for id, address := range map[string]string{p.one: herNow, p.two: herFirst, p.elsewhere: herNow} {
		if !gets(id, address) {
			t.Fatalf("%s gets no messages of %s, so this tests nothing", address, id)
		}
	}
	p.must(p.DeleteAccount(p.checked(herNow)))

	same(t, "PAY-AC38 who is left in one", p.people(p.one), "ada=owner")
	same(t, "PAY-AC38 who is left in the other", p.people(p.two), "omar=owner")
	for _, address := range []string{herNow, herFirst, herNext} {
		same(t, "PAY-AC39 "+address+" signs in", p.tries(address, passphrase), p.tries("nobody@x.example", passphrase))
	}
	_, err := p.GetSession(p.session)
	is(t, "PAY-AC39 a session from before", err, service.ErrNotFound)
	for what, raw := range map[string]string{"a token": p.token, "a token of the other": p.tokenTwo, "a connected app": p.app.Access} {
		if id, ok := p.lives(raw); ok {
			t.Errorf("PAY-AC39 %s from before works, in %s", what, id)
		}
	}
	if _, err := p.For(p.two).ExchangeAuthCode(p.code, acceptAll); err == nil {
		t.Error("PAY-AC39 an app that was let in a moment before gets its access")
	}
	for what, link := range map[service.LinkFor]string{service.ResetPassword: p.reset, service.ChangeEmail: p.change} {
		_, err := p.LookAtLink(link, what)
		is(t, "PAY-AC39 a link from before to "+string(what), err, service.ErrNotFound)
		_, _, err = use(p.Main, link, what)
		is(t, "PAY-AC39 its button", err, service.ErrNotFound)
	}
	_, err = p.LookAtInvite(p.sent)
	is(t, "PAY-AC39 an invite she sent", err, service.ErrNotFound)

	// No message goes to any address of hers from this moment, whatever the forms say still.
	for id, addresses := range map[string][]string{p.one: {herNow, herFirst}, p.two: {herNow, herFirst}, p.elsewhere: {herNow}} {
		for _, address := range addresses {
			if gets(id, address) {
				t.Errorf("PAY-AC39 %s gets the messages of %s", address, id)
			}
		}
	}
	for _, link := range []string{p.yes, p.asked} {
		_, err = p.LookAtNoticeLink(link)
		is(t, "PAY-AC39 a link that asks her address for its yes", err, service.ErrNotFound)
	}
	p.out("in one", p.one, "mia mia2")
	p.out("in the other", p.two, "mia mia2")
	p.out("where she was not", p.elsewhere, "")

	// What is somebody else's stays.
	same(t, "PAY-AC39 the others", p.accounts(), []string{"ada@x.example", "eve@x.example", "lea@x.example", "omar@x.example"})
	export, err := p.ExportsOf(p.one)
	p.must(err)
	same(t, "PAY-AC39 the files of the organization that are being made", len(export), 1)
	way, err := p.Checkout(p.one)
	p.must(err)
	same(t, "PAY-AC39 the payment that she began, which may be paid already", way.Page, "cs_1")
	due, err := p.LimitsDue(p.one, 9)
	p.must(err)
	if len(due) != 1 || due[0].User != p.ada.ID {
		t.Errorf("PAY-AC39 of a limit are told %+v, want the other owner alone", due)
	}
	// An invite to the address is of whoever has the address.
	if _, err := p.LookAtInvite(p.toHer); err != nil {
		t.Errorf("PAY-AC39 the invite to her is gone: %v", err)
	}
	u, _, err := p.JoinAnew(p.toHer, hers, "2027-04")
	p.must(err)
	same(t, "PAY-AC39 who joined by it with a new account", p.people(p.elsewhere), "eve=owner mia2=member")
	if u.ID == p.mia.ID {
		t.Error("PAY-AC39 the new account has the id of the old one")
	}
}

// TestTheAddressCanSignUpAgain as one that never had an account: it waits for its link, is in
// nothing, may make its one organization, and nothing of before is its own. That it may make another free one is meant: a second address does
// the same, and to hold it back something of the person would have to be kept.
func TestTheAddressCanSignUpAgain(t *testing.T) { // PAY-AC39, ORG-AC1, ORG-AC35
	t.Parallel()
	p := aParting(t)
	p.must(p.DeleteAccount(p.checked(herNow)))
	u, link, err := p.SignUp(strings.ToUpper(herNow), hers, "2027-04", p.now.Add(time.Hour))
	p.must(err)
	if link == "" || u.ID == p.mia.ID {
		t.Errorf("PAY-AC39 the new account is %+v with the link %q, want another one that waits", u, link)
	}
	same(t, "PAY-AC39 before the link the new password", p.tries(herNow, hers), "waits")
	same(t, "PAY-AC39 the old password", p.tries(herNow, passphrase), "wrong")
	_, err = p.Verify(link)
	p.must(err)
	in, err := p.MembershipsOf(u.ID)
	p.must(err)
	same(t, "PAY-AC39 what the new one is in", len(in), 0)
	free, err := p.HasFreeOne(u.ID)
	p.must(err)
	same(t, "PAY-AC39 the new one has its free organization already", free, false)
	for id, addresses := range map[string][]string{p.one: {herNow, herFirst}, p.two: {herNow, herFirst}, p.elsewhere: {herNow}} {
		for _, address := range addresses {
			stands, err := p.NoticeAddress(id, address)
			p.must(err)
			if stands.Own || stands.Gets(p.now.Add(time.Minute)) {
				t.Errorf("PAY-AC39 signed up again, %s gets the messages of %s: %+v", address, id, stands)
			}
		}
	}
	p.out("in one, still", p.one, "mia mia2")
}

// ---- every column there is ----

const (
	goes       = ""          // nothing of a person who is gone stands in it
	theirWords = "the words" // of somebody else, who wrote the address there
)

// ofAPerson is every column of the main database that holds the id or an email address of a
// person, and what is left in it of one who has deleted their account.
var ofAPerson = map[string]string{
	"users.id": goes, "users.username": goes, "terms_accepted.user_id": goes, "sessions.user_id": goes,
	"email_links.user_id": goes, "email_links.email": goes,
	"members.user_id": goes, "former_emails.user_id": goes, "former_emails.email": goes,
	"api_tokens.user_id": goes, "oauth_auth_codes.user_id": goes, "oauth_grants.user_id": goes, "oauth_looks.user_id": goes,
	"owner_tokens.user_id": goes, "owner_auth_codes.user_id": goes, "owner_grants.user_id": goes, "owner_looks.user_id": goes,
	"deletion_letters.user_id": goes, "deletion_letters.email": goes,
	"deletions_asked.about":  "an id that leads to nobody: the page of the question stays closed",
	"deletions_asked.person": "an id that leads to nobody: who had it asked for, who is no customer",
	"service_log.about":      "an id that leads to nobody: what was done, or asked for, stays in the log (LCH-R13)",
	"limit_emails.user_id":   goes, "announced_to.user_id": goes, "counted_accounts.user_id": goes, "payment_emails.user_id": goes, "notice_addresses.email": goes, "invites.invited_by": goes,
	"leavers.email":         goes, // once their address is off the forms, which the night sees to
	"invites.email":         theirWords,
	"organizations.made_by": "an id that leads to nobody: it says that the organization is no other's one free one",
	"exports.user_id":       "an id that leads to nobody: the file stays for the owners that are left",
	"service_log.person":    "an id that leads to nobody: what was done stays in the log, whoever is gone (LCH-R13)",
	"checkouts.user_id":     "an id that leads to nobody: what was begun can still be paid, and is the owners' that are left. It goes once it is paid or over",
}

// ofNobody is every other column, which can hold neither.
var ofNobody = map[string]string{
	"paid_checks":           "organization_id looked due differs month told owed months",
	"paid_night":            "id whole",
	"missing_payments":      "organization_id subscription since invoice disputed confirm open_cents open_currency method tried refused_kind refused_brand refused_last4 refused_at refused_of seventh ending due",
	"payment_emails":        "organization_id since claimed_until tries settled sent",
	"addresses":             "id organization_id kind added_at gone",
	"announced_before":      "kind name",
	"announced_to":          "announcement claimed_until tries settled sent told_at",
	"announcements":         "id kind subject text dropped",
	"api_tokens":            "id name token_hash scopes form_ids created_at last_used_at expires_at grant_id organization_id",
	"checkouts":             "organization_id key plan extras prices page url until since back",
	"deleted_organizations": "id deleted_at",
	"deletion_letters":      "id asked name reason at",                                  // the name of an organization, and why it went
	"deletions_asked":       "id what reason agent asked_at until answered answered_at", // the reason is about what was to go, by whoever runs the service
	"email_links":           "link_hash purpose until",
	"emails_used":           "organization_id month emails",
	"exceptions":            "organization_id forms users messages held_days agents why last_day emails twenty freebie own_name",
	"exports":               "id organization_id asked_at state begun name size until mail",
	"extras":                "id name forms users messages emails product price cents currency place on_sale",
	"counted_accounts":      "number refused signed_up", // the number is made by chance or of a visit, and says nothing of who it is
	"counted_organizations": "organization_id first_form first_message",
	"changes":               "organization_id key kind plan prices before after turn page until held copied_at later next_from subscription chosen_at tried due asked_at",
	"former_emails":         "organization_id",
	"invites":               "id organization_id role link_hash sent_at until",
	"leavers":               "organization_id",
	"limit_emails":          "organization_id month kind bound claimed_until tries settled sent",
	"mail_due":              "organization_id due note",
	"steps_due":             "organization_id due note",
	"members":               "organization_id role since used",
	"notice_addresses":      "organization_id link_hash until sent_hash said_yes said_no end_key asked_since_no asked_at",
	"oauth_auth_codes":      "code_hash client_id redirect_uri code_challenge resource scopes form_ids expires_at used_at grant_id organization_id",
	"oauth_clients":         "id name redirect_uris grant_types created_at place",
	"oauth_grants":          "id client_id redirect_uri scopes form_ids created_at last_used_at organization_id",
	"oauth_looks":           "client_id until",
	"oauth_refresh_tokens":  "token_hash grant_id expires_at used_at",
	"owner_tokens":          "id name token_hash scopes form_ids created_at last_used_at expires_at grant_id for_none",
	"owner_auth_codes":      "code_hash client_id redirect_uri code_challenge resource scopes form_ids expires_at used_at grant_id for_none",
	"owner_clients":         "id name redirect_uris grant_types created_at place",
	"owner_grants":          "id client_id redirect_uri scopes form_ids created_at last_used_at for_none",
	"owner_looks":           "client_id until",
	"owner_refresh_tokens":  "token_hash grant_id expires_at used_at",
	"daily":                 "day what organization_id mark n",                                            // numbers of a day, and for an address that refused an email a number that can't be read back
	"organizations":         "id name plan made_at as_made to_make leaving_at suspended_at suspended_why", // the reason is about the organization, by whoever runs the service
	"plans":                 "id name forms users messages held_days agents first emails product price cents currency place on_sale twenty freebie own_name",
	"rounds":                "id done_at",
	"second_subscriptions":  "subscription customer organization noted_at paid_back told back_cents back_currency owed tried due", // the customer is the organization, and owed has sums by the invoices of Stripe
	"service_log":           "at agent did ended",                                                                                 // ids and set words alone: TestTheLogHoldsNobodysWords
	"sessions":              "token_hash created_at expires_at",
	"stripe_mistakes":       "product said told",
	"stripe_news":           "id kind about at noted_at looked organization customer subscription payment", // Stripe's customer is the organization
	"stripe_warnings":       "trouble told_at",
	"stopped_extras":        "organization_id subscription products",
	"subscription_extras":   "organization_id extra until",
	"subscriptions":         "organization_id customer subscription state prices next next_at next_plan next_extras paid_until failed card_kind card_brand card_last4 asked paid_plan falls",
	"terms_accepted":        "version accepted_at",
	"to_look_at":            "organization_id since change",
	"usage":                 "organization_id month accepted held",
	"watched_purchases":     "organization_id wish chosen chosen_at due",
	"users":                 "password is_default_password created_at waits",
}

// TestEveryColumnThatNamesAPersonIsDecided: whoever adds one says here what becomes of it when
// that person deletes their account.
func TestEveryColumnThatNamesAPersonIsDecided(t *testing.T) { // PAY-AC39, PAY-R22
	t.Parallel()
	there := dbfail.Columns(t, newWorld(t).DB())
	decided := slices.Collect(maps.Keys(ofAPerson))
	for table, columns := range ofNobody {
		for _, column := range strings.Fields(columns) {
			decided = append(decided, table+"."+column)
		}
	}
	for _, column := range there {
		if n := len(slices.DeleteFunc(slices.Clone(decided), func(one string) bool { return one != column })); n != 1 {
			t.Errorf("PAY-AC39 %s is decided %d times: does it hold the id or an address of a person? Then what is left of one who is gone goes into ofAPerson. Else it goes into ofNobody", column, n)
		}
	}
	for _, column := range decided {
		if !slices.Contains(there, column) {
			t.Errorf("%s is in a list, and there is no such column", column)
		}
	}
	if len(there) < 100 {
		t.Errorf("there are %d columns, so this looks at too little", len(there))
	}
}

// TestNothingIsLeftOfWhoeverIsGone looks for the id and every address in every column, once the
// addresses are off the forms.
func TestNothingIsLeftOfWhoeverIsGone(t *testing.T) { // PAY-AC39, PAY-R22
	t.Parallel()
	p := aParting(t)
	holds := func() map[string]bool {
		t.Helper()
		found := map[string]bool{}
		for _, column := range dbfail.Holding(t, p.DB(), p.mia.ID, herFirst, herNow, herNext) {
			found[column] = true
		}
		return found
	}
	before := holds()
	for column := range ofAPerson {
		if !before[column] && column != "leavers.email" {
			t.Errorf("%s holds nothing of her before, so this tests nothing of it", column)
		}
	}
	for column := range before {
		if _, known := ofAPerson[column]; !known {
			t.Errorf("PAY-AC39 %s holds her id or an address, and is on the list of those that can't", column)
		}
	}
	p.must(p.DeleteAccount(p.checked(herNow)))
	if !holds()["leavers.email"] {
		t.Error("PAY-AC39 nothing says that her address is still to be taken off the forms")
	}
	for _, id := range []string{p.one, p.two} {
		for _, email := range []string{herFirst, herNow} {
			p.must(p.LeaverDone(id, email))
		}
	}
	after := holds()
	for column, why := range ofAPerson {
		if left := after[column]; left != (why != goes) {
			t.Errorf("PAY-AC39 she is gone, and whether %s has something of her: %v (%q)", column, left, why)
		}
	}
}

// ---- at the same moment ----

// TestTwoOwnersDeleteTheirAccountsAtTheSameMoment: one goes, and one owner is left.
func TestTwoOwnersDeleteTheirAccountsAtTheSameMoment(t *testing.T) { // PAY-AC38, ORG-R8
	t.Parallel()
	for range 5 {
		w := newWorld(t)
		ada, omar := w.account("ada"), w.account("omar")
		id := w.organization("Boxworks", ada)
		w.joins(id, ada, omar, service.Owner)
		both := []access.User{w.checked(ada.Username), w.checked(omar.Username)}
		oneOf(t, "PAY-AC38 both delete their account", w.atOnce(
			func(m *service.Main) error { return m.DeleteAccount(both[0]) },
			func(m *service.Main) error { return m.DeleteAccount(both[1]) }), service.ErrLastOwner)
		left := w.accounts()
		if len(left) != 1 || w.people(id) != strings.TrimSuffix(left[0], "@x.example")+"=owner" {
			t.Errorf("PAY-AC38 the accounts are %q, and of the organization %q", left, w.people(id))
		}
		// Nor does one leave while the other goes.
		w = newWorld(t)
		ada, omar = w.account("ada"), w.account("omar")
		id = w.organization("Boxworks", ada)
		w.joins(id, ada, omar, service.Owner)
		gone := w.checked(ada.Username)
		oneOf(t, "PAY-AC38 one deletes their account, one leaves", w.atOnce(
			func(m *service.Main) error { return m.DeleteAccount(gone) },
			func(m *service.Main) error { return m.RemoveMember(id, omar.ID, omar.ID) }), service.ErrLastOwner)
	}
}

// TestWhatComesInTheMomentOfDeleting: whichever comes first, the account is gone after it, with
// all that is its alone, or stays as the only owner it has just become.
func TestWhatComesInTheMomentOfDeleting(t *testing.T) { // PAY-AC38, PAY-AC39
	t.Parallel()
	for what, comes := range map[string]func(w *world, id string, omar, mia access.User) func(m *service.Main) error{
		"she signs in": func(_ *world, _ string, _, mia access.User) func(m *service.Main) error {
			return func(m *service.Main) error { return second(m.CreateSession(mia, time.Hour)) }
		},
		"she joins by an invite": func(w *world, _ string, omar, mia access.User) func(m *service.Main) error {
			raw := w.invites(w.organization("Of Omar", omar), omar, mia.Username, service.Admin)
			return func(m *service.Main) error { return second(m.Join(raw, mia.ID)) }
		},
		"she invites somebody": func(w *world, id string, _, mia access.User) func(m *service.Main) error {
			w.must(w.SetRole(id, mia.ID, service.Admin, w.anOwner(id, mia.ID)))
			return func(m *service.Main) error {
				return third(m.CreateInvite(w.asked(id, mia, "ivy@x.example", service.Member)))
			}
		},
		"she makes a token": func(_ *world, id string, _, mia access.User) func(m *service.Main) error {
			return func(m *service.Main) error { return third(m.For(id).CreateAPIToken(mia.ID, "Laptop", nil, nil, 0)) }
		},
		"she asks for a link": func(_ *world, _ string, _, mia access.User) func(m *service.Main) error {
			return func(m *service.Main) error {
				return second(m.CreateLink(service.Link{UserID: mia.ID, For: service.ResetPassword, Email: mia.Username, Until: noon.Add(time.Hour)}))
			}
		},
		"she makes an organization": func(_ *world, _ string, _, mia access.User) func(m *service.Main) error {
			return func(m *service.Main) error { return second(m.CreateOrganization("Hers", mia.ID)) }
		},
		"she becomes an owner": func(w *world, id string, _, mia access.User) func(m *service.Main) error {
			by := w.anOwner(id, mia.ID)
			return func(m *service.Main) error { return m.SetRole(id, mia.ID, service.Owner, by) }
		},
		"she deletes it in another tab": func(w *world, _ string, _, mia access.User) func(m *service.Main) error {
			u := w.checked(mia.Username)
			return func(m *service.Main) error { return m.DeleteAccount(u) }
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			for range 2 {
				w := newWorld(t)
				ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
				id := w.organization("Boxworks", ada)
				w.joins(id, ada, mia, service.Member)
				other, u := comes(w, id, omar, mia), w.checked(mia.Username)
				got := w.atOnce(func(m *service.Main) error { return m.DeleteAccount(u) }, other)
				if what == "she makes an organization" && got[1] == nil && got[0] != nil {
					is(t, "PAY-AC38 the owner of a new one", got[0], service.ErrLastOwner)
					same(t, "PAY-AC38 she is still there", w.tries(mia.Username, passphrase), "in")
					continue
				}
				if what == "she deletes it in another tab" {
					oneOf(t, "PAY-AC38 both tabs", got, service.ErrNotFound)
				} else {
					w.must(got[0])
				}
				same(t, "PAY-AC39 she signs in", w.tries(mia.Username, passphrase), "wrong")
				same(t, "PAY-AC38 who is in it", w.people(id), "ada=owner")
				for _, column := range dbfail.Holding(t, w.DB(), mia.ID) {
					if ofAPerson[column] == goes {
						t.Errorf("PAY-AC39 when %s she is still in %s", what, column)
					}
				}
			}
		})
	}
}

// lets gives an account all that the agent of whoever runs the service is kept by.
func (w *world) lets(u access.User) {
	w.t.Helper()
	owners := w.Agents
	client, err := owners.CreateOAuthClient("Runner", []string{"http://127.0.0.1:9/callback"}, []string{"authorization_code"})
	w.must(err)
	asked := access.AuthCode{ClientID: client.ID, UserID: u.ID, RedirectURI: "http://127.0.0.1:9/callback", Scopes: []string{"look"}}
	code, err := owners.CreateAuthCode(asked)
	w.must(err)
	_, err = owners.ExchangeAuthCode(code, func(access.AuthCode) bool { return true })
	w.must(err)
	w.must(second(owners.CreateAuthCode(asked)))
	w.must(access.LookedAt(owners, client.ID, u.ID, w.now.Add(time.Hour)))
}
