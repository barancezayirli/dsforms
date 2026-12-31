package service_test

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the main database can't give is an error, never "not found", an empty list or a zero:
// nobody comes in, or is told they are no member, by a rule that could not be read (E15). A
// write that fails is not there at all, so what the program does in one go is there whole or
// not, whenever it dies. That is asked of every method, a new one too.

// filled is a main database with something in every table, and what is needed to ask for it.
type filled struct {
	*world
	ada, omar, mia          access.User
	id                      string // the organization of ada, omar, who is an admin with everything, and nobody else
	going                   string // one of omar's that is being deleted
	stopped                 string // one that is suspended, of nan
	token, forNew           string // forNew invites eve, who has no account
	inviteID, code, toShare string
	notice                  string // the secret of a link that asks an address for its yes
	endsNotice              string // the key of the link of an address that said yes, which ends its emails
	toMia                   string // the id of toShare
	client                  string
	look                    service.Look
	mail                    service.DueMail
	steps                   service.DueNote
	tokenID, grantID        string               // of omar
	reset, change, waiting  string               // links of ada, and of somebody who is not verified
	export                  string               // one that is being made and was begun, of mia's own organization
	mailed                  string               // one that is ready and whose email is owed
	payment, sending        service.PaymentEmail // to ada, still to be sent, the second claimed
	// Two emails of limits to ada that are still to be sent, the second claimed.
	limit, claimed service.LimitEmail
	// Two emails of a text to owners that are still to be sent, the second claimed.
	announced, announcing service.Announcement
	email                 service.MonthOf // one that is counted
	checkedOmar           access.User     // as his password lets him in
	question, toKeep      string          // the ids of two open questions of deletions
}

