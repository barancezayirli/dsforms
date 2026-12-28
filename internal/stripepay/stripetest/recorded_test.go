package stripetest

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// What the real Stripe answered is in testdata, one step a line: a request with its answer, or
// something that happened there ("do"). Every step is done once more with the Stripe of the
// tests, and each field has to be the same (PAY-R16, design §5).

type step struct {
	Note, Method, Path, Key string
	Form                    [][2]string
	Status                  int
	Again                   bool
	Answer                  map[string]any

	Do               string
	At, To           int64
	Session, Invoice string
	Customer         string
	Card             Card
}

func recorded(t *testing.T, name string) (all []step) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &all); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if len(all) == 0 {
		t.Fatalf("%s is empty", name)
	}
	return all
}

// itsOwn are fields that each Stripe makes up by itself: they are there in both, of the same kind.
var itsOwn = strings.Fields("url hosted_invoice_url invoice_pdf number message name description due_by next_payment_attempt")

// byTheClockOfTheWall are times that the real one takes from the real day, not from the one of the test.
var byTheClockOfTheWall = map[string]string{"checkout.session": "created expires_at", "charge": "created"}

var anID = regexp.MustCompile(`\b[a-z]+(?:_[a-z]+)*_1MadeUp\d+\b`)

// replay does what was recorded, and pairs the ids of both.
type replay struct {
	*Stripe
	t   *testing.T
	ids map[string]string
}

func newReplay(t *testing.T) *replay {
	r := &replay{Stripe: New(t), t: t, ids: map[string]string{}}
	return r
}

func (r *replay) ours(text string) string {
	return anID.ReplaceAllStringFunc(text, func(id string) string {
		if own, ok := r.ids[id]; ok {
			return own
		}
		r.t.Fatalf("%s was not seen before", id)
		return ""
	})
}

// sells makes what was on sale when all else was recorded.
func (r *replay) sells() {
	made := recorded(r.t, "catalogue")
	for n := 0; n+1 < len(made) && made[n+1].Path == "prices"; n += 2 {
		p, q := made[n].Answer, made[n+1].Answer
		settings := map[string]string{}
		for k, v := range p["metadata"].(map[string]any) {
			settings[k] = v.(string)
		}
		product, price := r.Sells(p["name"].(string), int(q["unit_amount"].(float64)), settings)
		r.ids[p["id"].(string)], r.ids[q["id"].(string)] = product, price
	}
	if len(r.ids) != 6 {
		r.t.Fatalf("%d ids of what is sold, want 6", len(r.ids))
	}
}

