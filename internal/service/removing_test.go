package service_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An organization is deleted (T29 of phase 3): the main database's side of it. What is expected
// comes from PAY-R21, AC36 and AC37 of planning/specs/payments.md, from E18, E19 and E23 of the
// design, and from ORG-R6 and AC35 of planning/specs/organizations.md.

func TestOnlyAnOwnerDeletesAnOrganization(t *testing.T) { // PAY-AC36, PAY-R21, ORG-R6
	t.Parallel()
	w, id, who := crew(t)
	kept := dbfail.Keep(t, w.DB())
	for _, by := range []string{"omar", "nina", "mia", "lea", "eve", "nobody", ""} {
		userID := by
		if u, ok := who[by]; ok {
			userID = u.ID
		}
		is(t, "PAY-R21 deleted by "+by, w.DeleteOrganization(id, "Boxworks", userID), service.ErrMayNot)
		is(t, "ORG-R6 one that never was, by "+by, w.DeleteOrganization("no-such-one", "Boxworks", userID), service.ErrMayNot)
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("PAY-R21 refused, it changed\n%s", changed)
	}
	for _, by := range []string{"ada", "bob"} {
		is(t, "PAY-R21 deleted by "+by, w.DeleteOrganization(id, "Boxworks", who[by].ID), nil)
		is(t, "PAY-AC36 by "+by+", once more", w.DeleteOrganization(id, "Boxworks", who["ada"].ID), service.ErrMayNot)
		kept.Back()
	}
}

// TestItsNameHasToBeTyped as somebody reads it on the page: with the same letters.
func TestItsNameHasToBeTyped(t *testing.T) { // PAY-AC36
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Größe  & Söhne", ada) // with two blanks, which a page shows as one
	kept := dbfail.Keep(t, w.DB())
	for typed, want := range map[string]error{
		"Größe & Söhne": nil, "Größe  & Söhne": nil, "  Größe & Söhne\t": nil, "Größe\u00a0& Söhne": nil,
		"": service.ErrOtherName, " ": service.ErrOtherName, "größe & söhne": service.ErrOtherName, "Größe": service.ErrOtherName,
		"Größe & Söhne.": service.ErrOtherName, "Größe&Söhne": service.ErrOtherName, "Groesse & Soehne": service.ErrOtherName,
		id: service.ErrOtherName, "%": service.ErrOtherName, "Größe & Söhne\x00": service.ErrOtherName, "\xff": service.ErrOtherName,
		strings.Repeat("Größe & Söhne", 9999): service.ErrOtherName,
	} {
		what := fmt.Sprintf("PAY-AC36 with %.40q typed", typed)
		is(t, what, w.DeleteOrganization(id, typed, ada.ID), want)
		if changed := kept.Changed(); (changed != "") != (want == nil) {
			t.Errorf("%s it changed\n%s", what, changed)
		}
		kept.Back()
	}
}