func aFilledOne(t *testing.T) *filled {
	t.Helper()
	w := newWorld(t)
	f := &filled{world: w, ada: w.account("ada"), omar: w.account("omar"), mia: w.account("mia")}
	f.id = w.organization("Boxworks", f.ada)
	w.must(w.PutOnPlan(f.id, big))
	w.joins(f.id, f.ada, f.omar, service.Admin)
	f.token = w.token(f.id, f.omar)
	client, pair := w.app(f.id, f.omar)
	f.client, f.grantID = client, pair.GrantID
	_, made, err := w.For(f.id).CreateAPIToken(f.omar.ID, "To end", nil, nil, 0)
	w.must(err)
	f.tokenID = made.ID
	f.code = w.code(f.id, f.omar, f.client)
	// It lives a minute by today's clock, and what is done with all this takes longer where it is watched for races.
	w.exec("UPDATE oauth_auth_codes SET expires_at = ?", dbconn.Timestamp(time.Now().Add(time.Hour)))
	w.lets(f.omar) // an agent of the owner of the service, as this account would have one
	f.reset, f.change = w.link(f.ada.ID, service.ResetPassword, time.Hour), w.link(f.ada.ID, service.ChangeEmail, time.Hour)
	_, err = w.CreateSession(f.ada, time.Hour)
	w.must(err)
	_, f.waiting, err = w.SignUp("wen@x.example", passphrase, "2027-01", noon.Add(time.Hour), service.Counted{Number: "number-of-wen"})
	w.must(err)
	_, _, err = w.SignUp("gone@x.example", passphrase, "2027-01", noon.Add(time.Second))
	w.must(err)
	w.now = noon.Add(time.Second)
	lea := w.account("lea")
	w.joins(f.id, f.ada, lea, service.Member)
	w.must(w.RemoveMember(f.id, lea.ID, lea.ID))
	f.toShare = w.invites(f.id, f.omar, f.mia.Username, service.Member)
	asked, err := w.NewNoticeLink(f.id, "asked@x.example", noon.Add(time.Hour), false, oneMore)
	w.must(err)
	f.notice = asked.Secret
	f.saysYes(f.id, "agreed@x.example")
	f.endsNotice, err = w.NoticeEndKey(f.id, "agreed@x.example")
	w.must(err)
	f.saysYes(f.id, "agreed2@x.example") // which has no link yet
	shared, err := w.LookAtInvite(f.toShare)
	w.must(err)
	f.toMia = shared.ID
	raw, invite, err := w.CreateInvite(service.Invite{Organization: f.id, Email: "eve@x.example", Role: service.Member, By: f.ada.ID, Until: noon.Add(time.Hour)})
	w.must(err)
	f.forNew, f.inviteID = raw, invite.ID
	w.must(w.AddAddress(f.id, service.AForm, "f1"))
	w.must(w.AddAddress(f.id, service.AForm, "f-gone"))
	w.must(w.AddressLost(f.id, "f-gone", support.SurelyLost))
	w.except(f.id, planForms(9), noon, "a friend")
	w.must(w.CopyTally(f.id, "2027-03", service.Tally{Accepted: 1, Held: 1}))
	w.must(support.HasExtra(w.DB(), f.id, "more", plan.Extra{Emails: 5}, time.Time{}))
	var left bool
	f.email, left, err = w.TakeEmail(f.id)
	w.must(err)
	if !left {
		t.Fatal("no email is left")
	}
	w.must(w.RoundDone(noon))
	w.must(w.KeepCustomer(f.id, "cus_1"))
	f.payment = service.PaymentEmail{Organization: f.id, Since: noon, User: f.ada.ID}
	w.must(w.NotePayment(f.id, noon, []string{f.ada.ID}))
	f.sending = service.PaymentEmail{Organization: f.id, Since: noon.Add(-time.Hour), User: f.ada.ID}
	w.must(w.NotePayment(f.id, f.sending.Since, []string{f.ada.ID}))
	_, err = w.ClaimPayment(f.sending, noon.Add(time.Hour), 2)
	w.must(err)
	for id, asked := range map[*string][2]string{&f.question: {service.AskOrganization, f.id}, &f.toKeep: {service.AskAccount, f.mia.ID}} {
		q, err := w.AskDeletion(asked[0], asked[1], "Made up.", service.By{Person: f.ada.ID})
		w.must(err)
		*id = q.ID
	}
	// An email of a deletion that waits, and a question that nobody answered in its time.
	for _, statement := range []string{
		"INSERT INTO deletion_letters (asked, user_id, email, name, reason, at) VALUES ('" + f.question + "', 'gone', 'gone@x.example', 'Gone', 'Made up.', '2027-03-01 00:00:00')",
		"INSERT INTO deletions_asked (id, what, about, reason, person, asked_at, until) VALUES ('old', 'account', 'gone', 'Made up.', 'ben', '2000-01-01 00:00:00', '2000-01-02 00:00:00')",
	} {
		_, err = w.DB().Exec(statement)
		w.must(err)
	}
	_, err = w.DB().Exec("INSERT INTO missing_payments (organization_id, subscription, since, invoice, disputed, confirm, tried, refused_kind, refused_brand, refused_last4) "+
		"VALUES (?, 'sub_1', 1, 'in_1', 0, 0, '', 'card', 'visa', '4242')", f.id)
	w.must(err)
	w.must(w.KeepCheckout(f.id, service.Checkout{Key: "key-1", By: f.ada.ID, Plan: big, Prices: []string{"price_1"}, Since: noon}))
	w.must(w.KeepPaidChange(f.id, service.PaidChange{Key: "key-1", Kind: service.ChangeRefused, Plan: small, After: []pay.Price{{ID: "price_1", Product: "prod_1"}}, Turn: noon}))
	w.must(w.Watch(f.id, service.PaidChange{Key: "key-1", Kind: service.ChangeMore, Turn: noon}))
	w.must(w.NoteNews(pay.News{ID: "evt_1", Kind: "product.updated", About: pay.TheProducts, At: noon}))
	w.must(w.NoteSecond(service.Second{Subscription: "sub_1", Customer: "cus_1", Organization: f.id}))
	w.must(w.NoteWarned("one"))
	_, err = w.KeepMistakes([]pay.Mistake{{Why: "made up"}})
	w.must(err)
	export, _, err := w.AskExport(w.organization("Of Mia", f.mia), f.mia.ID)
	w.must(err)
	f.export = export.ID
	f.going = w.organization("Going", f.omar)
	w.must(w.AddAddress(f.going, service.AForm, "f-going"))
	w.must(w.DeleteOrganization(f.going, "Going", f.omar.ID))
	w.must(w.ExportBegun(f.export))
	nan := w.account("nan")
	f.stopped = w.organization("Of Nan", nan)
	ready, _, err := w.AskExport(f.stopped, nan.ID)
	w.must(err)
	w.must(second(w.Suspend(f.stopped, "Made up.", service.By{Person: f.ada.ID})))
	f.mailed = ready.ID
	w.must(second(w.ExportDone(f.mailed, "b.zip", 1, noon.Add(time.Hour))))
	w.must(w.MailDue(f.id, noon))
	w.must(w.StepsDue(f.id, noon))
	looks, err := w.ToLookAt()
	w.must(err)
	mails, err := w.MailToSend()
	w.must(err)
	if len(looks) == 0 || len(mails) == 0 {
		t.Fatalf("noted are %v and %v, want one of each", looks, mails)
	}
	steps, err := w.StepsToDo()
	w.must(err)
	if len(steps) == 0 {
		t.Fatal("no step is noted")
	}
	f.look, f.mail, f.steps = looks[0], mails[0], steps[0]
	for month, one := range map[string]*service.LimitEmail{"2027-02": &f.limit, "2027-01": &f.claimed} {
		*one = service.LimitEmail{Organization: f.id, Month: month, Kind: service.OverLimit, Limit: 9, User: f.ada.ID}
		w.must(w.NoteLimit(*one, []string{f.ada.ID}, false))
	}
	w.must(second(w.ClaimLimit(f.claimed, noon.Add(time.Hour), 2)))
	_, _, err = w.Tell(service.Telling{Subject: "zz-told", Text: "zz-told"})
	w.must(err)
	w.must(w.NoteHelpers([]service.Seen{{Name: "zz-before"}}))
	announced, err := w.AnnouncementsDue(2, service.Announcement{})
	w.must(err)
	if len(announced) < 2 {
		t.Fatalf("announced are %v, want two", announced)
	}
	f.announced, f.announcing = announced[0], announced[1]
	w.must(second(w.ClaimAnnouncement(f.announcing, noon.Add(time.Hour), 2)))
	f.checkedOmar = w.checked(f.omar.Username)
	// A day of the tally that is older than any is kept, so that there is one to let go of.
	_, err = w.DB().Exec("INSERT INTO daily (day, what, organization_id, mark, n) VALUES ('2000-01-01', 'sign_up', '', 0, 1)")
	w.must(err)
	return f
}

func second[T any](_ T, err error) error        { return err }
func third[T, U any](_ T, _ U, err error) error { return err }

func methods() map[string]dbfail.Method[*filled] {
	all := reading()
	maps.Copy(all, writing())
	return all
}

