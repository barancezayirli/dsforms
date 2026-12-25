package service_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// The one open way to the payment page of an organization, as it is kept (T22 of phase 3). What
// is expected comes from the design's §2, E5 and E29, and the epic's T22. Everything is made up.

func (w *world) checkout(id string) service.Checkout {
	w.t.Helper()
	c, err := w.Checkout(id)
	w.must(err)
	return c
}

func (w *world) keepsCheckout(id string, c service.Checkout) {
	w.t.Helper()
	w.must(w.KeepCheckout(id, c))
}

// pageFor is a page that somebody has asked for at the world's clock.
func (w *world) pageFor(key string, by string) service.Checkout {
	return service.Checkout{Key: key, By: by, Plan: "prod_small", Extras: []string{"prod_mail"}, Prices: []string{"price_prod_small", "price_prod_mail"}, Since: w.now}
}

func (w *world) isKept(what, id string, want service.Checkout) {
	w.t.Helper()
	got := w.checkout(id)
	for _, one := range []*time.Time{&got.Since, &got.Until, &got.Back, &want.Since, &want.Until, &want.Back} {
		*one = one.UTC()
	}
	if !reflect.DeepEqual(got, want) {
		w.t.Errorf("design E5 %s the way to the payment page is\n%+v\nwant\n%+v", what, got, want)
	}
}

// TestThereIsOneWayToThePaymentPage of an organization, as it was kept last, also after a
// restart, and that of another one is its own.
func TestThereIsOneWayToThePaymentPage(t *testing.T) { // PAY-AC15, design §2, E5
	t.Parallel()
	w, one := soldWorld(t)
	ben := w.account("ben")
	other := w.organization("Two", ben)
	w.isKept("before anybody asks", one, service.Checkout{})

	first := w.pageFor("key-1", ben.ID)
	w.keepsCheckout(one, first)
	w.isKept("before Stripe has answered", one, first)
	first.Page, first.URL, first.Until = "cs_1", "https://pay.example/c/cs_1", w.now.Add(24*time.Hour)
	w.keepsCheckout(one, first)
	w.isKept("once Stripe has answered", one, first)
	w.isKept("of the other organization", other, service.Checkout{})
	first.Back = w.now.Add(time.Minute)
	w.keepsCheckout(one, first)

	theirs := w.pageFor("key-2", ben.ID)
	theirs.Extras, theirs.Prices = nil, []string{"price_prod_small"}
	w.keepsCheckout(other, theirs)
	w.isKept("of the first", one, first)
	w.isKept("without an extra, of the other", other, theirs)

	second := w.pageFor("key-3", ben.ID)
	w.keepsCheckout(one, second)
	w.isKept("after another choice", one, second)

	beside, err := service.Open(w.dir) // as after a restart
	w.must(err)
	defer beside.Close()
	again, err := beside.Checkout(one)
	if err != nil || again.Key != "key-3" || !reflect.DeepEqual(again.Extras, second.Extras) {
		t.Errorf("design E5 after a restart it is %+v, %v; want that of key-3", again, err)
	}
}

// TestAWayThatIsOverTakesNoOtherWithIt: who hears late that the first one is over must not take
// away the one that was opened since.
func TestAWayThatIsOverTakesNoOtherWithIt(t *testing.T) { // PAY-AC15, design E29
	t.Parallel()
	w, one := soldWorld(t)
	ada := w.pageFor("key-2", w.account("ben").ID)
	w.keepsCheckout(one, w.pageFor("key-1", ada.By))
	w.keepsCheckout(one, ada)
	w.must(w.CheckoutOver(one, "key-1"))
	w.isKept("after the first is over", one, ada)
	w.must(w.CheckoutOver(one, "key-2"))
	w.isKept("after both are over", one, service.Checkout{})
	w.must(w.CheckoutOver(one, "key-2"))
}