// TestWhatIsPaidHasToBeCancelledFirst: only what goes on by itself keeps it.
func TestWhatIsPaidHasToBeCancelledFirst(t *testing.T) { // PAY-AC36, PAY-R21, PAY-R14
	t.Parallel()
	first := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	for what, tc := range map[string]struct {
		stands func(w *world, id string)
		want   error
	}{
		"nothing":        {func(*world, string) {}, nil},
		"a plan":         {func(w *world, id string) { w.standsAs(id, w.paid("small")) }, service.ErrPaidFor},
		"an extra alone": {func(w *world, id string) { w.standsAs(id, w.paid("mail")) }, service.ErrPaidFor},
		"a plan whose payment is missing": {func(w *world, id string) {
			s := w.paid("small")
			s.State, s.Failed = pay.Late, w.now.Add(-time.Hour)
			w.standsAs(id, s)
		}, service.ErrPaidFor},
		"a plan that a smaller one follows": {func(w *world, id string) {
			s := w.paid("big")
			s.Next, s.NextAt = prices("small"), first
			w.standsAs(id, s)
		}, service.ErrPaidFor},
		"a plan that is cancelled, and an extra that goes on": {func(w *world, id string) {
			s := w.paid("small", "mail")
			s.Next, s.NextAt = prices("mail"), first
			w.standsAs(id, s)
		}, service.ErrPaidFor},
		"a plan that is cancelled": {func(w *world, id string) {
			s := w.paid("small", "mail")
			s.NextAt = first
			w.standsAs(id, s)
		}, nil},
		"a plan that is over": {func(w *world, id string) {
			w.standsAs(id, w.paid("small"))
			w.now = w.now.Add(time.Minute)
			s := w.paid()
			s.State = pay.Ended
			w.standsAs(id, s)
		}, nil},
		// The page to cancel is closed to it, so the deletion ends what it pays (T62 of phase 6).
		"a plan, while it is suspended": {func(w *world, id string) {
			w.standsAs(id, w.paid("small", "mail"))
			w.suspended(id)
		}, nil},
		"a plan whose payment is missing, while it is suspended": {func(w *world, id string) {
			s := w.paid("small")
			s.State, s.Failed = pay.Late, w.now.Add(-time.Hour)
			w.standsAs(id, s)
			w.suspended(id)
		}, nil},
		"a plan, and it was suspended before": {func(w *world, id string) {
			w.standsAs(id, w.paid("small"))
			w.suspended(id)
			changed, err := w.Restore(id, service.By{})
			w.must(err)
			if !changed {
				w.t.Fatal("LCH-R11 it is not restored")
			}
		}, service.ErrPaidFor},
		"nothing yet, by a customer":           {func(w *world, id string) { w.must(w.KeepCustomer(id, "cus_1")) }, nil},
		"nothing, on a plan that it was given": {func(w *world, id string) { w.pays(id, "Big (made up)") }, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id := soldWorld(t)
			by := w.anOwner(id, "")
			tc.stands(w, id)
			kept := dbfail.Keep(t, w.DB())
			is(t, "PAY-AC36 with "+what+" paid", w.DeleteOrganization(id, "One", by), tc.want)
			if changed := kept.Changed(); tc.want != nil && changed != "" {
				t.Errorf("PAY-AC36 refused, it changed\n%s", changed)
			}
			if tc.want != nil { // which a name that is wrong changes nothing about
				is(t, "PAY-AC36 with "+what+" paid and another name", w.DeleteOrganization(id, "Two", by), tc.want)
			}
		})
	}
}

// TestARowThatOnlyWaitsIsNoChoice: a refusal that nobody has read yet, and a former price that Stripe
// takes on the 1st, ask Stripe for nothing. What Stripe has counts, whatever such a row wants: somebody
// has cancelled there, or let it go on there.
func TestARowThatOnlyWaitsIsNoChoice(t *testing.T) { // PAY-AC36, PAY-R21, T31 M4
	t.Parallel()
	first := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	for _, kind := range []string{service.ChangeUnread, service.ChangeHeld} {
		for wants, wish := range map[string][]pay.Price{"to go on": nil, "a smaller plan": prices("small"), "to end": {}} {
			for _, ends := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s wants %s, it ends at Stripe %v", kind, wants, ends), func(t *testing.T) {
					t.Parallel()
					w, id := soldWorld(t)
					by := w.anOwner(id, "")
					s := w.paid("big")
					if ends {
						s.NextAt = first
					}
					w.standsAs(id, s)
					w.must(w.KeepPaidChange(id, service.PaidChange{Key: "zz-row", Kind: kind, Plan: "prod_big", Prices: prices("big"), Before: wish, After: wish, Held: prices("big"), Turn: s.PaidUntil}))
					stands, err := w.Standing(id)
					w.must(err)
					same(t, "PAY-AC36 it goes on", stands.GoesOn(), !ends)
					want := service.ErrPaidFor
					if ends {
						want = nil
					}
					is(t, "PAY-AC36 to delete it", w.DeleteOrganization(id, "One", by), want)
				})
			}
		}
	}
}

// TestWhatIsLeftToDoIsKnown until the last step: who it is at Stripe goes last of all.
func TestWhatIsLeftToDoIsKnown(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	w, id := soldWorld(t)
	other := w.organization("Other", w.account("omar"))
	same(t, "PAY-AC37 with nothing deleted there is", w.beingDeleted(w.Main), []service.Deleted{})
	s := w.paid("small")
	s.NextAt = time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	w.standsAs(id, s)
	w.must(w.DeleteOrganization(id, "One", w.anOwner(id, "")))
	w.must(w.DeleteOrganization(other, "Other", w.anOwner(other, "")))
	want := []service.Deleted{{ID: id, Customer: "cus_1", Subscription: "sub_1"}, {ID: other}}
	slices.SortFunc(want, func(x, y service.Deleted) int { return strings.Compare(x.ID, y.ID) })
	w.now = time.Date(2027, 4, 2, 0, 0, 0, 0, time.UTC) // Stripe may have it all the same
	same(t, "PAY-AC37 a program that is started next has", w.beingDeleted(w.opened()), want)
	w.must(w.OrganizationGone(id))
	same(t, "PAY-AC37 after the last step of one", w.beingDeleted(w.Main), []service.Deleted{{ID: other}})
}

