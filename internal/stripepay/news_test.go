package stripepay_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// News from Stripe (PAY-AC31, design §3, E21 and E23). It is signed as Stripe documents it
// (https://docs.stripe.com/webhooks#verify-manually).

// TestTheProofOfTheTestsIsStripes: Stripe's own library makes the same one.
func TestTheProofOfTheTestsIsStripes(t *testing.T) { // PAY-AC31
	t.Parallel()
	body, at := []byte(`{"id":"evt_1","name":"Zoë 日本"}`), day(time.March, 3, 3, 3)
	theirs := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: stripetest.Secret, Timestamp: at})
	if ours := stripetest.Proof(body, stripetest.Secret, at); ours != theirs.Header {
		t.Errorf("ours is %q, theirs %q", ours, theirs.Header)
	}
}

func (s *shop) hears(body []byte, proof string) (pay.News, error) {
	return s.client.News(strings.NewReader(string(body)), proof)
}

// changed is news with something in it set to another value, or taken out where that is nil.
func changed(t *testing.T, body []byte, set map[string]any) []byte {
	t.Helper()
	var e map[string]any
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatal(err)
	}
	for where, value := range set {
		at := e
		names := strings.Split(where, ".")
		for _, name := range names[:len(names)-1] {
			at = at[name].(map[string]any)
		}
		if last := names[len(names)-1]; value == nil {
			delete(at, last)
		} else {
			at[last] = value
		}
	}
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNewsWithItsProofIsTakenAndNoOther(t *testing.T) { // PAY-AC31, PAY-R15
	t.Parallel()
	s := opened(t)
	s.Does("POST", "customers", "email", "zoe@example.com", "name", "Zoë Łukasz 日本語 مرحبا 👋", "metadata[organization]", "org-1")
	news := s.News()
	one := news[len(news)-1]
	const other = "whsec_" + "another_made_up_one_9876543210"
	ours, theirs := stripetest.Proof(one.Body, stripetest.Secret, s.Now()), stripetest.Proof(one.Body, other, s.Now())
	_, ownSum, _ := strings.Cut(ours, ",")
	_, theirSum, _ := strings.Cut(theirs, ",")
	stamp, _, _ := strings.Cut(ours, ",")
	oneByte := slices.Clone(one.Body)
	oneByte[strings.Index(string(oneByte), "org-1")+4] = '2'

	for _, c := range []struct {
		name  string
		body  []byte
		proof string
		taken bool
	}{
		{"with foreign letters", one.Body, ours, true},
		{"two proofs, the second is ours", one.Body, stamp + "," + theirSum + "," + ownSum, true},
		{"two proofs, the first is ours", one.Body, ours + "," + theirSum, true},
		{"with a proof of an older kind beside it", one.Body, ours + ",v0=00ff", true},
		{"a second under five minutes old", one.Body, stripetest.Proof(one.Body, stripetest.Secret, s.Now().Add(-5*time.Minute+time.Second)), true},
		{"a second over five minutes old", one.Body, stripetest.Proof(one.Body, stripetest.Secret, s.Now().Add(-5*time.Minute-time.Second)), false},
		{"an old one with a new time written on it", one.Body, stamp + strings.TrimPrefix(stripetest.Proof(one.Body, stripetest.Secret, s.Now().Add(-time.Hour)), fmt.Sprintf("t=%d", s.Now().Add(-time.Hour).Unix())), false},
		{"no proof", one.Body, "", false},
		{"no sum", one.Body, stamp, false},
		{"no time", one.Body, ownSum, false},
		{"only a proof of an older kind", one.Body, stamp + "," + strings.Replace(ownSum, "v1=", "v0=", 1), false},
		{"half of a sum", one.Body, ours[:len(ours)-2], false},
		{"what is no proof", one.Body, "t=,v1=,,=;\x00", false},
		{"one byte changed", oneByte, ours, false},
		{"one byte more", append(slices.Clone(one.Body), '\n'), ours, false},
		{"the proof of another secret", one.Body, theirs, false},
		{"nothing, with a proof", nil, stripetest.Proof(nil, stripetest.Secret, s.Now()), false},
		{"nothing, without", nil, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := s.hears(c.body, c.proof)
			if c.taken && (err != nil || got.ID != one.ID || got.Kind != one.Kind || got.Organization != "org-1" || !got.At.Equal(s.Now())) {
				t.Errorf("it is %+v, %v, want %s", got, err, one.ID)
			}
			if !c.taken && (err == nil || got != pay.News{}) {
				t.Errorf("it is %+v, %v, want it refused", got, err)
			}
			if !c.taken && len(c.body) > 0 && !errors.Is(err, pay.ErrNotProven) {
				t.Errorf("it is refused with %v, want that it isn't proven", err)
			}
		})
	}
}

