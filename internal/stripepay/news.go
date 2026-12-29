package stripepay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/barancezayirli/formward/internal/pay"
)

// MostNews is how long news may be, in bytes. No more is read.
const MostNews = 1 << 20

func liveKey(key string) bool {
	return strings.HasPrefix(key, "sk_live_") || strings.HasPrefix(key, "rk_live_")
}

// News reads what came to the address for news, with its header "Stripe-Signature".
func (c *Client) News(body io.Reader, signature string) (pay.News, error) {
	var none pay.News
	// A header that can prove nothing costs no reading.
	if !c.mayProve(signature) {
		return none, fmt.Errorf("stripepay: reading the news: %w", pay.ErrNotProven)
	}
	payload, err := io.ReadAll(io.LimitReader(body, MostNews+1))
	if err != nil {
		return none, fmt.Errorf("stripepay: reading the news: %w", err)
	}
	if len(payload) > MostNews {
		return none, fmt.Errorf("stripepay: reading the news: %w", pay.ErrTooLong)
	}
	if !c.proven(payload, signature) {
		return none, fmt.Errorf("stripepay: reading the news: %w", pay.ErrNotProven)
	}
	// Not the library's types: the news has the version of the account, with other fields.
	var event struct {
		ID, Type string
		Livemode bool
		Created  int64
		Data     struct {
			Object map[string]any
			Before any `json:"previous_attributes"`
		}
	}
	if err := json.Unmarshal(payload, &event); err != nil {
		return none, fmt.Errorf("stripepay: reading the news: %w", err)
	}
	if event.ID == "" || event.Type == "" {
		return none, errors.New("stripepay: what came is no news")
	}
	if event.Livemode != c.live {
		mode := map[bool]string{true: "live", false: "test"}
		log.Printf("stripepay: news of Stripe's %s mode is refused: the key is for %s mode", mode[event.Livemode], mode[c.live])
		return none, fmt.Errorf("stripepay: reading the news: %w", pay.ErrOtherMode)
	}
	out := about(event.Type, event.Data.Object, event.Data.Before)
	out.ID, out.Kind, out.At = event.ID, event.Type, moment(event.Created)
	return out, nil
}

// mayProve says whether a header has what a proof takes: a sum, and a time that is not too long
// ago by our own clock.
func (c *Client) mayProve(signature string) bool {
	var signed time.Time
	summed := false
	for pair := range strings.SplitSeq(signature, ",") {
		switch name, value, _ := strings.Cut(pair, "="); name {
		case "t": // the last one, as the library takes it
			seconds, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return false
			}
			signed = time.Unix(seconds, 0)
		case "v1":
			summed = summed || value != ""
		}
	}
	return summed && !signed.IsZero() && c.now().Sub(signed) <= stripe.WebhookDefaultTolerance
}

// proven says whether news is signed with our secret. The library checks the sum; mayProve has
// counted the age.
func (c *Client) proven(payload []byte, signature string) bool {
	return stripe.ValidatePayload(payload, signature, *c.secret, stripe.WithIgnoreTolerance()) == nil
}

// text is what stands under these names where it is a text, and "" otherwise.
func text(o map[string]any, names ...string) string {
	var at any = o
	for _, name := range names {
		inside, ok := at.(map[string]any)
		if !ok {
			return ""
		}
		at = inside[name]
	}
	s, ok := at.(string)
	if !ok {
		return ""
	}
	return s
}

// kinds are the beginnings of the kinds of news that we look at, each with the object it has
// to be about. The longer of two that begin alike stands first.
var kinds = []struct{ begins, object string }{
	{"product.", "product"},
	{"price.", "price"},
	{"customer.subscription.", "subscription"},
	{"customer.", "customer"},
	{"checkout.session.", "checkout.session"},
	{"invoice.", "invoice"},
	{"payment_intent.", "payment_intent"},
	{"charge.dispute.", "dispute"},
	{"charge.", "charge"},
}

// isOurs says whether these fields have the setting of what is sold here.
func isOurs(fields any) bool {
	o, _ := fields.(map[string]any)
	settings, _ := o["metadata"].(map[string]any)
	_, ours := settings[metaOurs]
	return ours
}

// about says what a piece of news gives a reason to look at, with those that it names. before
// is what Stripe says that the object had before.
func about(kind string, o map[string]any, before any) pay.News {
	var object string
	for _, one := range kinds {
		if strings.HasPrefix(kind, one.begins) {
			object = one.object
			break
		}
	}
	var out pay.News
	if object == "" || text(o, "object") != object {
		return out
	}
	switch object {
	case "product":
		if isOurs(o) || isOurs(before) { // also one that has lost its setting
			out.About = pay.TheProducts
		}
		return out
	case "price":
		return pay.News{About: pay.TheProducts}
	case "payment_intent":
		out.Customer, out.Payment = text(o, "customer"), text(o, "id")
	case "charge":
		out.Customer, out.Payment = text(o, "customer"), text(o, "payment_intent")
	case "dispute":
		out.Payment = text(o, "payment_intent")
		if out.Payment != "" {
			out.About = pay.ACustomer
		}
		return out
	default:
		out.Organization, out.Customer = text(o, "metadata", metaOrganization), text(o, "customer")
		switch object {
		case "customer":
			out.Customer = text(o, "id")
		case "subscription":
			out.Subscription = text(o, "id")
		case "checkout.session":
			out.Subscription = text(o, "subscription")
		case "invoice": // an older version names these beside, a newer one under "parent"
			const under, details = "parent", "subscription_details"
			out.Organization = text(o, details, "metadata", metaOrganization)
			if out.Organization == "" {
				out.Organization = text(o, under, details, "metadata", metaOrganization)
			}
			if out.Subscription = text(o, "subscription"); out.Subscription == "" {
				out.Subscription = text(o, under, details, "subscription")
			}
		}
		// A customer that somebody made by hand may not say whose they are, while their
		// subscription does. News of a change of one, as of their card, comes with the customer
		// alone: whether that is ours is for whoever keeps them to say.
		unnamed := out.Organization == "" && kind != "customer.updated"
		if unnamed || out.Customer == "" { // another product's on the same account
			return pay.News{}
		}
		out.About = pay.ACustomer
		return out
	}
	if out.Customer == "" {
		return pay.News{}
	}
	out.About = pay.ACustomer
	return out
}