func reading() map[string]dbfail.Method[*filled] {
	reads := map[string]func(f *filled) error{
		"GoneAddresses":                func(f *filled) error { return second(f.GoneAddresses(f.id)) },
		"AcceptedTerms":                func(f *filled) error { return second(f.AcceptedTerms(f.ada.ID)) },
		"OrganizationOfToken":          func(f *filled) error { return third(f.OrganizationOfToken(f.token)) },
		"Waits":                        func(f *filled) error { return second(f.Waits(f.ada.ID)) },
		"LookAtLink":                   func(f *filled) error { return second(f.LookAtLink(f.waiting, service.VerifyEmail)) },
		"EmailsUsed":                   func(f *filled) error { return second(f.EmailsUsed(f.id)) },
		"Organization":                 func(f *filled) error { return second(f.Organization(f.id)) },
		"Organizations":                func(f *filled) error { return second(f.Organizations()) },
		"FreeOneOwned":                 func(f *filled) error { return second(f.FreeOneOwned(f.ada.ID)) },
		"WithEachPlan":                 func(f *filled) error { return third(f.WithEachPlan(f.id)) },
		"Role":                         func(f *filled) error { return second(f.Role(f.id, f.ada.ID)) },
		"Members":                      func(f *filled) error { return second(f.Members(f.id)) },
		"MembershipsOf":                func(f *filled) error { return second(f.MembershipsOf(f.ada.ID)) },
		"LastUsed":                     func(f *filled) error { return second(f.LastUsed(f.ada.ID)) },
		"LastUsedOpen":                 func(f *filled) error { return second(f.LastUsedOpen(f.ada.ID)) },
		"TokensFor":                    func(f *filled) error { return third(f.TokensFor(f.id, f.ada.ID)) },
		"Invites":                      func(f *filled) error { return second(f.Invites(f.id)) },
		"InvitesTo":                    func(f *filled) error { return second(f.InvitesTo(f.mia.ID)) },
		"Leavers":                      func(f *filled) error { return second(f.Leavers(f.id)) },
		"AddressesOf":                  func(f *filled) error { return second(f.AddressesOf(f.id, f.mia.ID)) },
		"NoticeAddress":                func(f *filled) error { return second(f.NoticeAddress(f.id, "asked@x.example")) },
		"NoticeAddresses":              func(f *filled) error { return second(f.NoticeAddresses(f.id, []string{"asked@x.example"})) },
		"LookAtNoticeEnd":              func(f *filled) error { return second(f.LookAtNoticeEnd(f.endsNotice)) },
		"LookAtNoticeLink":             func(f *filled) error { return second(f.LookAtNoticeLink(f.notice)) },
		"LookAtInvite":                 func(f *filled) error { return second(f.LookAtInvite(f.toShare)) },
		"OrganizationAt":               func(f *filled) error { return second(f.OrganizationAt("f1")) },
		"Plans":                        func(f *filled) error { return second(f.Plans()) },
		"FirstPlan":                    func(f *filled) error { return second(f.FirstPlan()) },
		"Seconds":                      func(f *filled) error { return second(f.Seconds()) },
		"Warned":                       func(f *filled) error { return second(f.Warned("one")) },
		"Warnings":                     func(f *filled) error { return second(f.Warnings()) },
		"WarningsFrom":                 func(f *filled) error { return second(f.WarningsFrom("trouble")) },
		"NamedInNews":                  func(f *filled) error { return second(f.NamedInNews(f.id, "cus_1", "sub_1")) },
		"KeepsCustomer":                func(f *filled) error { return second(f.KeepsCustomer("cus_1")) },
		"Sold":                         func(f *filled) error { return third(f.Sold([]pay.Price{{ID: "price_1", Product: "prod_1"}})) },
		"DeletedAt":                    func(f *filled) error { return second(f.DeletedAt("org-gone")) },
		"Standing":                     func(f *filled) error { return second(f.Standing(f.id)) },
		"Missing":                      func(f *filled) error { return second(f.Missing(f.id)) },
		"MissingDue":                   func(f *filled) error { return second(f.MissingDue(noon)) },
		"MissingAll":                   func(f *filled) error { return second(f.MissingAll()) },
		"PaymentsDue":                  func(f *filled) error { return second(f.PaymentsDue(f.id, 2)) },
		"PaymentsOwed":                 func(f *filled) error { return second(f.PaymentsOwed(2)) },
		"Checkout":                     func(f *filled) error { return second(f.Checkout(f.id)) },
		"OnSale":                       func(f *filled) error { return third(f.OnSale()) },
		"PaidChange":                   func(f *filled) error { return second(f.PaidChange(f.id)) },
		"ChangeTried":                  func(f *filled) error { _, _, _, err := f.ChangeTried(f.id, "made-up"); return err },
		"ChangeAsked":                  func(f *filled) error { return second(f.ChangeAsked(f.id, "made-up")) },
		"Turned":                       func(f *filled) error { return second(f.Turned(catalogue())) },
		"ChangesDue":                   func(f *filled) error { return second(f.ChangesDue(noon)) },
		"Extras":                       func(f *filled) error { return second(f.Extras()) },
		"ThenInForce":                  func(f *filled) error { return second(f.ThenInForce(f.id, big, nil, noon)) },
		"NewsToLookAt":                 func(f *filled) error { return second(f.NewsToLookAt(pay.TheProducts)) },
		"Over":                         func(f *filled) error { return second(f.Over(big)) },
		"Exceptions":                   func(f *filled) error { return second(f.Exceptions()) },
		"InForce":                      func(f *filled) error { return second(f.InForce(f.id)) },
		"PlanHas":                      func(f *filled) error { _, _, _, err := f.PlanHas(f.id); return err },
		"Watched":                      func(f *filled) error { return second(f.Watched(f.id)) },
		"StoppedExtras":                func(f *filled) error { return second(f.StoppedExtras(f.id)) },
		"Usage":                        func(f *filled) error { return second(f.Usage(f.id)) },
		"Forms":                        func(f *filled) error { return second(f.Forms(f.id)) },
		"People":                       func(f *filled) error { return second(f.People(f.id)) },
		"Agreed":                       func(f *filled) error { return third(f.Agreed(f.id)) },
		"Addresses":                    func(f *filled) error { return second(f.Addresses(f.id)) },
		"LastRound":                    func(f *filled) error { return second(f.LastRound()) },
		"ToLookAt":                     func(f *filled) error { return second(f.ToLookAt()) },
		"AfterOthers":                  func(f *filled) error { return f.AfterOthers() },
		"MailToSend":                   func(f *filled) error { return second(f.MailToSend()) },
		"StepsToDo":                    func(f *filled) error { return second(f.StepsToDo()) },
		"MailNote":                     func(f *filled) error { return third(f.MailNote(f.id)) },
		"StepsNote":                    func(f *filled) error { return third(f.StepsNote(f.id)) },
		"LimitsDue":                    func(f *filled) error { return second(f.LimitsDue(f.id, 2)) },
		"Suspended":                    func(f *filled) error { return second(f.Suspended(f.id)) },
		"ServiceOwner":                 func(f *filled) error { return third(f.ServiceOwner("ada@x.example")) },
		"OrganizationThere":            func(f *filled) error { return second(f.OrganizationThere(f.id)) },
		"AccountThere":                 func(f *filled) error { return second(f.AccountThere(f.ada.ID)) },
		"Question":                     func(f *filled) error { return second(f.Question(f.question)) },
		"LettersOfDeletions":           func(f *filled) error { return second(f.LettersOfDeletions()) },
		"FindOrganizations":            func(f *filled) error { _, _, _, err := f.FindOrganizations("box", ""); return err },
		"FindOrganizations, after one": func(f *filled) error { _, _, _, err := f.FindOrganizations("", f.id); return err },
		"FindOver":                     func(f *filled) error { _, _, _, err := f.FindOver("", ""); return err },
		"FindOver, after one":          func(f *filled) error { _, _, _, err := f.FindOver("", f.id); return err },
		"FindByForm":                   func(f *filled) error { return second(f.FindByForm("f1")) },
		"FindAccounts":                 func(f *filled) error { _, _, _, err := f.FindAccounts("ada", ""); return err },
		"FindAccounts, after one":      func(f *filled) error { _, _, _, err := f.FindAccounts("", f.ada.ID); return err },
		"Look":                         func(f *filled) error { return second(f.Look(f.id)) },
		"HowItIs":                      func(f *filled) error { return second(f.HowItIs()) },
		"MayMisuse":                    func(f *filled) error { return second(f.MayMisuse()) },
		"ServiceLog":                   func(f *filled) error { return second(f.ServiceLog()) },
		"HasFreeOne":                   func(f *filled) error { return second(f.HasFreeOne(f.ada.ID)) },
		"OnlyOwnerOf":                  func(f *filled) error { return second(f.OnlyOwnerOf(f.ada.ID)) },
		"ExportsOf":                    func(f *filled) error { return second(f.ExportsOf(f.id)) },
		"Exports":                      func(f *filled) error { return second(f.Exports()) },
		"BeingDeleted":                 func(f *filled) error { return second(f.BeingDeleted()) },
		"ToldOfTerms":                  func(f *filled) error { return third(f.ToldOfTerms(f.ada.ID, "2030-01-01")) },
		"AnnouncementsDue":             func(f *filled) error { return second(f.AnnouncementsDue(2, service.Announcement{})) },
		"AnnouncedTo":                  func(f *filled) error { return third(f.AnnouncedTo(f.announced)) },
		"PaidChecks":                   func(f *filled) error { return second(f.PaidChecks()) },
		"PaidNight":                    func(f *filled) error { return second(f.PaidNight()) },
		// Of access, and asked here for what the service does with an email.
		"GetUserByUsername": func(f *filled) error { return second(f.GetUserByUsername("Ada <ada@x.example>")) },
		"CheckPassword":     func(f *filled) error { return second(f.CheckPassword("Ada <ada@x.example>", passphrase)) },
		"FirstMessage":      func(f *filled) error { return third(f.FirstMessage(f.id)) },
		"InForceAndFirst": func(f *filled) error {
			_, _, _, err := f.InForceAndFirst(f.id)
			return err
		},
	}
	out := map[string]dbfail.Method[*filled]{}
	for name, ask := range reads {
		out[name] = dbfail.Method[*filled]{Ask: ask}
	}
	return out
}