// counts is how much was read.
type counts struct {
	from io.Reader
	read int
}

func (c *counts) Read(p []byte) (int, error) {
	n, err := c.from.Read(p)
	c.read += n
	return n, err
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for n := range p {
		p[n] = ' '
	}
	return len(p), nil
}

func TestNewsIsReadUpToOneMegabyte(t *testing.T) { // PAY-AC31, design §3
	t.Parallel()
	const most = 1 << 20
	if stripepay.MostNews != most {
		t.Errorf("it may have %d bytes, want %d", stripepay.MostNews, most)
	}
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	news := s.News()
	one := news[len(news)-1]
	for _, c := range []struct {
		name  string
		size  int
		taken bool
	}{{"exactly 1 MB", most, true}, {"a byte more", most + 1, false}, {"ten times that", 10 * most, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			body := append(slices.Clone(one.Body), strings.Repeat(" ", c.size-len(one.Body))...)
			from := &counts{from: strings.NewReader(string(body))}
			got, err := s.client.News(from, stripetest.Proof(body, stripetest.Secret, s.Now()))
			if c.taken && (err != nil || got.ID != one.ID) {
				t.Errorf("it is %+v, %v, want %s", got, err, one.ID)
			}
			if !c.taken && (!errors.Is(err, pay.ErrTooLong) || got != pay.News{}) {
				t.Errorf("it is %+v, %v, want that it is too long", got, err)
			}
			if from.read > most+1 { // the one byte says that there is more
				t.Errorf("%d bytes were read, want %d at most", from.read, most+1)
			}
		})
	}
	from := &counts{from: io.LimitReader(endless{}, 8*most)} // it does end, for whoever reads on
	if _, err := s.client.News(from, "t=1,v1=00"); err == nil || from.read > most+1 {
		t.Errorf("of eight times that %d bytes were read, %v", from.read, err)
	}
	// Whoever sends it goes away in the middle.
	if got, err := s.client.News(io.MultiReader(strings.NewReader(string(one.Body)), broken{}), stripetest.Proof(one.Body, stripetest.Secret, s.Now())); err == nil || got != (pay.News{}) {
		t.Errorf("of what was cut off it is %+v, %v", got, err)
	}
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errCut }

