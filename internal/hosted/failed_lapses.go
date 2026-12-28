package hosted

import (
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What goes where only a change is disputed and the bank doesn't decide in time, in the words
// of the notice, the page and the email. Each is empty where a month is disputed.
type lapses struct {
	back  string   // the plan that they go back to, "" where the plan stays
	stays string   // the plan that they have then
	stops []string // the extras that stop
}

// lapsesOf reads it off the prices of a standing (pay.Price.Lapses).
func (b *Background) lapsesOf(prices []pay.Price) (out lapses, err error) {
	if !slices.ContainsFunc(prices, func(p pay.Price) bool { return p.Lapses }) {
		return out, nil
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return out, err
	}
	extras, err := b.o.Main.Extras()
	if err != nil {
		return out, err
	}
	planOf := func(product string) (name string, is bool) {
		for _, one := range plans {
			if one.Product == product && product != "" {
				return handler.Unmarked(one.Name), true
			}
		}
		return "", false
	}
	for _, one := range plans {
		if one.First {
			out.stays = handler.Unmarked(one.Name)
		}
	}
	first := out.stays
	for _, price := range prices {
		name, isPlan := planOf(price.Product)
		switch {
		case isPlan && price.Lapses:
			if out.back, _ = planOf(price.For); out.back == "" {
				out.back = first
			}
		case isPlan:
			out.stays = name
		case price.Lapses:
			for _, one := range extras {
				if one.Product == price.Product {
					out.stops = append(out.stops, handler.Unmarked(one.Name))
				}
			}
		}
	}
	return out, nil
}

// disputedPayment is the day of the payment that is disputed, as the words name it: the day on
// which it was made, while the two weeks run from when the bank took the money.
func disputedPayment(s pay.Standing) time.Time {
	for _, one := range s.Prices {
		if one.DisputedPaid != 0 {
			return time.Unix(one.DisputedPaid, 0).UTC()
		}
	}
	return s.Failed
}

// stopping is "Email stops".
func (l lapses) stopping() string {
	verb := " stops"
	if len(l.stops) > 1 {
		verb = " stop"
	}
	return sqlfile.List(l.stops) + verb
}

// andStops follows the plan that they go back to.
func (l lapses) andStops() string {
	if len(l.stops) == 0 {
		return ""
	}
	return " and " + l.stopping()
}

// then follows the day until which all works.
func (l lapses) then() string {
	switch {
	case l.back != "":
		return ", then you go back to the " + l.back + " plan" + l.andStops()
	case len(l.stops) > 0:
		return ", then " + l.stopping()
	}
	return ""
}