// beingDeleted is that list, by id.
func (w *world) beingDeleted(m *service.Main) []service.Deleted {
	w.t.Helper()
	all, err := m.BeingDeleted()
	w.must(err)
	slices.SortFunc(all, func(x, y service.Deleted) int { return strings.Compare(x.ID, y.ID) })
	return all
}

// fills gives an organization a row in every table that says whose its rows are. Its owner is by,
// and it gives the id of what an app of theirs was allowed.
func (w *world) fills(id string, by access.User) (grant string) {
	w.t.Helper()
	mark := by.Username
	w.must(w.PutOnPlan(id, big))
	goes := w.account("goes-from-" + id[:8])
	w.joins(id, by, goes, service.Member)
	w.emailBecomes(goes, "later-"+goes.Username)
	w.must(w.RemoveMember(id, goes.ID, by.ID))
	w.invites(id, by, "asked-"+mark, service.Member)
	w.token(id, by)
	client, pair := w.app(id, by)
	w.code(id, by, client)
	w.must(second(w.NewNoticeLink(id, "notices-"+mark, noon.Add(time.Hour), false, oneMore)))
	w.must(w.AddAddress(id, service.AWaitlist, "w-"+id))
	w.except(id, planForms(7), noon, "a friend")
	w.must(w.CopyTally(id, "2027-02", service.Tally{Accepted: 2, Held: 3}))
	w.must(w.FirstFormMade(id))
	w.must(w.CountFailedStep(id, "refused-"+mark))
	w.must(support.HasExtra(w.DB(), id, "more", plan.Extra{Emails: 5}, time.Time{}))
	w.must(third(w.TakeEmail(id)))
	w.must(w.KeepCustomer(id, "cus_of_"+id))
	w.must(w.NoteNews(pay.News{ID: "evt_of_" + id, Kind: "invoice.paid", About: pay.ACustomer, Organization: id, Customer: "cus_of_" + id, At: noon}))
	w.must(third(w.AskExport(id, by.ID)))
	w.must(w.KeepCheckout(id, service.Checkout{Key: "key-" + mark, By: by.ID, Plan: big, Prices: []string{"price_1"}, Since: noon}))
	w.must(w.MailDue(id, noon))
	w.must(w.StepsDue(id, noon))
	w.must(w.NoteLimit(service.LimitEmail{Organization: id, Month: "2027-02", Kind: service.OverLimit, Limit: 9}, []string{by.ID}, false))
	w.must(w.KeepPaidChange(id, service.PaidChange{Key: "key-" + mark, Kind: service.ChangeKeep, Turn: noon}))
	w.must(w.Watch(id, service.PaidChange{Key: "key-" + mark, Kind: service.ChangeMore, Turn: noon}))
	w.must(w.NotePayment(id, noon, []string{by.ID}))
	w.must(second(w.DB().Exec("INSERT OR REPLACE INTO missing_payments (organization_id, subscription, since, invoice, disputed, confirm, tried, refused_kind, refused_brand, refused_last4) "+
		"VALUES (?, ?, 1, ?, 0, 0, '', '', '', '')", id, "sub_of_"+mark, "in_"+mark)))
	w.must(w.KeepStoppedExtras(id, []string{"prod_of_" + mark}))
	w.must(w.KeepPaidCheck(id, service.PaidCheck{Looked: noon, Differs: "paid Big, has Small", Month: noon.Add(time.Hour)}))
	// A second subscription that is done with. One that isn't outlives the organization
	// (removing_notes_test.go).
	w.must(w.NoteSecond(service.Second{Subscription: "sub_beside_" + mark, Customer: "cus_of_" + mark, Organization: id}))
	w.must(w.SecondPaidBack("sub_beside_"+mark, pay.Money{Amount: 1, Currency: "usd"}))
	w.must(w.SecondTold("sub_beside_" + mark))
	return pair.GrantID
}