// TestNewsSaysWhomToLookAt, and what isn't ours is known as that, without an error.
func TestNewsSaysWhomToLookAt(t *testing.T) { // PAY-AC31, design E1 and E23
	t.Parallel()
	s := opened(t)
	s.bought(stripetest.Disputed, s.small)
	s.picks(stripetest.Good)
	s.Advance(day(time.February, 1, 12, 0))
	paid := s.all("invoice_payments")[0]["payment"].(map[string]any)["payment_intent"].(string)
	s.Does("POST", "refunds", "payment_intent", paid)
	s.Does("DELETE", "subscriptions/"+s.subscription)
	s.Does("POST", "products/"+s.Does("GET", "prices/"+s.small)["product"].(string), "name", "Small, still made up")

	const org, customer, subscription, payment = 1, 2, 4, 8
	want := map[string]struct{ about, names int }{
		"product.created": {int(pay.TheProducts), 0}, "product.updated": {int(pay.TheProducts), 0}, "price.created": {int(pay.TheProducts), 0},
		"customer.created": {int(pay.ACustomer), org | customer}, "customer.updated": {int(pay.ACustomer), org | customer},
		"customer.subscription.created": {int(pay.ACustomer), org | customer | subscription}, "customer.subscription.updated": {int(pay.ACustomer), org | customer | subscription}, "customer.subscription.deleted": {int(pay.ACustomer), org | customer | subscription},
		"checkout.session.completed": {int(pay.ACustomer), org | customer | subscription},
		"invoice.created":            {int(pay.ACustomer), org | customer | subscription}, "invoice.paid": {int(pay.ACustomer), org | customer | subscription},
		"payment_intent.succeeded": {int(pay.ACustomer), customer | payment}, "charge.refunded": {int(pay.ACustomer), customer | payment},
		"charge.dispute.created":  {int(pay.ACustomer), payment},
		"payment_method.attached": {int(pay.Nothing), 0}, // customer.updated comes beside it
	}
	seen := map[string]bool{}
	for _, one := range s.News() {
		w, known := want[one.Kind]
		if !known {
			t.Errorf("there is %s, and nothing is said about it here", one.Kind)
			continue
		}
		seen[one.Kind] = true
		got, err := s.hears(one.Body, stripetest.Proof(one.Body, stripetest.Secret, s.Now()))
		if err != nil || got.ID != one.ID || got.Kind != one.Kind || int(got.About) != w.about {
			t.Errorf("%s is %+v, %v, want about %d", one.Kind, got, err, w.about)
		}
		for _, name := range []struct {
			bit       int
			is, right string
		}{{org, got.Organization, "org-1"}, {customer, got.Customer, s.customer}, {subscription, got.Subscription, s.subscription}} {
			if w.names&name.bit != 0 && name.is != name.right || w.names&name.bit == 0 && name.is != "" {
				t.Errorf("%s names %+v, want %q where it says so", one.Kind, got, name.right)
			}
		}
		if (got.Payment != "") != (w.names&payment != 0) {
			t.Errorf("%s names the payment %q", one.Kind, got.Payment)
		}
		if one.Kind == "charge.dispute.created" {
			if who, err := s.client.Payer(t.Context(), got.Payment); err != nil || who != s.customer {
				t.Errorf("the payment of a dispute is of %q, %v, want %q", who, err, s.customer)
			}
		}
	}
	for kind := range want {
		if !seen[kind] {
			t.Errorf("there was no %s", kind)
		}
	}

	// An address made with our own version names the subscription elsewhere.
	i := slices.IndexFunc(s.News(), func(one stripetest.News) bool { return one.Kind == "invoice.paid" })
	body := changed(t, s.News()[i].Body, map[string]any{"api_version": "2026-12-16.endive", "data.object.subscription": nil, "data.object.subscription_details": nil})
	if got, err := s.hears(body, stripetest.Proof(body, stripetest.Secret, s.Now())); err != nil || got.Organization != "org-1" || got.Subscription != s.subscription || got.Customer != s.customer {
		t.Errorf("in our own version it is %+v, %v", got, err)
	}
}

// TestAProductThatIsNoLongerOursIsNews: with its setting it leaves what is sold, and Stripe says
// only beside the product what it had before (stripetest/testdata/events.json).
func TestAProductThatIsNoLongerOursIsNews(t *testing.T) { // PAY-AC31, design §2, review M6
	t.Parallel()
	s := opened(t)
	product := s.Does("GET", "prices/"+s.small)["product"].(string)
	theirs, _ := s.Sells("Something else on this account", 900, map[string]string{"color": "blue"})
	for _, one := range []struct {
		name, product string
		form          []string
		want          pay.About
	}{
		{"it lost its setting", product, []string{"metadata[formward]", ""}, pay.TheProducts},
		{"it got it back", product, []string{"metadata[formward]", "plan"}, pay.TheProducts},
		{"another product lost a setting of its own", theirs, []string{"metadata[color]", ""}, pay.Nothing},
		{"another product got a new name", theirs, []string{"name", "Still something else"}, pay.Nothing},
		{"another product became ours", theirs, []string{"metadata[formward]", "extra"}, pay.TheProducts},
	} {
		s.Does("POST", "products/"+one.product, one.form...)
		news := s.News()
		body := news[len(news)-1].Body
		if got, err := s.hears(body, stripetest.Proof(body, stripetest.Secret, s.Now())); err != nil || got.Kind != "product.updated" || got.About != one.want {
			t.Errorf("%s: it is %+v, %v, want about %d", one.name, got, err, one.want)
		}
	}
	news := s.News()
	for _, odd := range []any{nil, "metadata", map[string]any{"metadata": "formward"}, map[string]any{"metadata": []string{"formward"}}} {
		body := changed(t, news[len(news)-1].Body, map[string]any{"data.object.metadata": map[string]any{}, "data.previous_attributes": odd})
		if got, err := s.hears(body, stripetest.Proof(body, stripetest.Secret, s.Now())); err != nil || got.About != pay.Nothing {
			t.Errorf("with %v before it is %+v, %v, want nothing of ours", odd, got, err)
		}
	}
}

