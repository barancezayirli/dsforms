package pay

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/internal/plan"
)

// Catalogue is what is sold: every plan and extra that Stripe has with the settings of ours.
type Catalogue struct {
	Plans  []Plan  // those on sale in the order they are shown, then those that are not sold any more
	Extras []Extra // the same
}

// Offer is how a plan or an extra stands in Stripe. One that isn't on sale has no price here.
type Offer struct {
	Product, Price string // Stripe's ids
	Sum            Money  // for a month, tax included
	Place          int
	OnSale         bool
}

// Plan is a plan as it is set up in Stripe.
type Plan struct {
	Offer
	Name  string // as it was typed
	First bool   // new organizations get it
	// Submissions and Emails are for one month, HeldDays is how long a held message is kept.
	Forms, Users, Submissions, HeldDays, Emails int
	Agents                                      bool
	Twenty, Freebie, OwnName                    bool
}

// Extra is what is sold beside a plan, with what it adds.
type Extra struct {
	Offer
	Name                              string
	Forms, Users, Submissions, Emails int
}

// Mistake is one thing that is set up wrongly in Stripe, for whoever can mend it there.
type Mistake struct {
	Product, Name string // of the plan or the extra, as it was typed. Both are "" for one of the whole list
	Setting       string // as it is called in Stripe, and "price" for its price
	Value         string // as it was typed, "" where there is none
	Why           string
}

// String is a sentence with the plan, the setting and the value in it.
func (m Mistake) String() string {
	var parts []string
	if m.Name != "" {
		parts = append(parts, `"`+m.Name+`"`)
	} else if m.Product != "" {
		parts = append(parts, "the product "+m.Product)
	}
	if m.Setting != "" {
		said := "setting " + m.Setting
		if m.Value != "" {
			said += ` "` + m.Value + `"`
		}
		parts = append(parts, said)
	}
	return strings.Join(append(parts, m.Why), ": ")
}

// The settings of a product, which are its metadata in Stripe.
const (
	settingKind     = "formward"
	settingFirst    = "first"
	settingPlace    = "place"
	settingForms    = "forms"
	settingUsers    = "users"
	settingMessages = "submissions"
	settingHeldDays = "held_days"
	settingEmails   = "emails"
	settingAgents   = "agents"
	settingTwenty   = "twenty"
	settingFreebie  = "freebie"
	settingOwnName  = "own_name"
)

// SettingTaxCode is what a mistake calls a product's tax code, which is none of its metadata.
const SettingTaxCode = "tax code"

const (
	kindPlan  = "plan"
	kindExtra = "extra"
)

var (
	planSettings  = []string{settingKind, settingFirst, settingPlace, settingForms, settingUsers, settingMessages, settingHeldDays, settingEmails, settingAgents, settingTwenty, settingFreebie, settingOwnName}
	extraSettings = []string{settingKind, settingPlace, settingForms, settingUsers, settingMessages, settingEmails}
)

// Settings is what a product of this kind, "plan" or "extra", can have set in Stripe, in the
// order the guide has them. Any other one is a mistake.
func Settings(kind string) []string {
	switch kind {
	case kindPlan:
		return slices.Clone(planSettings)
	case kindExtra:
		return slices.Clone(extraSettings)
	}
	return nil
}

// read is one product while it is read.
type read struct {
	Product
	mistakes []Mistake
}

func (r *read) wrong(setting, value, why string) {
	r.mistakes = append(r.mistakes, Mistake{Product: r.ID, Name: r.Name, Setting: setting, Value: value, Why: why})
}

// number is a setting that is a whole number. needed says that it can't be left out.
func (r *read) number(setting string, needed bool, most int) int {
	typed, said := r.Settings[setting]
	if !said {
		if needed {
			r.wrong(setting, "", "it is not set")
		}
		return 0
	}
	value := strings.TrimSpace(typed)
	n, err := strconv.Atoi(value)
	if err != nil || strings.TrimLeft(value, "0123456789") != "" {
		r.wrong(setting, typed, "it is not a whole number, or too big")
		return 0
	}
	if n > most {
		r.wrong(setting, typed, "it is more than "+strconv.Itoa(most))
	}
	return n
}