// inEveryTable is a main database in which two organizations have a row in every table that says
// whose its rows are: one with a name that nothing else has, and one that nobody deletes. its is
// what the rows of the first one are known by.
func inEveryTable(t *testing.T) (f *filled, name string, its []string) {
	t.Helper()
	f, name = aFilledOne(t), "Zz-Unmistakable"
	f.must(f.RenameOrganization(f.id, name))
	grant := f.fills(f.id, f.ada)
	other := f.organization("Of nobody here", f.account("theirs"))
	f.fills(other, access.User{ID: f.anOwner(other, ""), Username: "theirs@x.example"})
	f.code = f.world.code(f.id, f.omar, f.client) // which was not exchanged
	for whose, id := range map[string]string{"this one": f.id, "another one": other} {
		has := map[string]bool{}
		for _, column := range dbfail.Holding(t, f.DB(), id) {
			table, _, _ := strings.Cut(column, ".")
			has[table] = true
		}
		for _, column := range dbfail.Columns(t, f.DB()) {
			table, field, _ := strings.Cut(column, ".")
			if strings.HasPrefix(field, "organization") && !has[table] {
				t.Errorf("PAY-AC37 the table %s says whose its rows are, and has none of %s: have fills write one, or nobody knows how it ends", table, whose)
			}
		}
	}
	// Nothing is owed any more: a note of money that is outlives it (removing_notes_test.go).
	f.must(f.SecondPaidBack("sub_1", pay.Money{Amount: 1, Currency: "usd"}))
	f.must(f.SecondTold("sub_1"))
	// What an app may do hangs on what was allowed to it, and not on the organization itself.
	return f, name, []string{f.id, name, f.grantID, grant}
}

// TestNothingOfItIsLeft in the main database: every table is searched, also one that is added
// later, for its id and its name, and every row of anybody else is as it was.
func TestNothingOfItIsLeft(t *testing.T) { // PAY-AC37, PAY-R21
	t.Parallel()
	f, name, its := inEveryTable(t)
	others := dbfail.RowsWithout(t, f.DB(), its...)
	f.must(f.DeleteOrganization(f.id, name, f.ada.ID))
	f.must(f.OrganizationGone(f.id))
	if left := dbfail.Left(t, f.DB(), its...); len(left) > 0 {
		t.Errorf("PAY-AC37 its id, its name or its app still stands in %q", left)
	}
	dbfail.SameRows(t, "PAY-AC37 the rows of others", dbfail.RowsWithout(t, f.DB(), its...), others)
	is(t, "PAY-AC37 the last step again", f.OrganizationGone(f.id), nil)

	// Whatever was still at work in it finds nothing, and brings no row back.
	for what, ask := range writing() {
		_ = ask.Ask(f)
		back := dbfail.Left(t, f.DB(), f.id)
		if what == "NoteSecond" { // money that is still owed is noted all the same
			f.must(f.NoSecond("sub_2"))
			back = slices.DeleteFunc(back, func(column string) bool { return column == "second_subscriptions.organization" })
		}
		if len(back) > 0 {
			t.Fatalf("PAY-AC37 %s brought it back in %q", what, back)
		}
	}
	var kept string
	f.must(f.DB().QueryRow("SELECT group_concat(name, ' ') FROM pragma_table_info('deleted_organizations')").Scan(&kept))
	same(t, "PAY-AC37 of one that was deleted there stays", kept, "id deleted_at")
}

// TestTheLastStepIsOfWhatIsDeletedAlone: asked of any other it takes nothing.
func TestTheLastStepIsOfWhatIsDeletedAlone(t *testing.T) { // PAY-AC37
	t.Parallel()
	w, id, who := crew(t)
	kept := dbfail.Keep(t, w.DB())
	for _, of := range []string{id, "no-such-one", ""} {
		_ = w.OrganizationGone(of)
		if changed := kept.Changed(); changed != "" {
			t.Errorf("PAY-AC37 the last step of %q, which nobody deletes, changed\n%s", of, changed)
			kept.Back()
		}
	}
	same(t, "PAY-AC37 in it are", len(strings.Fields(w.people(id))), len(who)-1)
}