func writing() map[string]dbfail.Method[*filled] {
	writes := map[string]func(f *filled) error{
		"CreateAccount": func(f *filled) error { return second(f.CreateAccount("jon@x.example", passphrase, "2027-01")) },
		"CreateLink": func(f *filled) error {
			return second(f.CreateLink(service.Link{UserID: f.ada.ID, For: service.ResetPassword, Email: "ada@x.example", Until: noon.Add(time.Hour)}))
		},
		"SignUp": func(f *filled) error {
			return third(f.SignUp("jon@x.example", passphrase, "2027-01", noon.Add(time.Hour), service.Counted{Number: "number-of-jon"}))
		},
		"SignUp, once more": func(f *filled) error {
			return third(f.SignUp("wen@x.example", "another passphrase", "2027-02", noon.Add(time.Hour), service.Counted{Number: "number-of-wen-again"}))
		},
		"Verify":             func(f *filled) error { return second(f.Verify(f.waiting)) },
		"AddMadeAddress":     func(f *filled) error { return second(f.AddMadeAddress(f.id, "f2")) },
		"FirstFormMade":      func(f *filled) error { return f.FirstFormMade(f.id) },
		"FirstMessageCame":   func(f *filled) error { return f.FirstMessageCame(f.id) },
		"HadMessages":        func(f *filled) error { return f.HadMessages(f.id) },
		"SetPasswordByLink":  func(f *filled) error { return second(f.SetPasswordByLink(f.reset, "another passphrase")) },
		"SetEmailByLink":     func(f *filled) error { return third(f.SetEmailByLink(f.change)) },
		"DropUnverified":     func(f *filled) error { return f.DropUnverified() },
		"CreateOrganization": func(f *filled) error { return second(f.CreateOrganization("New", f.ada.ID)) },
		"RenameOrganization": func(f *filled) error { return f.RenameOrganization(f.id, "Another") },
		"PutOnPlan":          func(f *filled) error { return f.PutOnPlan(f.id, small) },
		"DeleteOrganization": func(f *filled) error { return f.DeleteOrganization(f.id, "Boxworks", f.ada.ID) },
		"Suspend":            func(f *filled) error { return second(f.Suspend(f.id, "Made up.", service.By{Person: f.ada.ID})) },
		"Restore":            func(f *filled) error { return second(f.Restore(f.stopped, service.By{})) },
		"LogUse": func(f *filled) error {
			return f.LogUse(service.By{Person: f.ada.ID, Agent: "agent"}, "find accounts", "", service.EndDone)
		},
		"SetLimits": func(f *filled) error {
			return f.SetLimits(service.Exception{Organization: f.id, Why: "a friend", Exception: plan.Exception{Change: planForms(3), LastDay: noon.AddDate(0, 0, 9)}}, false, service.By{}, "set limits")
		},
		"AskDeletion": func(f *filled) error {
			return second(f.AskDeletion(service.AskAccount, f.omar.ID, "Made up.", service.By{Person: f.ada.ID, Agent: "agent"}))
		},
		"KeepAsked": func(f *filled) error { return f.KeepAsked(f.toKeep, service.By{Person: f.ada.ID}) },
		"DeleteAsked": func(f *filled) error {
			return f.DeleteAsked(f.question, service.Asked{Reason: "Made up."}.ReasonMark(), service.By{Person: f.ada.ID})
		},
		"LetterSent":       func(f *filled) error { return f.LetterSent(service.Letter{Asked: f.question, UserID: "gone"}) },
		"LetGoOfQuestions": func(f *filled) error { return f.LetGoOfQuestions() },
		"CountFailedStep":  func(f *filled) error { return f.CountFailedStep(f.id, "refuses@x.example") },
		"CountRefused":     func(f *filled) error { return f.CountRefused(f.id, "refuses@x.example") },
		"LetGoOfDays":      func(f *filled) error { return f.LetGoOfDays() },
		"EndAgentsBut":     func(f *filled) error { return f.EndAgentsBut(f.ada.ID) },
		"LogCharges":       func(f *filled) error { return f.LogCharges(f.stopped, service.DidStopCharges, service.EndDone) },
		"OrganizationGone": func(f *filled) error { return f.OrganizationGone(f.going) },
		"SetRole":          func(f *filled) error { return f.SetRole(f.id, f.omar.ID, service.Member, f.ada.ID) },
		"RemoveMember":     func(f *filled) error { return f.RemoveMember(f.id, f.omar.ID, f.ada.ID) },
		"SetLastUsed":      func(f *filled) error { return f.SetLastUsed(f.id, f.omar.ID) },
		"CreateInvite": func(f *filled) error {
			return third(f.CreateInvite(service.Invite{Organization: f.id, Email: "new@x.example", Role: service.Admin, By: f.omar.ID, Until: noon.Add(time.Hour)}))
		},
		"TakeBackInvite": func(f *filled) error { return second(f.TakeBackInvite(f.id, f.inviteID, f.ada.ID)) },
		"Join":           func(f *filled) error { return second(f.Join(f.toShare, f.mia.ID)) },
		"JoinInvited":    func(f *filled) error { return second(f.JoinInvited(f.toMia, f.mia.ID)) },
		"DeclineInvite":  func(f *filled) error { return f.DeclineInvite(f.toMia, f.mia.ID) },
		"JoinAnew": func(f *filled) error {
			return third(f.JoinAnew(f.forNew, "another passphrase", "2027-02", service.Counted{Number: "number-of-eve"}))
		},
		"NewNoticeLink": func(f *filled) error {
			return second(f.NewNoticeLink(f.id, "new@x.example", noon.Add(time.Hour), false, oneMore))
		},
		"NoticeEndKey": func(f *filled) error { return second(f.NoticeEndKey(f.id, "agreed2@x.example")) },
		"SayNo":        func(f *filled) error { return second(f.SayNo(f.endsNotice)) },
		"SayYes":       func(f *filled) error { return third(f.SayYes(f.notice)) },
		"LeaverDone":   func(f *filled) error { return f.LeaverDone(f.id, "lea@x.example") },
		"EndToken":     func(f *filled) error { return f.EndToken(f.id, f.tokenID, f.ada.ID) },
		"EndApp":       func(f *filled) error { return f.EndApp(f.id, f.grantID, f.ada.ID) },
		"AddAddress":   func(f *filled) error { return f.AddAddress(f.id, service.AForm, "f2") },
		"AddressFound": func(f *filled) error { return f.AddressFound(f.id, "f-gone") },
		"AddressLost":  func(f *filled) error { return f.AddressLost(f.id, "f1", support.SurelyLost) },
		"BeginPutBack": func(f *filled) error {
			p, err := f.BeginPutBack(f.id)
			if err != nil {
				return err
			}
			defer p.Close()
			if _, err := p.Addresses([]service.Address{{ID: "f2", Of: service.AForm}}, []string{"f1"}); err != nil {
				return err
			}
			return p.Commit()
		},
		"AskExport":         func(f *filled) error { return third(f.AskExport(f.id, f.ada.ID)) },
		"ExportBegun":       func(f *filled) error { return f.ExportBegun(f.export) },
		"ExportDone":        func(f *filled) error { return second(f.ExportDone(f.export, "a.zip", 1, noon.Add(time.Hour))) },
		"ExportStopped":     func(f *filled) error { return f.ExportStopped(f.export) },
		"ExportPutBack":     func(f *filled) error { return f.ExportPutBack(f.export) },
		"ExportMailBegun":   func(f *filled) error { return f.ExportMailBegun(f.mailed) },
		"ExportMailSettled": func(f *filled) error { return f.ExportMailSettled(f.mailed) },
		"DropExport":        func(f *filled) error { return f.DropExport(f.export) },
		"SetPlan": func(f *filled) error {
			return second(f.SetPlan(big, service.PlanChange{Change: plan.Change{Forms: ptr(8)}, First: true}))
		},
		"SetPlan, a new one": func(f *filled) error {
			return second(f.SetPlan("new", service.PlanChange{Name: ptr("New"), Change: settings(1, 1, 1, 1, 1, true), First: true}))
		},
		"KeepCustomer": func(f *filled) error { return f.KeepCustomer(f.id, "cus_2") },
		"MissingTried": func(f *filled) error {
			return f.MissingTried(f.id, pay.Card{Kind: "card", Brand: "visa", Last4: "4242"}, true, true)
		},
		"MissingNext":   func(f *filled) error { return f.MissingNext(f.id, noon) },
		"MissingEnding": func(f *filled) error { return f.MissingEnding(f.id) },
		"MissingOver":   func(f *filled) error { return f.MissingOver(f.id) },
		"MissingGone":   func(f *filled) error { return f.MissingGone(f.id, "sub_1", noon) },
		"NotePayment":   func(f *filled) error { return f.NotePayment(f.id, noon.Add(time.Hour), []string{f.ada.ID}) },
		"ClaimPayment": func(f *filled) error {
			return second(f.ClaimPayment(f.payment, noon.Add(time.Hour), 2))
		},
		"SettlePayment":  func(f *filled) error { return f.SettlePayment(f.payment) },
		"PaymentSent":    func(f *filled) error { return f.PaymentSent(f.payment) },
		"UnclaimPayment": func(f *filled) error { return f.UnclaimPayment(f.sending) },
		"PaymentFailed":  func(f *filled) error { return second(f.PaymentFailed(f.payment)) },
		"KeepCheckout": func(f *filled) error {
			return f.KeepCheckout(f.id, service.Checkout{Key: "key-2", By: f.ada.ID, Plan: big, Prices: []string{"price_1"}, Since: noon})
		},
		"KeepPage": func(f *filled) error {
			return f.KeepPage(f.id, "key-1", pay.Page{ID: "cs_1", URL: "https://pay.example/c/cs_1", Until: noon})
		},
		"CameBack": func(f *filled) error { return f.CameBack(f.id, "key-1", noon) },
		"KeepPaidChange": func(f *filled) error {
			return f.KeepPaidChange(f.id, service.PaidChange{Key: "key-2", Kind: service.ChangeKeep, Turn: noon})
		},
		"Watch": func(f *filled) error {
			return f.Watch(f.id, service.PaidChange{Key: "key-2", Kind: service.ChangeMore, Turn: noon})
		},
		"LookedFor":      func(f *filled) error { return f.LookedFor(f.id, "key-1", noon) },
		"WatchOver":      func(f *filled) error { return f.WatchOver(f.id, "key-1") },
		"PaidChangeOver": func(f *filled) error { return f.PaidChangeOver(f.id, "key-1") },
		"RefusalRead":    func(f *filled) error { return f.RefusalRead(f.id, "key-1", nil, true) },
		"CheckoutOver":   func(f *filled) error { return f.CheckoutOver(f.id, "key-1") },
		"Settle": func(f *filled) error {
			s := f.paid()
			s.State = pay.Ended
			return f.Settle(f.id, s)
		},
		"TakeCatalogue":  func(f *filled) error { return f.TakeCatalogue(catalogue()) },
		"ChangeAnswered": func(f *filled) error { return f.ChangeAnswered(f.id, "key-1") },
		"PutOffChange":   func(f *filled) error { return f.PutOffChange(f.id, "key-1", noon) },
		"PutOffSecond":   func(f *filled) error { return f.PutOffSecond("sub_1", noon) },
		"NoteSecond": func(f *filled) error {
			return f.NoteSecond(service.Second{Subscription: "sub_2", Customer: "cus_1", Organization: f.id})
		},
		"SecondPaidBack": func(f *filled) error { return f.SecondPaidBack("sub_1", pay.Money{Amount: 1, Currency: "usd"}) },
		"SecondTold":     func(f *filled) error { return f.SecondTold("sub_1") },
		"NoSecond":       func(f *filled) error { return f.NoSecond("sub_1") },
		"NoteWarned":     func(f *filled) error { return f.NoteWarned("other") },
		"ClaimNote":      func(f *filled) error { return second(f.ClaimNote("other", noon)) },
		"WarningOver":    func(f *filled) error { return f.WarningOver("one") },
		"NoteDeleted":    func(f *filled) error { return f.NoteDeleted("org-gone") },
		"NoteNews": func(f *filled) error {
			return f.NoteNews(pay.News{ID: "evt_2", Kind: "price.updated", About: pay.TheProducts, At: noon})
		},
		"NewsLookedAt": func(f *filled) error { return f.NewsLookedAt("evt_1") },
		"KeepMistakes": func(f *filled) error {
			return second(f.KeepMistakes([]pay.Mistake{{Product: "prod_x", Setting: "forms", Why: "made up"}}))
		},
		"MistakesTold": func(f *filled) error { return f.MistakesTold([]pay.Mistake{{Why: "made up"}}) },
		"SetException": func(f *filled) error {
			return f.SetException(service.Exception{Organization: f.id, Exception: plan.Exception{Change: planForms(5), LastDay: noon}, Why: "x"})
		},
		"ReplaceException": func(f *filled) error {
			return second(f.ReplaceException(service.Exception{Organization: f.id, Exception: plan.Exception{Change: planForms(5), LastDay: noon}, Why: "x"}))
		},
		"DeleteUser":    func(f *filled) error { return f.DeleteUser(f.omar.ID) },
		"DeleteAccount": func(f *filled) error { return f.DeleteAccount(f.checkedOmar) },
		"EndException":  func(f *filled) error { return f.EndException(f.id) },
		"AcceptTerms":   func(f *filled) error { return f.AcceptTerms(f.omar.ID, "2030-01-01") },
		"NoteTerms":     func(f *filled) error { return f.NoteTerms("2030-01-01", true) },
		"NotePrivacy":   func(f *filled) error { return f.NotePrivacy(service.Seen{Name: "2030-01-01", Text: "zz-text"}, true) },
		"NoteHelpers":   func(f *filled) error { return f.NoteHelpers([]service.Seen{{Name: "zz-helper", Text: "zz-text"}}) },
		"ClaimAnnouncement": func(f *filled) error {
			return second(f.ClaimAnnouncement(f.announced, noon.Add(time.Hour), 2))
		},
		"SettleAnnouncement":  func(f *filled) error { return f.SettleAnnouncement(f.announced) },
		"UnclaimAnnouncement": func(f *filled) error { return f.UnclaimAnnouncement(f.announcing) },
		"AnnouncementSent":    func(f *filled) error { return f.AnnouncementSent(f.announced) },
		"AnnouncementFailed":  func(f *filled) error { return second(f.AnnouncementFailed(f.announced)) },
		"Tell": func(f *filled) error {
			_, _, err := f.Tell(service.Telling{Subject: "zz-subject", Text: "zz-text"})
			return err
		},
		"CopyTally": func(f *filled) error { return f.CopyTally(f.id, "2027-03", service.Tally{Accepted: 9, Held: 9}) },
		"CopyTallies": func(f *filled) error {
			of := service.MonthOf{Organization: f.id, Month: "2027-03"}
			return f.CopyTallies(map[service.MonthOf]service.Tally{of: {Accepted: 9, Held: 9}})[f.id]
		},
		"TakeEmail":     func(f *filled) error { return third(f.TakeEmail(f.id)) },
		"GiveEmailBack": func(f *filled) error { return f.GiveEmailBack(f.email) },
		"RoundDone":     func(f *filled) error { return f.RoundDone(noon.Add(time.Hour)) },
		"KeepPaidCheck": func(f *filled) error { return f.KeepPaidCheck(f.id, service.PaidCheck{Looked: noon}) },
		"PaidNightDone": func(f *filled) error { return f.PaidNightDone(noon) },
		"LookedAt":      func(f *filled) error { return f.LookedAt(f.look) },
		"MailDue":       func(f *filled) error { return f.MailDue(f.id, noon.Add(-time.Hour)) },
		"MailSent":      func(f *filled) error { return f.MailSent(f.mail) },
		"MailNext":      func(f *filled) error { return f.MailNext(f.mail, noon.Add(time.Hour)) },
		"StepsDue":      func(f *filled) error { return f.StepsDue(f.id, noon.Add(-time.Hour)) },
		"StepsDueOfMany": func(f *filled) error {
			return f.StepsDueOfMany([]string{f.id}, noon.Add(-time.Hour))[f.id]
		},
		"StepsNext": func(f *filled) error { return f.StepsNext(f.steps, noon.Add(time.Hour)) },
		"NoteLimit": func(f *filled) error {
			return f.NoteLimit(service.LimitEmail{Organization: f.id, Month: "2027-03", Kind: service.OverLimit, Limit: 9}, []string{f.ada.ID}, false)
		},
		"ClaimLimit":        func(f *filled) error { return second(f.ClaimLimit(f.limit, noon.Add(time.Hour), 2)) },
		"LimitSent":         func(f *filled) error { return f.LimitSent(f.limit) },
		"SettleLimit":       func(f *filled) error { return f.SettleLimit(f.limit) },
		"UnclaimLimit":      func(f *filled) error { return f.UnclaimLimit(f.claimed) },
		"LimitFailed":       func(f *filled) error { return second(f.LimitFailed(f.limit)) },
		"KeepStoppedExtras": func(f *filled) error { return f.KeepStoppedExtras(f.id, nil) },
		// What For gives, which writes the organization too.
		"For, a token": func(f *filled) error { return third(f.For(f.id).CreateAPIToken(f.omar.ID, "Phone", nil, nil, 0)) },
		"For, a code": func(f *filled) error {
			return second(f.For(f.id).CreateAuthCode(access.AuthCode{ClientID: f.client, UserID: f.omar.ID}))
		},
		"For, an app": func(f *filled) error { return second(f.For(f.id).ExchangeAuthCode(f.code, acceptAll)) },
	}
	out := map[string]dbfail.Method[*filled]{}
	for name, ask := range writes {
		out[name] = dbfail.Method[*filled]{Ask: ask, Writes: true}
	}
	// Notes are written together, and a write of them that fails is tried once more.
	noteIs := func(f *filled, table, is string, args ...any) error {
		var there bool
		err := f.DB().QueryRow("SELECT EXISTS (SELECT 1 FROM "+table+" WHERE organization_id = ? AND "+is+")", append([]any{f.id}, args...)...).Scan(&there)
		if err == nil && !there {
			err = errors.New("the note is as it was")
		}
		return err
	}
	earlier, later := dbconn.Timestamp(noon.Add(-time.Hour)), dbconn.Timestamp(noon.Add(time.Hour))
	for name, again := range map[string]func(f *filled) error{
		"StepsDue":       func(f *filled) error { return noteIs(f, "steps_due", "due = ? AND note <> ?", earlier, f.steps.Note) },
		"StepsDueOfMany": func(f *filled) error { return noteIs(f, "steps_due", "due = ? AND note <> ?", earlier, f.steps.Note) },
		"StepsNext":      func(f *filled) error { return noteIs(f, "steps_due", "due = ?", later) },
		"MailNext":       func(f *filled) error { return noteIs(f, "mail_due", "due = ?", later) },
		"MailDue":        func(f *filled) error { return noteIs(f, "mail_due", "due = ? AND note <> ?", earlier, f.mail.Note) },
		"MailSent": func(f *filled) error {
			_, found, err := f.MailNote(f.id)
			if err == nil && found {
				err = errors.New("the note is still there")
			}
			return err
		},
	} {
		one := out[name]
		one.Again = again
		out[name] = one
	}
	return out
}