// yes is a setting that says yes or no.
func (r *read) yes(setting string, needed bool) bool {
	typed, said := r.Settings[setting]
	if !said {
		if needed {
			r.wrong(setting, "", "it is not set: yes or no")
		}
		return false
	}
	value := strings.TrimSpace(typed)
	if value != "yes" && value != "no" {
		r.wrong(setting, typed, "it is neither yes nor no")
	}
	return value == "yes"
}

const noLimit = int(^uint(0) >> 1)

// plan is what a product of a plan gives.
func (r *read) plan() (p Plan) {
	p.Forms = r.number(settingForms, true, noLimit)
	p.Users = r.number(settingUsers, true, noLimit)
	p.Submissions = r.number(settingMessages, true, noLimit)
	p.HeldDays = r.number(settingHeldDays, true, plan.MostHeldDays)
	p.Emails = r.number(settingEmails, true, noLimit)
	p.Agents = r.yes(settingAgents, true)
	// The products from before these three have none, and are read as no (NotSet).
	p.Twenty = r.yes(settingTwenty, false)
	p.Freebie = r.yes(settingFreebie, false)
	p.OwnName = r.yes(settingOwnName, false)
	p.Name, p.Product = r.Name, r.ID
	return p
}

// extra is what an extra adds.
func (r *read) extra() (x Extra) {
	before := len(r.mistakes)
	x.Forms = r.number(settingForms, false, noLimit)
	x.Users = r.number(settingUsers, false, noLimit)
	x.Submissions = r.number(settingMessages, false, noLimit)
	x.Emails = r.number(settingEmails, false, noLimit)
	if len(r.mistakes) == before && x.Forms == 0 && x.Users == 0 && x.Submissions == 0 && x.Emails == 0 {
		r.wrong("", "", "it adds nothing: an extra needs forms, users, submissions or emails")
	}
	x.Name, x.Product = r.Name, r.ID
	return x
}

// onSale reads what only one that can be chosen needs: its name, its place, no setting that
// nobody knows, and its price. currency is that of the list, free says that it costs nothing.
func (r *read) onSale(kind, currency string, free bool) (o Offer) {
	for _, setting := range slices.Sorted(maps.Keys(r.Settings)) {
		if !slices.Contains(Settings(kind), setting) {
			r.wrong(setting, r.Settings[setting], "no setting of this name is known")
		}
	}
	if strings.TrimSpace(r.Name) == "" {
		r.wrong("name", r.Name, "it has no name")
	}
	o = Offer{Product: r.ID, Place: r.number(settingPlace, true, noLimit), OnSale: true}
	if len(r.Prices) != 1 {
		r.wrong("price", "", fmt.Sprintf("it needs exactly one active price, and has %d", len(r.Prices)))
		return o
	}
	price := r.Prices[0]
	o.Price, o.Sum = price.ID, price.Sum
	// Stripe opens no payment page for a product that costs something and has none.
	if price.Sum.Amount > 0 && strings.TrimSpace(r.TaxCode) == "" {
		r.wrong(SettingTaxCode, "", "it is not set: choose one for the product in Stripe, one that Managed Payments takes")
	}
	least, known := Smallest(price.Sum.Currency)
	why := ""
	switch {
	case !price.Monthly:
		why = "its price is not one whole sum each month"
	case !price.TaxIncluded:
		why = "its price does not include the tax"
	case !known:
		why = "the currency " + price.Sum.Currency + " is not one that is known here"
	case price.Sum.Currency != currency:
		why = "the currency " + price.Sum.Currency + " is another than that of the other prices, " + currency
	case free && price.Sum.Amount != 0:
		why = "the first plan has to cost nothing"
	case !free && price.Sum.Amount <= 0:
		why = "its price has to be more than nothing"
	case !free && price.Sum.Amount < least:
		why = "its price is below the smallest sum that Stripe takes"
	}
	if why != "" {
		r.wrong("price", price.Sum.String(), why)
	}
	return o
}