// notThere are the answers of the lookups by what somebody has of an organization, once its
// deletion has begun: as for one that never was.
func notThere() map[string]func(f *filled) error {
	refused := func(err error) error {
		if errors.Is(err, service.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("it is %v, want %v", err, service.ErrNotFound)
	}
	none := func(n int, err error) error {
		if n != 0 || err != nil {
			return fmt.Errorf("there are %d, %v; want none", n, err)
		}
		return nil
	}
	hasNot := func(f *filled) func(ids []string, err error) error {
		return func(ids []string, err error) error {
			return none(len(slices.DeleteFunc(ids, func(id string) bool { return id != f.id })), err)
		}
	}
	return map[string]func(f *filled) error{
		"Organization": func(f *filled) error { return refused(second(f.Organization(f.id))) },
		"Organizations": func(f *filled) error {
			all, err := f.Organizations()
			return none(len(slices.DeleteFunc(all, func(o service.Organization) bool { return o.ID != f.id })), err)
		},
		"Role": func(f *filled) error { return refused(second(f.Role(f.id, f.ada.ID))) },
		"MembershipsOf": func(f *filled) error {
			all, err := f.MembershipsOf(f.ada.ID)
			return none(len(all), err)
		},
		// So nothing keeps the account of who deleted it.
		"OnlyOwnerOf": func(f *filled) error {
			all, err := f.OnlyOwnerOf(f.ada.ID)
			return none(len(all), err)
		},
		"LastUsed": func(f *filled) error {
			got, err := f.LastUsed(f.ada.ID)
			if got == f.id || err != nil && !errors.Is(err, service.ErrNotFound) {
				return fmt.Errorf("she is led to %q, %v", got, err)
			}
			return nil
		},
		"LastUsedOpen": func(f *filled) error {
			got, err := f.LastUsedOpen(f.ada.ID)
			if got == f.id || err != nil && !errors.Is(err, service.ErrNotFound) {
				return fmt.Errorf("she is led to %q, %v", got, err)
			}
			return nil
		},
		"OrganizationOfToken": func(f *filled) error { return refused(third(f.OrganizationOfToken(f.token))) },
		"OrganizationAt":      func(f *filled) error { return refused(second(f.OrganizationAt("f1"))) },
		"LookAtInvite":        func(f *filled) error { return refused(second(f.LookAtInvite(f.toShare))) },
		"InvitesTo": func(f *filled) error {
			all, err := f.InvitesTo(f.mia.ID)
			return none(len(all), err)
		},
		"LookAtNoticeEnd":  func(f *filled) error { return refused(second(f.LookAtNoticeEnd(f.endsNotice))) },
		"LookAtNoticeLink": func(f *filled) error { return refused(second(f.LookAtNoticeLink(f.notice))) },
		"FindOrganizations": func(f *filled) error {
			page, _, _, err := f.FindOrganizations("", "")
			return none(len(slices.DeleteFunc(page, func(o service.FoundOrganization) bool { return o.ID != f.id })), err)
		},
		"FindOrganizations, after one": func(f *filled) error { _, _, _, err := f.FindOrganizations("", f.id); return refused(err) },
		"FindOver": func(f *filled) error {
			f.must(f.CopyTally(f.id, f.now.Format("2006-01"), service.Tally{Accepted: 1_000_000}))
			page, _, _, err := f.FindOver("", "")
			return none(len(slices.DeleteFunc(page, func(o service.FoundOrganization) bool { return o.ID != f.id })), err)
		},
		"FindOver, after one": func(f *filled) error { _, _, _, err := f.FindOver("", f.id); return refused(err) },
		"FindByForm":          func(f *filled) error { return refused(second(f.FindByForm("f1"))) },
		"FindAccounts": func(f *filled) error {
			page, _, _, err := f.FindAccounts("", "")
			var in []string
			for _, one := range page {
				in = append(in, one.Organizations...)
			}
			return hasNot(f)(in, err)
		},
		"FindAccounts, after one": func(f *filled) error {
			page, _, _, err := f.FindAccounts("", f.ada.ID)
			var in []string
			for _, one := range page {
				in = append(in, one.Organizations...)
			}
			return hasNot(f)(in, err)
		},
		"Look": func(f *filled) error { return refused(second(f.Look(f.id))) },
		"MayMisuse": func(f *filled) error {
			is, err := f.MayMisuse()
			var named []string
			for _, one := range is.MostHeld {
				named = append(named, one.ID)
			}
			for _, one := range is.Refused {
				named = append(named, one.ID)
			}
			for _, one := range is.ManyForms {
				named = append(named, one.ID)
			}
			return hasNot(f)(named, err)
		},
		"ToLookAt": func(f *filled) error {
			all, err := f.ToLookAt()
			return none(len(slices.DeleteFunc(all, func(l service.Look) bool { return l.Organization != f.id })), err)
		},
		"MailToSend": func(f *filled) error {
			all, err := f.MailToSend()
			return none(len(slices.DeleteFunc(all, func(d service.DueMail) bool { return d.Organization != f.id })), err)
		},
		"StepsToDo": func(f *filled) error {
			all, err := f.StepsToDo()
			return none(len(slices.DeleteFunc(all, func(d service.DueNote) bool { return d.Organization != f.id })), err)
		},
		"LimitsDue": func(f *filled) error {
			all, err := f.LimitsDue(f.id, 9)
			return none(len(all), err)
		},
		// T27 H12: nobody is told of a payment, no card is tried and nothing is changed for it.
		"PaymentsDue": func(f *filled) error {
			all, err := f.PaymentsDue(f.id, 9)
			return none(len(all), err)
		},
		"PaymentsOwed": func(f *filled) error { return hasNot(f)(f.PaymentsOwed(9)) },
		"MissingDue":   func(f *filled) error { return hasNot(f)(f.MissingDue(f.now)) },
		"MissingAll":   func(f *filled) error { return hasNot(f)(f.MissingAll()) },
		"PaidChecks": func(f *filled) error {
			all, err := f.PaidChecks()
			n := 0
			if _, is := all[f.id]; is {
				n = 1
			}
			return none(n, err)
		},
		"ChangesDue": func(f *filled) error { return hasNot(f)(f.ChangesDue(f.now)) },
		"ExportsOf": func(f *filled) error {
			all, err := f.ExportsOf(f.id)
			return none(len(all), err)
		},
		"Exceptions": func(f *filled) error {
			all, err := f.Exceptions()
			return none(len(slices.DeleteFunc(all, func(e service.Exception) bool { return e.Organization != f.id })), err)
		},
		// What somebody would do to it or in it.
		"Suspended":          func(f *filled) error { return refused(second(f.Suspended(f.id))) },
		"RenameOrganization": func(f *filled) error { return refused(f.RenameOrganization(f.id, "Another")) },
		"PutOnPlan":          func(f *filled) error { return refused(f.PutOnPlan(f.id, small)) },
		"Join":               func(f *filled) error { return refused(second(f.Join(f.toShare, f.mia.ID))) },
		"JoinInvited":        func(f *filled) error { return refused(second(f.JoinInvited(f.toMia, f.mia.ID))) },
		"JoinAnew":           func(f *filled) error { return refused(third(f.JoinAnew(f.forNew, "another passphrase", "2027-02"))) },
		"SayNo":              func(f *filled) error { return refused(second(f.SayNo(f.endsNotice))) },
		"NoticeEndKey":       func(f *filled) error { return refused(second(f.NoticeEndKey(f.id, "agreed@x.example"))) },
		"SayYes":             func(f *filled) error { return refused(third(f.SayYes(f.notice))) },
	}
}

// refusing are the writes that somebody could still ask for with what they have: each is an
// error, whichever, and changes nothing.
var refusing = []string{"SetRole", "RemoveMember", "CreateInvite", "TakeBackInvite", "DeclineInvite", "NewNoticeLink", "AddAddress",
	"AskExport", "SetException", "ReplaceException", "SetLimits", "EndToken", "EndApp", "BeginPutBack", "For, a token", "For, a code", "For, an app",
	"KeepCheckout", "KeepPaidChange", "Watch"}

// TestFromTheFirstStepOnNobodyFindsIt, however long the others take: neither a page nor a
// token, an app, a visitor, an invite or a link in an email leads to it.
func TestFromTheFirstStepOnNobodyFindsIt(t *testing.T) { // PAY-AC37, ORG-R6, design E18, E19
	t.Parallel()
	f, name, _ := inEveryTable(t)
	_, app := f.app(f.id, f.omar)
	finds := notThere()
	for what := range reading() {
		lookUp, tested := finds[what]
		if tested == slices.Contains(byItsID, what) {
			t.Errorf("%s: say above what it finds of one that is being deleted, or that whoever asks it has its id already", what)
		}
		if tested && lookUp(f) == nil {
			t.Errorf("%s finds nothing before it is deleted, so this tests nothing", what)
		}
	}
	f.must(f.DeleteOrganization(f.id, name, f.ada.ID))
	kept := dbfail.Keep(t, f.DB())
	for what, lookUp := range finds {
		if err := lookUp(f); err != nil {
			t.Errorf("PAY-AC37 %s: %v", what, err)
		}
		if changed := kept.Changed(); changed != "" {
			t.Errorf("PAY-AC37 %s changed\n%s", what, changed)
			kept.Back()
		}
	}
	writes := writing()
	for _, what := range refusing {
		if err := writes[what].Ask(f); err == nil {
			t.Errorf("PAY-AC37 %s is no error", what)
		}
		if changed := kept.Changed(); changed != "" {
			t.Errorf("PAY-AC37 %s changed\n%s", what, changed)
			kept.Back()
		}
	}
	if _, err := f.RefreshGrant(app.Refresh, f.client); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("PAY-AC37 an app that asks for its next token is told %v", err)
	}
}

