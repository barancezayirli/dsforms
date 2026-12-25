package service_test

import (
	"reflect"
	"testing"
	"time"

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