// currencyOf is the currency that most of the prices of what is on sale have.
func currencyOf(all []Product) string {
	count := map[string]int{}
	for _, p := range all {
		if p.OnSale && len(p.Prices) == 1 {
			if _, known := Smallest(p.Prices[0].Sum.Currency); known {
				count[p.Prices[0].Sum.Currency]++
			}
		}
	}
	best := ""
	for _, one := range slices.Sorted(maps.Keys(count)) {
		if count[one] > count[best] {
			best = one
		}
	}
	return best
}

func order(a, b Offer) int {
	if a.OnSale != b.OnSale {
		if a.OnSale {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(a.Place, b.Place), cmp.Compare(a.Sum.Amount, b.Sum.Amount), cmp.Compare(a.Product, b.Product))
}

// NotSet names each setting that a plan may have and leaves out, which is read as no, also of one
// that is not sold any more. It is no mistake: the products from before the setting have none.
func NotSet(all []Product) (out []Mistake) {
	for _, product := range all {
		if strings.TrimSpace(product.Settings[settingKind]) != kindPlan {
			continue
		}
		for _, setting := range []string{settingTwenty, settingFreebie, settingOwnName} {
			if _, said := product.Settings[setting]; !said {
				why := "it is not set, and is read as no"
				if !product.OnSale {
					why = "it is not sold any more, but whoever still has it gets no"
				}
				out = append(out, Mistake{Product: product.ID, Name: product.Name, Setting: setting, Why: why})
			}
		}
	}
	return out
}

// ReadCatalogue makes the list of what is sold of every product with a setting "formward", or
// says everything that is wrong with it. With one mistake there is no list at all: nobody can
// tell what else was meant. A product that is not on sale any more is read for its limits, and
// what is wrong with it is no mistake: to stop selling it is how a wrong one is given up.
func ReadCatalogue(all []Product) (Catalogue, []Mistake) {
	all = slices.Clone(all)
	slices.SortFunc(all, func(a, b Product) int { return cmp.Compare(a.ID, b.ID) })
	currency := currencyOf(all)
	var c Catalogue
	var mistakes []Mistake
	var firsts []*read // the plans on sale that say they are the first
	for _, product := range all {
		typed, ours := product.Settings[settingKind]
		if !ours {
			continue
		}
		r := &read{Product: product}
		switch kind := strings.TrimSpace(typed); kind {
		case kindPlan:
			p := r.plan()
			if product.OnSale {
				says := strings.TrimSpace(product.Settings[settingFirst]) == "yes"
				r.yes(settingFirst, false)
				p.Offer = r.onSale(kind, currency, says)
				p.First = says
				if says {
					firsts = append(firsts, r)
				}
				c.Plans = append(c.Plans, p)
			} else if len(r.mistakes) == 0 {
				p.Offer = Offer{Product: product.ID, Place: placeOf(product)}
				c.Plans = append(c.Plans, p)
			}
		case kindExtra:
			x := r.extra()
			if product.OnSale {
				x.Offer = r.onSale(kind, currency, false)
				c.Extras = append(c.Extras, x)
			} else if len(r.mistakes) == 0 {
				x.Offer = Offer{Product: product.ID, Place: placeOf(product)}
				c.Extras = append(c.Extras, x)
			}
		default:
			r.wrong(settingKind, typed, "it is neither plan nor extra")
		}
		if product.OnSale {
			mistakes = append(mistakes, r.mistakes...)
		}
	}
	switch {
	case len(firsts) == 0:
		mistakes = append(mistakes, Mistake{Setting: settingFirst, Why: "no plan on sale has first=yes: new organizations need one, which costs nothing"})
	case len(firsts) > 1:
		for _, r := range firsts {
			mistakes = append(mistakes, Mistake{Product: r.ID, Name: r.Name, Setting: settingFirst, Value: r.Settings[settingFirst],
				Why: "only one plan may be the first"})
		}
	}
	if len(mistakes) > 0 {
		return Catalogue{}, mistakes
	}
	slices.SortFunc(c.Plans, func(a, b Plan) int { return order(a.Offer, b.Offer) })
	slices.SortFunc(c.Extras, func(a, b Extra) int { return order(a.Offer, b.Offer) })
	return c, nil
}

// placeOf is the place of one that is not sold, where it says one.
func placeOf(p Product) int {
	n, _ := strconv.Atoi(strings.TrimSpace(p.Settings[settingPlace]))
	return max(n, 0)
}