// byItsID are the lookups that lead nobody to an organization: whoever asks has its id from one
// that does, or they are about all of them.
var byItsID = []string{"GoneAddresses", "AcceptedTerms", "Waits", "LookAtLink", "EmailsUsed", "Members", "TokensFor", "Invites", "Leavers",
	"AddressesOf", "NoticeAddress", "NoticeAddresses", "Plans", "FirstPlan", "Standing", "OnSale", "NewsToLookAt", "Over", "InForce", "Usage", "Forms",
	"People", "Agreed", "Addresses", "LastRound", "AfterOthers", "MailNote", "StepsNote", "HasFreeOne", "Exports", "BeingDeleted",
	"Warned", "Seconds", "DeletedAt", "Sold", "ServiceLog", "GetUserByUsername", "CheckPassword",
	"FirstMessage", "InForceAndFirst", "Warnings", "NamedInNews", "KeepsCustomer", "Checkout", "FreeOneOwned", "WithEachPlan", "Missing", "PaidChange", "ThenInForce", "Extras", "WarningsFrom", "PlanHas", "StoppedExtras", "ChangeTried", "ChangeAsked", "Turned", "Watched",
	"ToldOfTerms", "AnnouncementsDue", "AnnouncedTo", "PaidNight",
	"HowItIs", "OrganizationThere", "ServiceOwner", // numbers alone, a yes or no, and an account
	"Question", "AccountThere", "LettersOfDeletions"} // a question by its id, an account, and whom to write to