// asks sends a request as whoever recorded it did.
func (r *replay) asks(method, path, key string, form url.Values) (*http.Response, map[string]any) {
	r.t.Helper()
	to, body := "https://stripe.invalid/v1/"+path, ""
	if method == http.MethodPost {
		body = form.Encode()
	} else {
		to += "?" + form.Encode()
	}
	q, err := http.NewRequest(method, to, strings.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	q.Header.Set("Authorization", "Bearer "+Key)
	q.Header.Set("Stripe-Version", "2026-12-16.endive")
	if key != "" {
		q.Header.Set("Idempotency-Key", key)
	}
	got, err := r.Transport().RoundTrip(q)
	if err != nil {
		r.t.Fatal(err)
	}
	all, err := io.ReadAll(got.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(all, &out); err != nil {
		r.t.Fatal(err)
	}
	return got, out
}

func (r *replay) does(one step) {
	r.t.Helper()
	unix := func(at int64) time.Time { return time.Unix(at, 0).UTC() }
	switch one.Do {
	case "starts":
		r.Advance(unix(one.At))
	case "advance":
		r.Advance(unix(one.To))
	case "pays":
		if err := r.Pays(r.ours(one.Session+one.Invoice), one.Card); err != nil {
			r.t.Fatal(err)
		}
	case "confirms":
		if err := r.Pays(r.ours(one.Invoice), ""); err != nil {
			r.t.Fatal(err)
		}
	case "picks":
		by := r.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")
		page := r.Does("POST", "billing_portal/sessions", "customer", r.ours(one.Customer), "configuration", by["id"].(string))
		r.Picks(page["url"].(string), one.Card)
	case "":
		form := url.Values{}
		for _, pair := range one.Form {
			form.Add(pair[0], r.ours(pair[1]))
		}
		got, answer := r.asks(one.Method, r.ours(one.Path), one.Key, form)
		what := fmt.Sprintf("%s: %s %s", one.Note, one.Method, one.Path)
		if got.StatusCode != one.Status || got.Header.Get("Idempotent-Replayed") == "true" != one.Again {
			r.t.Errorf("%s is answered %d, again %v, want %d and %v: %v", what, got.StatusCode, !one.Again, one.Status, one.Again, answer)
			return
		}
		r.same(what, "", one.Answer, answer)
	default:
		r.t.Fatalf("there is no %q", one.Do)
	}
}

// leftOut says that a field of a recorded object was left out when it was cleaned, and is there
// all the same: when a dispute began and what it took, and when something was paid back
// (https://docs.stripe.com/api/disputes/object, https://docs.stripe.com/api/refunds/object).
func leftOut(of map[string]any, field string) bool {
	return (of["object"] == "dispute" || of["object"] == "refund") && field == "created" || of["object"] == "dispute" && field == "balance_transactions" ||
		of["object"] == "charge" && field == "payment_method" || // which each has: tried on 2026-12-25, after these were pared
		of["object"] == "product" && field == "tax_code" // the same: tried on 2026-12-28
}

// same fails for each field that isn't as the real one had it.
func (r *replay) same(what, at string, want, got any) {
	r.t.Helper()
	name := at[strings.LastIndex(at, ".")+1:]
	if w, ok := want.(string); ok && anID.FindString(w) == w && w != "" {
		g, ok := got.(string)
		if own := r.ids[w]; own == "" && ok && !slices.Contains(slices.Collect(maps.Values(r.ids)), g) {
			r.ids[w] = g
		}
		if r.ids[w] != got {
			r.t.Errorf("%s: %s is %v, want %s, which is %s here", what, at, got, w, r.ids[w])
		}
		return
	}
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			r.t.Errorf("%s: %s is %v, want %v", what, at, got, want)
			return
		}
		names := slices.Sorted(maps.Keys(w))
		if id := slices.Index(names, "id"); id > 0 { // first, so that the others know it
			names = slices.Insert(slices.Delete(names, id, id+1), 0, "id")
		}
		for _, k := range names {
			if have, ok := g[k]; ok {
				of, _ := w["object"].(string)
				if !slices.Contains(strings.Fields(byTheClockOfTheWall[of]), k) {
					r.same(what, at+"."+k, w[k], have)
				}
			} else if k != "param" {
				r.t.Errorf("%s: there is no %s.%s, want %v", what, at, k, w[k])
			}
		}
		for k := range g {
			if _, ok := w[k]; !ok && !leftOut(w, k) {
				r.t.Errorf("%s: there is a %s.%s, and Stripe had none", what, at, k)
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			r.t.Errorf("%s: %s has %d, want %d", what, at, len(g), len(w))
			return
		}
		for n := range w {
			r.same(what, fmt.Sprintf("%s[%d]", at, n), w[n], g[n])
		}
	default:
		if slices.Contains(itsOwn, name) {
			if fmt.Sprintf("%T", got) != fmt.Sprintf("%T", want) {
				r.t.Errorf("%s: %s is %v, want something like %v", what, at, got, want)
			}
		} else if got != want {
			r.t.Errorf("%s: %s is %v, want %v", what, at, got, want)
		}
	}
}

// scenes are the recordings that begin with a customer of their own.
var scenes = []string{"month", "over", "small", "dispute", "bank", "refused", "days", "hour", "draft", "wait", "many", "mark", "markbank", "same"}

func (r *replay) all(name string) *replay {
	r.t.Helper()
	r.sells()
	for _, one := range recorded(r.t, name) {
		r.does(one)
	}
	return r
}

func TestItAnswersWhatStripeAnswered(t *testing.T) { // PAY-R16, PAY-AC13, design §5
	t.Parallel()
	for _, name := range scenes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			newReplay(t).all(name)
		})
	}
	t.Run("what is on sale, page by page", func(t *testing.T) {
		t.Parallel()
		r := newReplay(t)
		for _, one := range recorded(t, "catalogue") {
			r.does(one)
		}
	})
	t.Run("prices that are no fixed whole sum a month", func(t *testing.T) { // review M5
		t.Parallel()
		r := newReplay(t)
		for _, one := range recorded(t, "prices") {
			r.does(one)
		}
	})
	t.Run("a month that waits for the bank, and we try", func(t *testing.T) {
		t.Parallel()
		r := newReplay(t).all("bank")
		for _, one := range recorded(t, "asks") {
			r.does(one)
		}
	})
	t.Run("a refusal is kept for its key, and a price that never was", func(t *testing.T) {
		t.Parallel()
		r := newReplay(t).all("bank")
		done := 0
		for _, one := range recorded(t, "keys") {
			switch one.Note {
			case "refused with a key", "the same key again", "for a price that never was":
				r.does(one)
				done++
			}
		}
		if done != 3 {
			t.Errorf("%d of the 3 steps are recorded", done)
		}
	})
}