func TestNewsThatIsNotOursChangesNothing(t *testing.T) { // PAY-AC31, design E23
	t.Parallel()
	s := opened(t)
	before := len(s.News())
	product, _ := s.Sells("Something else on this account", 900, nil)
	other := s.News()[before].Body // of the product
	if !strings.Contains(string(other), product) {
		t.Fatal("this is no news of that product")
	}
	before = len(s.News())
	s.Bought("", stripetest.Good, s.small)
	theirs := s.News()[before:]
	for n := range theirs { // nothing of ours is on it
		if theirs[n].Kind == "payment_intent.succeeded" || theirs[n].Kind == "price.created" {
			continue // it names a customer alone: whether that is ours is known by who has it
		}
		body := []byte(strings.ReplaceAll(string(theirs[n].Body), `"organization": ""`, `"note": "theirs"`))
		if got, err := s.hears(body, stripetest.Proof(body, stripetest.Secret, s.Now())); err != nil || got.About != pay.Nothing || got.ID != theirs[n].ID {
			t.Errorf("%s of another product is %+v, %v, want it known as not ours", theirs[n].Kind, got, err)
		}
	}
	for name, body := range map[string][]byte{
		"another product":            other,
		"a kind that we don't know":  changed(t, other, map[string]any{"type": "terminal.reader.action_failed"}),
		"an object we don't know":    changed(t, other, map[string]any{"type": "tax.settings.updated", "data.object": map[string]any{"object": "tax.settings", "customer": 7, "metadata": "none"}}),
		"a known kind, odd inside":   changed(t, other, map[string]any{"type": "customer.subscription.updated", "data.object": map[string]any{"object": "subscription", "id": 7, "customer": []string{"x"}, "metadata": nil}}),
		"a customer that is no text": changed(t, other, map[string]any{"type": "charge.refunded", "data.object": map[string]any{"object": "charge", "customer": nil}}),
	} {
		if got, err := s.hears(body, stripetest.Proof(body, stripetest.Secret, s.Now())); err != nil || got.About != pay.Nothing || got.ID == "" {
			t.Errorf("%s is %+v, %v, want it known as not ours", name, got, err)
		}
	}
	for _, body := range []string{"null", "[]", "{}", "7", `{"id":"evt_1"`, `{"id":["evt_1"]}`, "\xff\xfe"} { // proven, and no news
		if got, err := s.hears([]byte(body), stripetest.Proof([]byte(body), stripetest.Secret, s.Now())); err == nil || got != (pay.News{}) {
			t.Errorf("%q is %+v, %v, want it refused", body, got, err)
		}
	}
}

func TestNewsOfTheOtherModeIsRefused(t *testing.T) { // PAY-AC31, design E21
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	said := ownprocess.LogOf(t)
	s := opened(t)
	s.bought(stripetest.Good, s.small)
	news := s.News()[len(s.News())-1].Body
	live := changed(t, news, map[string]any{"livemode": true})
	unsaid := changed(t, news, map[string]any{"livemode": nil})
	for _, one := range []struct {
		key, name string
		body      []byte
		taken     bool
	}{
		{"sk_" + "test_made_up_1", "test news, test key", news, true},
		{"rk_" + "live_made_up_1", "live news, live key", live, true},
		{"sk_" + "live_made_up_1", "test news, live key", news, false},
		{"rk_" + "live_made_up_1", "test news, a live key with fewer rights", news, false},
		{"sk_" + "test_made_up_1", "live news, test key", live, false},
		{"rk_" + "test_made_up_1", "live news, a test key with fewer rights", live, false},
		{"sk_" + "live_made_up_1", "news that doesn't say, live key", unsaid, false},
	} {
		said.Reset()
		c := asking(t, stripepay.Options{Key: one.key, Secret: stripetest.Secret, URL: given, Direct: s.between, Now: s.Now})
		got, err := c.News(strings.NewReader(string(one.body)), stripetest.Proof(one.body, stripetest.Secret, s.Now()))
		if one.taken {
			if err != nil || got.ID == "" || said.String() != "" {
				t.Errorf("%s: it is %+v, %v, and the log says %q", one.name, got, err, said)
			}
			continue
		}
		if !errors.Is(err, pay.ErrOtherMode) || got != (pay.News{}) {
			t.Errorf("%s: it is %+v, %v, want it refused for its mode", one.name, got, err)
		}
		if log := said.String(); !strings.Contains(log, "test") || !strings.Contains(log, "live") || strings.Count(log, "\n") != 1 {
			t.Errorf("%s: the log says %q, want one line that names which is which", one.name, log)
		}
	}
	// Whoever proves nothing learns nothing, and fills no log.
	said.Reset()
	if _, err := s.client.News(strings.NewReader(string(live)), "t=1,v1=00"); !errors.Is(err, pay.ErrNotProven) || strings.Contains(said.String(), "live") {
		t.Errorf("without a proof it is %v, and the log says %q", err, said)
	}
}