// TestAnotherFreeOneCanBeMadeAtOnce, by whoever made the one that is being deleted, whoever
// deleted it.
func TestAnotherFreeOneCanBeMadeAtOnce(t *testing.T) { // ORG-AC35, PAY-AC37
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("One", ada)
	w.joins(id, ada, omar, service.Owner)
	w.must(w.RemoveMember(id, ada.ID, ada.ID))
	has := func(want bool) {
		t.Helper()
		got, err := w.HasFreeOne(ada.ID)
		w.must(err)
		same(t, "ORG-AC35 she has a free one", got, want)
	}
	has(true)
	is(t, "ORG-AC35 a second free one before", second(w.CreateOrganization("Two", ada.ID)), service.ErrOneOnFirstPlan)
	w.must(w.DeleteOrganization(id, "One", omar.ID))
	has(false)
	two := w.organization("Two", ada)
	has(true)
	is(t, "ORG-AC35 a third one", second(w.CreateOrganization("Three", ada.ID)), service.ErrOneOnFirstPlan)
	w.must(w.OrganizationGone(id))
	has(true)
	// One that paid until now may go back to the first plan as well.
	w.must(w.PutOnPlan(two, big))
	three := w.organization("Three", ada)
	is(t, "ORG-AC35 back to the first plan beside a free one", w.PutOnPlan(two, small), service.ErrOneOnFirstPlan)
	w.must(w.DeleteOrganization(three, "Three", ada.ID))
	is(t, "ORG-AC35 back to the first plan beside one that is being deleted", w.PutOnPlan(two, small), nil)
}

// TestTwoOwnersDeleteItAtOnce, and one of them does.
func TestTwoOwnersDeleteItAtOnce(t *testing.T) { // PAY-AC36
	t.Parallel()
	w, id, who := crew(t)
	by := func(name string) func(m *service.Main) error {
		return func(m *service.Main) error { return m.DeleteOrganization(id, "Boxworks", who[name].ID) }
	}
	oneOf(t, "PAY-AC36 two owners at once", w.atOnce(by("ada"), by("bob")), service.ErrMayNot)
}