func TestEveryMethodOfTheMainDatabaseIsAskedWhatItSaysInTrouble(t *testing.T) { // E15
	t.Parallel()
	elsewhere := map[string]string{"Close": "of the tests", "DB": "of a backup", "SetLastUsedLater": "says nothing; last_later_test.go",
		"DatabaseMadeLater": "says nothing; made_test.go", "CopyTallyLater": "says nothing; gathered_test.go"}
	accounts := reflect.TypeFor[*access.Accounts]()
	for i := range accounts.NumMethod() {
		elsewhere[accounts.Method(i).Name] = "in access"
	}
	for _, both := range []string{"GetUserByUsername", "CheckPassword", "DeleteUser"} {
		delete(elsewhere, both)
	}
	for _, problem := range dbfail.Whole(reflect.TypeFor[*service.Main](), methods(), elsewhere) {
		t.Errorf("E15 %s", problem)
	}
}

func TestWhatTheMainDatabaseCanNotGiveIsAnError(t *testing.T) { // E15, ORG-AC13
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	f := aFilledOne(t)
	dbfail.Refused(t, f.DB(), f, reading())
}

// inParts sweeps over the writes, which are many, in parts side by side. Each has a process
// and a database of its own, and every write is in one of them.
func inParts(t *testing.T, sweep func(t *testing.T, f *filled, writes map[string]dbfail.Method[*filled])) {
	t.Helper()
	const parts = 3
	for part := range parts {
		t.Run(fmt.Sprintf("part %d of %d", part+1, parts), func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) {
				return
			}
			sweep(t, aFilledOne(t), dbfail.Part(writing(), part, parts))
		})
	}
}