// TestNoKeyIsInALogOrAnError: neither, nor a part of one, whatever goes wrong. Stripe's own
// message about a wrong key shows the end of it, and its library writes a log of its own.
func TestNoKeyIsInALogOrAnError(t *testing.T) { // PAY-R15, design §5
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	const key, secret = "sk_" + "test_" + "Qz7vWx9kLm3NpR5tQz7v", "whsec_" + "Hj2dGb8yUc4sTe6fHj2d"
	said := ownprocess.LogOf(t)
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	before := os.Stderr
	os.Stderr = file
	t.Cleanup(func() { os.Stderr = before })

	safe := func(what string, texts ...string) {
		t.Helper()
		for _, text := range texts {
			for _, own := range []string{"Qz7vWx9kLm3NpR5tQz7v", "Hj2dGb8yUc4sTe6fHj2d"} {
				for n := range len(own) - 3 {
					if strings.Contains(text, own[n:n+4]) {
						t.Errorf("%s: a part of a key is in %q", what, text)
						return
					}
				}
			}
			if strings.Contains(text, "sk_test") || strings.Contains(text, "whsec") {
				t.Errorf("%s: it begins to say a key in %q", what, text)
			}
		}
	}
	leaks := []trouble{{"the message of Stripe about a wrong key", false, func(r *http.Request, on http.RoundTripper) (*http.Response, error) { return on.RoundTrip(r) }}}
	leaks = append(append(leaks, troubles...),
		trouble{"an error that says the request", false, func(r *http.Request, _ http.RoundTripper) (*http.Response, error) {
			return nil, fmt.Errorf("%s %s with %v", r.Method, r.URL, r.Header)
		}},
		trouble{"an error that says the key back", false, says(400, "application/json", refusal("invalid_request_error", key))},
		trouble{"an error that says a part of the key back", false, says(400, "application/json", `{"error":{"type":"invalid_request_error","code":"`+key[:10]+`","param":"`+key[8:16]+`[0]","message":"No."}}`)},
		trouble{"an error that says a part of the secret back", false, says(400, "application/json", `{"error":{"type":"invalid_request_error","code":"`+secret[6:14]+`","param":"`+secret+`","message":"No."}}`)},
		trouble{"a page that says the key back", false, says(502, "text/html", "<p>"+key+" "+secret)},
	)
	for _, one := range everyCall() {
		for _, bad := range leaks {
			synctest.Test(t, func(t *testing.T) { // the library waits between its tries
				s := opened(t)
				one.begin(t, s)
				s.client = asking(t, stripepay.Options{Key: key, Secret: secret, URL: given, Direct: s.between, Now: s.Now})
				s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
					if r.Header.Get("Authorization") != "Bearer "+key {
						t.Errorf("%s is asked with another key", one.name)
					}
					a, err := bad.do(r, s.between.to)
					return a, err, true
				})
				_, err := one.do(t.Context(), s)
				if came := len(s.between.requests()); came == 0 || err == nil && !bad.maybe {
					t.Errorf("%s, %s: %d requests came, and it ends with %v", one.name, bad.name, came, err)
				}
				safe(one.name+", "+bad.name, fmt.Sprintf("%v %+v %#v", err, err, err), said.String())
				said.Reset()
			})
		}
	}
	c := asking(t, stripepay.Options{Key: key, Secret: secret, URL: given, Now: time.Now})
	for _, proof := range []string{"", "t=1,v1=00", secret, stripetest.Proof([]byte("{}"), secret, time.Now())} {
		_, err := c.News(strings.NewReader("{}"), proof)
		safe("news", fmt.Sprintf("%v %+v", err, err), said.String())
	}
	for _, o := range []stripepay.Options{{Key: key, URL: given}, {Secret: secret, URL: given}, {Key: key, Secret: secret}} {
		_, err := stripepay.New(o)
		safe("a client that can't be", fmt.Sprint(err))
	}
	wrote, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	safe("what the library writes", string(wrote))
	if len(wrote) > 0 {
		t.Errorf("the library writes by itself, beside our log: %q", wrote[:min(len(wrote), 300)])
	}
}