// TestWhateverIsDoneAsItIsDeleted is there whole before it or not at all, and nothing of it
// stays: somebody joins, is made an owner, invites, adds a form, makes a token, or takes her role
// from whoever deletes it.
func TestWhateverIsDoneAsItIsDeleted(t *testing.T) { // PAY-AC37, ORG-AC13, design E18
	t.Parallel()
	for what, does := range map[string]func(m *service.Main, id, link string, who map[string]access.User) error{
		"somebody joins": func(m *service.Main, _, link string, who map[string]access.User) error {
			return second(m.Join(link, who["eve"].ID))
		},
		"a member is an owner": func(m *service.Main, id, _ string, who map[string]access.User) error {
			return m.SetRole(id, who["mia"].ID, service.Owner, who["bob"].ID)
		},
		"somebody is invited": func(m *service.Main, id, _ string, who map[string]access.User) error {
			return third(m.CreateInvite(service.Invite{Organization: id, Email: "new@x.example", Role: service.Member, By: who["omar"].ID, Until: noon.Add(time.Hour)}))
		},
		"a form is added": func(m *service.Main, id, _ string, _ map[string]access.User) error {
			return m.AddAddress(id, service.AForm, "f-new")
		},
		"a token is made": func(m *service.Main, id, _ string, who map[string]access.User) error {
			return third(m.For(id).CreateAPIToken(who["omar"].ID, "New", nil, nil, 0))
		},
		"a file is asked for": func(m *service.Main, id, _ string, who map[string]access.User) error {
			return third(m.AskExport(id, who["bob"].ID))
		},
		"it is renamed": func(m *service.Main, id, _ string, _ map[string]access.User) error {
			return m.RenameOrganization(id, "Another")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id, who := crew(t)
			link := w.invites(id, who["ada"], who["eve"].Username, service.Member)
			got := w.atOnce(func(m *service.Main) error { return m.DeleteOrganization(id, "Boxworks", who["ada"].ID) },
				func(m *service.Main) error { return does(m, id, link, who) })
			if got[0] != nil && !(what == "it is renamed" && errors.Is(got[0], service.ErrOtherName)) {
				t.Fatalf("PAY-AC37 it is not deleted: %v", got[0])
			}
			if got[0] != nil {
				return // it has another name than the one that was typed
			}
			is(t, "PAY-AC37 afterwards", second(w.Organization(id)), service.ErrNotFound)
			w.must(w.OrganizationGone(id))
			if left := dbfail.Left(t, w.DB(), id); len(left) > 0 {
				t.Errorf("PAY-AC37 its id still stands in %q", left)
			}
		})
	}
	t.Run("she is no owner any more", func(t *testing.T) {
		t.Parallel()
		w, id, who := crew(t)
		got := w.atOnce(func(m *service.Main) error { return m.DeleteOrganization(id, "Boxworks", who["ada"].ID) },
			func(m *service.Main) error { return m.SetRole(id, who["ada"].ID, service.Member, who["bob"].ID) })
		oneOf(t, "ORG-AC13 deleted as she is made a member", got, service.ErrMayNot)
	})
}

// TestWhatIsWishedBesideAMonthThatIsPutBack: the month before is put back, and beside it is kept what is
// wished from the 1st on. That is the choice, and not what the change itself had noted. Where nothing is
// known of it yet, and for the row of another subscription, what Stripe has counts. The row alone moves
// no plan.
func TestWhatIsWishedBesideAMonthThatIsPutBack(t *testing.T) { // PAY-AC14, PAY-AC36, PAY-R13, PAY-R21, design E9, E28, T31 with T27
	t.Parallel()
	first := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	type row struct{ later, after []pay.Price }
	for wants, noted := range map[string]row{
		"the end, though the change had none":    {later: []pay.Price{}, after: prices("small")},
		"to go on, though the change had an end": {later: nil, after: []pay.Price{}},
		"a smaller one, the change had an end":   {later: prices("small"), after: []pay.Price{}},
	} {
		for of, tc := range map[string]struct {
			subscription string
			from         time.Time
			counts       bool // what is wished, and not what Stripe has
		}{
			"it stands":                       {"sub_1", first, true},
			"it stands, nothing is known yet": {"sub_1", time.Time{}, false},
			"another one stands":              {"sub_old", first, false},
		} {
			for _, ends := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s, %s, it ends at Stripe %v", wants, of, ends), func(t *testing.T) {
					t.Parallel()
					w, id := soldWorld(t)
					by := w.anOwner(id, "")
					s := w.paid("big")
					if ends {
						s.NextAt = first
					}
					w.standsAs(id, s)
					w.must(w.KeepPaidChange(id, service.PaidChange{Key: "zz-back", Kind: service.ChangeBack, Plan: "prod_small", Prices: prices("small"),
						After: noted.after, Held: prices("big"), Turn: s.PaidUntil, Later: noted.later, NextFrom: tc.from, Subscription: tc.subscription}))
					goesOn := !ends
					if tc.counts {
						goesOn = noted.later == nil || len(noted.later) > 0
					}
					stands, err := w.Standing(id)
					w.must(err)
					same(t, "PAY-AC14 it goes on", stands.GoesOn(), goesOn)
					w.now = first.Add(-time.Minute)
					same(t, "PAY-R13 until the 1st it is on", w.onPlan(id), "Big (made up)")
					w.now = first.Add(time.Minute)
					plan := "Big (made up)"
					if ends {
						plan = "Start (made up)"
					}
					same(t, "PAY-R13 from the 1st on it is on", w.onPlan(id), plan)
					w.now = noon
					want := service.ErrPaidFor
					if !goesOn {
						want = nil
					}
					is(t, "PAY-AC36 to delete it", w.DeleteOrganization(id, "One", by), want)
				})
			}
		}
	}
}