// TestWhatIsWrittenLaterIsOfItsOwnWay: which page Stripe opened, and that somebody came back, are
// each written alone, for the way that they are of. So nothing that was read before another one
// was kept comes back over it, in either order.
func TestWhatIsWrittenLaterIsOfItsOwnWay(t *testing.T) { // PAY-AC15, design E5, E29, strict review of T22, 5
	t.Parallel()
	w, one := soldWorld(t)
	ben := w.account("ben")
	other := w.organization("Two", ben)
	page := func(n string) pay.Page {
		return pay.Page{ID: "cs_" + n, URL: "https://pay.example/c/cs_" + n, Until: w.now.Add(24 * time.Hour)}
	}
	with := func(c service.Checkout, p pay.Page) service.Checkout {
		c.Page, c.URL, c.Until = p.ID, p.URL, p.Until
		return c
	}
	first, second := w.pageFor("key-1", ben.ID), w.pageFor("key-2", ben.ID)
	second.Plan, second.Extras, second.Prices = "prod_big", nil, []string{"price_prod_big"}
	theirs := w.pageFor("key-1", ben.ID) // the same key, of another organization
	w.keepsCheckout(other, theirs)

	w.keepsCheckout(one, first)
	w.must(w.KeepPage(one, "key-1", page("1")))
	first = with(first, page("1"))
	w.isKept("with the page of the first", one, first)
	came := w.now.Add(time.Minute)
	w.must(w.CameBack(one, "key-1", came))
	first.Back = came
	w.isKept("once somebody came back", one, first)
	w.must(w.CameBack(one, "key-1", came.Add(time.Hour)))
	w.isKept("once another one came back", one, first)
	w.must(w.KeepPage(one, "key-1", page("3")))
	first = with(first, page("3"))
	w.isKept("with another page of the same way", one, first)

	w.keepsCheckout(one, second)
	w.isKept("after another choice, where somebody had come back from the first", one, second)
	w.must(w.CameBack(one, "key-1", came))
	w.must(w.KeepPage(one, "key-1", page("1")))
	w.isKept("after what is told late of the first", one, second)
	w.must(w.CheckoutOver(one, "key-2"))
	w.must(w.CameBack(one, "key-2", came))
	w.must(w.KeepPage(one, "key-2", page("2")))
	w.isKept("after what is told late of one that is over", one, service.Checkout{})
	w.isKept("of the other organization", other, theirs)
	w.must(w.CameBack("never", "key-1", came))
	w.must(w.KeepPage("never", "key-1", page("1")))
}

// TestNobodyPaysForAnOrganizationThatIsNotThere.
func TestNobodyPaysForAnOrganizationThatIsNotThere(t *testing.T) { // PAY-AC11, PAY-R16
	t.Parallel()
	w, one := soldWorld(t)
	if err := w.KeepCheckout("never", w.pageFor("key-1", w.account("ben").ID)); err == nil {
		t.Error("a way to pay is kept for an organization that never was")
	}
	if err := w.KeepCheckout(one, service.Checkout{}); err == nil {
		t.Error("design E5 one without a key is kept, so nobody could ask for the same page again")
	}
	w.isKept("after both were refused", one, service.Checkout{})
}

// TestWhoAskedMayLeave: the account that asked for the page is deleted, and the organization,
// which others own too, goes on.
func TestWhoAskedMayLeave(t *testing.T) { // PAY-R5, design E17
	t.Parallel()
	w, one := soldWorld(t)
	ben := w.account("ben")
	w.keepsCheckout(one, w.pageFor("key-1", ben.ID))
	if _, err := w.DB().Exec("DELETE FROM users WHERE id = ?", ben.ID); err != nil {
		t.Fatalf("design E17 whoever opened a payment page can't be deleted any more: %v", err)
	}
	if got := w.checkout(one); got.Key != "key-1" {
		t.Errorf("design E17 with whoever asked gone the page is %+v, want it to stay", got)
	}
}