func TestItsCardsAreRefusedAsStripeRefusesThem(t *testing.T) { // review I3, design §5
	t.Parallel()
	cards := map[string]Card{"chargeDeclined": Refused, "chargeDeclinedInsufficientFunds": Poor, "chargeDeclinedExpiredCard": Expired, "chargeDeclinedProcessingError": Broken, "chargeDeclinedIncorrectCvc": WrongCVC}
	steps := recorded(t, "cards")
	if len(steps) != len(cards) {
		t.Errorf("%d cards are recorded, want %d", len(steps), len(cards))
	}
	for _, one := range steps {
		s := New(t)
		_, plan := s.Sells("Harbour", 1000, nil)
		_, bigger := s.Sells("Tower", 3000, nil)
		customer, sub := s.Bought("org-a", Good, plan)
		setting := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
		s.Picks(s.Does("POST", "billing_portal/sessions", "customer", customer, "configuration", setting)["url"].(string), cards[one.Note])
		row := s.Does("GET", "subscriptions/"+sub)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)
		status, body, err := try(t.Context(), s, "POST", "/v1/subscriptions/"+sub, "", "items[0][id]", row["id"].(string), "items[0][price]", bigger, "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
		var got struct{ Error map[string]any }
		if err != nil || json.Unmarshal([]byte(body), &got) != nil {
			t.Fatal(err, body)
		}
		want := one.Answer["error"].(map[string]any)
		if status != one.Status || got.Error["type"] != want["type"] || got.Error["code"] != want["code"] || got.Error["decline_code"] != want["decline_code"] {
			t.Errorf("%s: %d %v, want %d %v", one.Note, status, got.Error, one.Status, want)
		}
	}
}

func TestMoneyThatComesBackSlowlyIsCountedAtOnce(t *testing.T) { // review M4, as recorded in refunds.json
	t.Parallel()
	seen := 0
	for _, one := range recorded(t, "refunds") {
		if one.Note != "pendingRefund, paid back" {
			continue
		}
		seen++
		s := New(t)
		_, plan := s.Sells("Harbour", 1000, nil)
		customer, _ := s.Bought("org-a", Slow, plan)
		first := func() map[string]any {
			return s.Does("GET", "charges", "customer", customer)["data"].([]any)[0].(map[string]any)
		}
		paid := first()
		if got := s.Does("POST", "refunds", "payment_intent", paid["payment_intent"].(string)); got["status"] != one.Answer["status"] || got["amount"] != paid["amount"] {
			t.Errorf("it is paid back with %v, want %v of %v", got, one.Answer["status"], paid["amount"])
		}
		if got := first(); got["refunded"] != true || got["amount_refunded"] != paid["amount"] {
			t.Errorf("the charge says %v", got)
		}
	}
	if seen != 1 {
		t.Errorf("%d such steps are recorded, want 1", seen)
	}
}