func TestAWriteThatTheMainDatabaseRefusesChangesNothing(t *testing.T) { // E15, ORG-AC13
	t.Parallel()
	inParts(t, func(t *testing.T, f *filled, writes map[string]dbfail.Method[*filled]) {
		dbfail.Refused(t, f.DB(), f, writes)
	})
}

// TestAWriteOfTheMainDatabaseIsThereWholeOrNotAtAll: an organization with its owner, an
// account with its terms, a removal with all that ends by it.
func TestAWriteOfTheMainDatabaseIsThereWholeOrNotAtAll(t *testing.T) { // ORG-AC13, ORG-AC14, ORG-AC2
	t.Parallel()
	// CreateAccount, CreateOrganization and Join write two tables, SetRole too, a removal six.
	inParts(t, func(t *testing.T, f *filled, writes map[string]dbfail.Method[*filled]) {
		if half := dbfail.Half(t, f.DB(), f, writes); half < 3 { // of each part, so 9 at least of all together
			t.Errorf("there are %d second tables, so this tests little of it", half)
		}
	})
}

// TestAStartThatCanNotReadTheMainDatabaseIsNone: whichever query of a start is refused, that
// is an error with the reason, and no new service.
func TestAStartThatCanNotReadTheMainDatabaseIsNone(t *testing.T) { // E15
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	f := aFilledOne(t)
	q := dbfail.Watch(t, f.DB())
	var err error
	q.Each(t, func() {
		var m *service.Main
		if m, err = service.Open(f.dir); err == nil {
			err = second(m.Plans())
			err = errors.Join(err, m.Close())
		}
	}, func(refused string) {
		if err == nil || errors.Is(err, service.ErrNotFound) {
			t.Errorf("E15 a start %s says %v", refused, err)
		}
	})
	is(t, "a start when all is well", err, nil)
	q.Unwatched(func() { same(t, "E15 the people", f.people(f.id), "ada=owner omar=admin") })
}

// oneMore gives the emails that an address gets without end.
func oneMore() (func(), bool) { return func() {}, true }