func TestTheNewsOfAProductSaysWhichSettingItHadBefore(t *testing.T) { // review M6, as recorded in events.json
	t.Parallel()
	seen := 0
	for _, one := range recorded(t, "events") {
		for _, e := range one.Answer["data"].([]any) {
			about := e.(map[string]any)["data"].(map[string]any)
			before, ok := about["previous_attributes"].(map[string]any)
			if !ok {
				continue
			}
			seen++
			was, is := before["metadata"].(map[string]any), about["object"].(map[string]any)["metadata"].(map[string]any)
			s := New(t)
			had := map[string]string{"forms": "5"}
			if word, ok := was["formward"].(string); ok {
				had["formward"] = word
			}
			product, _ := s.Sells("Harbour", 1000, had)
			now, _ := is["formward"].(string)
			s.Does("POST", "products/"+product, "metadata[formward]", now)
			var got struct {
				Data struct {
					Object   struct{ Metadata map[string]any }
					Previous map[string]any `json:"previous_attributes"`
				}
			}
			news := s.News()
			if err := json.Unmarshal(news[len(news)-1].Body, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Data.Previous, before) || got.Data.Object.Metadata["formward"] != is["formward"] {
				t.Errorf("before: %v, now %v, want %v and %v", got.Data.Previous, got.Data.Object.Metadata, before, is)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d are recorded, want one that lost a setting and one that got it back", seen)
	}
}

func TestItsNewsSaysWhatTheNewsOfStripeSaid(t *testing.T) { // PAY-AC31, design §5
	t.Parallel()
	got := map[string]map[string]any{}
	for _, name := range scenes {
		for _, one := range newReplay(t).all(name).News() {
			var e map[string]any
			if err := json.Unmarshal(one.Body, &e); err != nil {
				t.Fatal(err)
			}
			if e["id"] != one.ID || e["type"] != one.Kind {
				t.Fatalf("it is called %s %s and says %v %v", one.ID, one.Kind, e["id"], e["type"])
			}
			before, _ := e["data"].(map[string]any)["previous_attributes"].(map[string]any)
			if _, is := before["schedule"]; is {
				continue // none of a schedule is recorded here: TestTheNewsOfASchedule
			}
			got[one.Kind] = e
		}
	}
	seen := 0
	for _, one := range recorded(t, "events") {
		for _, e := range one.Answer["data"].([]any) {
			want := e.(map[string]any)
			kind := want["type"].(string)
			if have := got[kind]; have == nil {
				if kind != "product.updated" { // of the dashboard, tested where a product is changed
					t.Errorf("there was no news %s", kind)
				}
			} else {
				likeIt(t, kind, want, have)
			}
			seen++
		}
	}
	if seen < 14 {
		t.Errorf("%d kinds were recorded, want 14 or more", seen)
	}
}

// likeIt fails where one has a field that the other hasn't, down to the lists. A setting is somebody's own.
func likeIt(t *testing.T, at string, want, got map[string]any) {
	t.Helper()
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			t.Errorf("%s: there is no %s", at, k)
			continue
		}
		if a, is := w.(map[string]any); is && k != "metadata" {
			if b, is := g.(map[string]any); is {
				likeIt(t, at+"."+k, a, b)
				continue
			}
		}
		if w != nil && g != nil && fmt.Sprintf("%T", w) != fmt.Sprintf("%T", g) {
			t.Errorf("%s: %s is %v, want something like %v", at, k, g, w)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok && !leftOut(want, k) {
			t.Errorf("%s: there is a %s, and Stripe had none", at, k)
		}
	}
}
