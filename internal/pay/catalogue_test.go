package pay_test

import (
	"fmt"
	"go/ast"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
)

// What Stripe has is read here into what is sold, or into every mistake in it (T20 of phase 3).
// What is expected comes from planning/specs/payments.md, the design's §2, E12 and E13, and the
// epic's T20. Every name, number and price is made up.

const month = "month"

// monthly is a price as it should be.
func monthly(product string, cents int64) pay.Price {
	return pay.Price{ID: "price_" + product, Product: product, Sum: pay.Money{Amount: cents, Currency: "usd"}, Every: month, Count: 1, TaxIncluded: true, Monthly: true}
}

// product is one that is on sale, with settings as "forms=3 users=2".
func product(id, name string, cents int64, settings string) pay.Product {
	p := pay.Product{ID: id, Name: name, OnSale: true, Settings: map[string]string{}, Prices: []pay.Price{monthly(id, cents)}}
	if cents > 0 { // nobody ever pays for one that costs nothing
		p.TaxCode = "txcd_madeup"
	}
	for _, one := range strings.Fields(settings) {
		name, value, _ := strings.Cut(one, "=")
		p.Settings[name] = value
	}
	return p
}

// shop is three plans and an extra that are all right, by a short name for each.
type shop map[string]*pay.Product

func newShop() shop {
	all := shop{}
	for _, p := range []pay.Product{
		product("start", "Start (made up)", 0, "formward=plan first=yes place=1 forms=3 users=2 submissions=70 held_days=9 emails=0 agents=no"),
		product("small", "Small (made up)", 1100, "formward=plan place=2 forms=13 users=12 submissions=170 held_days=19 emails=40 agents=yes"),
		product("big", "Big (made up)", 3300, "formward=plan place=3 forms=31 users=21 submissions=710 held_days=29 emails=410 agents=yes"),
		product("mail", "Email (made up)", 700, "formward=extra place=1 emails=430"),
	} {
		all[p.ID] = &p
	}
	return all
}

func (s shop) list() (all []pay.Product) {
	for _, id := range slices.Sorted(func(yield func(string) bool) {
		for id := range s {
			if !yield(id) {
				return
			}
		}
	}) {
		all = append(all, *s[id])
	}
	return all
}

// read is the list, where nothing is wrong with it.
func (s shop) read(t *testing.T) pay.Catalogue {
	t.Helper()
	c, mistakes := pay.ReadCatalogue(s.list())
	if len(mistakes) > 0 {
		t.Fatalf("PAY-AC1 what is set up rightly is refused: %v", mistakes)
	}
	return c
}

func offer(id string, cents int64, place int) pay.Offer {
	return pay.Offer{Product: id, Price: "price_" + id, Sum: pay.Money{Amount: cents, Currency: "usd"}, Place: place, OnSale: true}
}

func names(c pay.Catalogue) (plans, extras []string) {
	for _, p := range c.Plans {
		plans = append(plans, p.Product)
	}
	for _, x := range c.Extras {
		extras = append(extras, x.Product)
	}
	return plans, extras
}

func TestWhatIsSetUpInStripeIsReadAsItStands(t *testing.T) { // PAY-AC1, design §2
	t.Parallel()
	want := pay.Catalogue{
		Plans: []pay.Plan{
			{Offer: offer("start", 0, 1), Name: "Start (made up)", First: true, Forms: 3, Users: 2, Submissions: 70, HeldDays: 9},
			{Offer: offer("small", 1100, 2), Name: "Small (made up)", Forms: 13, Users: 12, Submissions: 170, HeldDays: 19, Emails: 40, Agents: true},
			{Offer: offer("big", 3300, 3), Name: "Big (made up)", Forms: 31, Users: 21, Submissions: 710, HeldDays: 29, Emails: 410, Agents: true},
		},
		Extras: []pay.Extra{{Offer: offer("mail", 700, 1), Name: "Email (made up)", Emails: 430}},
	}
	if got := newShop().read(t); !reflect.DeepEqual(got, want) {
		t.Errorf("PAY-AC1 it is read as\n%+v\nwant\n%+v", got, want)
	}
	// An extra adds what it names, and one of each kind can be added.
	s := newShop()
	s["more"] = new(pay.Product)
	*s["more"] = product("more", "More (made up)", 900, "formward=extra place=2 forms=5 users=6 submissions=700")
	if got := s.read(t).Extras; len(got) != 2 || !reflect.DeepEqual(got[1], pay.Extra{Offer: offer("more", 900, 2), Name: "More (made up)", Forms: 5, Users: 6, Submissions: 700}) {
		t.Errorf("PAY-AC1 the extras are %+v", got)
	}
}

// TestTheOrderIsByPlaceAndThenByPrice, whatever order Stripe has them in.
func TestTheOrderIsByPlaceAndThenByPrice(t *testing.T) { // PAY-AC1
	t.Parallel()
	s := newShop()
	add := func(id string, cents int64, place string) {
		p := product(id, "Another (made up)", cents, "formward=plan forms=1 users=1 submissions=1 held_days=1 emails=1 agents=no place="+place)
		x := product("x-"+id, "Another (made up)", cents, "formward=extra emails=1 place="+place)
		s[id], s["x-"+id] = &p, &x
	}
	add("tenth", 200, "10")
	add("ninth", 9900, "9")
	add("dear", 4400, "2") // beside small, which is cheaper
	add("cheap", 300, "2")
	add("twin-a", 300, "4") // nothing tells these two apart
	add("twin-b", 300, "4")
	all := s.list()
	want := "start cheap small dear big twin-a twin-b ninth tenth"
	var first []string
	for range 200 {
		rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		c, mistakes := pay.ReadCatalogue(all)
		if len(mistakes) > 0 {
			t.Fatal(mistakes)
		}
		plans, extras := names(c)
		if got := strings.Join(plans, " "); strings.ReplaceAll(got, "twin-b twin-a", "twin-a twin-b") != want {
			t.Fatalf("PAY-AC1 the plans are in the order %s, want %s", got, want)
		}
		if got := strings.Join(extras, " "); !strings.HasPrefix(got, "mail x-cheap x-dear") || !strings.HasSuffix(got, "x-ninth x-tenth") {
			t.Fatalf("PAY-AC1 the extras are in the order %s", got)
		}
		if both := append(plans, extras...); first == nil {
			first = both
		} else if !slices.Equal(first, both) {
			t.Fatalf("PAY-AC1 the same list is read in two orders:\n%s\n%s", first, both)
		}
	}
}

// odd are names that a page, an email or a terminal could stumble over.
var odd = []string{`<b>Small</b> & "co"`, "Small\x1b[31m\r\nBcc: eve@x.example", strings.Repeat("ñ漢ع", 20), "  Small  ", `'; DROP TABLE plans; --`}

func TestANameIsTakenAsItWasTyped(t *testing.T) { // PAY-AC1
	t.Parallel()
	for _, name := range odd {
		s := newShop()
		s["small"].Name, s["mail"].Name = name, name
		if c := s.read(t); c.Plans[1].Name != name || c.Extras[0].Name != name {
			t.Errorf("PAY-AC1 %q is taken as %q and %q", name, c.Plans[1].Name, c.Extras[0].Name)
		}
	}
}

func TestABlankAroundAValueIsNoMistake(t *testing.T) { // PAY-AC3
	t.Parallel()
	s := newShop()
	for name, value := range map[string]string{"forms": " 5 ", "users": "0", "submissions": "\t700\n", "held_days": "3650", "emails": " 0", "agents": " yes ", "place": " 2 ", "formward": " plan "} {
		s["small"].Settings[name] = value
	}
	s["start"].Settings["first"], s["big"].Settings["first"] = " yes ", "no"
	s["mail"].Settings["emails"] = " 5 "
	c := s.read(t)
	want := pay.Plan{Offer: offer("small", 1100, 2), Name: "Small (made up)", Forms: 5, Submissions: 700, HeldDays: 3650, Agents: true}
	if len(c.Plans) != 3 || !reflect.DeepEqual(c.Plans[1], want) || !c.Plans[0].First || c.Plans[2].First || len(c.Extras) != 1 || c.Extras[0].Emails != 5 {
		t.Errorf("PAY-AC3 with blanks around its values it is read as %+v", c)
	}
}

// refused fails unless a list is refused whole, and gives what is wrong with it.
func refused(t *testing.T, item string, all []pay.Product) []pay.Mistake {
	t.Helper()
	c, mistakes := pay.ReadCatalogue(all)
	if len(mistakes) == 0 {
		t.Errorf("%s: no mistake is found", item)
	}
	if !reflect.DeepEqual(c, pay.Catalogue{}) {
		t.Errorf("%s: beside the mistakes %v it gives a list: %+v", item, mistakes, c)
	}
	return mistakes
}

// TestAWrongSettingIsNamed: one wrong thing is one mistake, with the plan, the setting and the
// value in it as they were typed.
func TestAWrongSettingIsNamed(t *testing.T) { // PAY-AC3, ACT-R23, design E13
	t.Parallel()
	const left = "\x00" // the setting isn't there
	cases := map[string]map[string][]string{"small": {}, "mail": {}}
	for _, setting := range []string{"forms", "users", "submissions", "held_days", "emails", "place"} {
		cases["small"][setting] = []string{left, "", "  ", "abc", "-1", "1.5", "1,000", "unlimited", "99999999999999999999", "5 5", "0x10", "1e3", "yes", "五"}
	}
	cases["small"]["held_days"] = append(cases["small"]["held_days"], "3651")
	cases["small"]["agents"] = []string{left, "", "maybe", "1", "true"}
	// One of the three from phase 4 may be left out (ACT-R23), and is set as agents is.
	for _, setting := range []string{"twenty", "freebie", "own_name"} {
		cases["small"][setting] = []string{"", "  ", "maybe", "1", "true", "Yes", "NO", "yes no"}
		cases["mail"][setting] = []string{"yes", "no", ""}
	}
	cases["small"]["own-name"] = []string{"yes"} // as the command calls it
	cases["small"]["first"] = []string{"", "maybe", "1", "true"}
	cases["small"]["froms"] = []string{"7", ""} // which nobody knows
	cases["small"]["messages"] = []string{"70"} // as the command calls it
	cases["small"]["formward"] = []string{"plans", "", "yes"}
	cases["mail"]["emails"] = []string{"", "abc", "-1", "1.5", "1,000", "unlimited", "99999999999999999999"}
	cases["mail"]["forms"] = []string{"abc", "-1"}
	cases["mail"]["place"] = []string{left, "abc", "-1"}
	// An extra has only what it adds.
	cases["mail"]["held_days"], cases["mail"]["agents"], cases["mail"]["first"], cases["mail"]["froms"] = []string{"9"}, []string{"yes"}, []string{"yes"}, []string{"7"}
	for id, settings := range cases {
		for setting, values := range settings {
			for _, value := range values {
				s := newShop()
				s[id].Settings[setting] = value
				if value == left {
					delete(s[id].Settings, setting)
					value = ""
				}
				what := fmt.Sprintf("PAY-AC3 %s with %s=%q", id, setting, value)
				got := refused(t, what, s.list())
				if len(got) == 0 {
					continue
				}
				if m := got[0]; len(got) != 1 || m.Product != id || m.Name != s[id].Name || m.Setting != setting || m.Value != value || m.Why == "" {
					t.Errorf("%s is %+v, want one mistake that names all of it, and why", what, got)
				}
				said := got[0].String()
				for _, part := range []string{s[id].Name, setting, strings.TrimSpace(value)} {
					if !strings.Contains(said, part) {
						t.Errorf("%s says %q, without %q", what, said, part)
					}
				}
			}
		}
	}
}

// TestAWrongPriceNamesThePlan, for a plan and for an extra alike.
func TestAWrongPriceNamesThePlan(t *testing.T) { // PAY-AC3, design §2
	t.Parallel()
	change := func(do func(p *pay.Price)) func(*pay.Product) { return func(p *pay.Product) { do(&p.Prices[0]) } }
	for what, tc := range map[string]struct {
		do   func(p *pay.Product)
		says string
	}{
		"none":                         {func(p *pay.Product) { p.Prices = nil }, "price"},
		"two":                          {func(p *pay.Product) { p.Prices = append(p.Prices, monthly("other", 4500)) }, "price"},
		"by the year":                  {change(func(p *pay.Price) { p.Every, p.Monthly = "year", false }), "month"},
		"for three months":             {change(func(p *pay.Price) { p.Count, p.Monthly = 3, false }), "month"},
		"once":                         {change(func(p *pay.Price) { p.Every, p.Count, p.Monthly = "", 0, false }), "month"},
		"by use, or with half a cent":  {change(func(p *pay.Price) { p.Monthly = false }), "month"},
		"without its tax":              {change(func(p *pay.Price) { p.TaxIncluded = false }), "tax"},
		"in another currency":          {change(func(p *pay.Price) { p.Sum.Currency = "eur" }), "eur"},
		"in a currency nobody knows":   {change(func(p *pay.Price) { p.Sum.Currency = "xyz" }), "xyz"},
		"nothing":                      {change(func(p *pay.Price) { p.Sum.Amount = 0 }), "price"},
		"less than nothing":            {change(func(p *pay.Price) { p.Sum.Amount = -1100 }), "price"},
		"less than Stripe ever takes":  {change(func(p *pay.Price) { p.Sum.Amount = 49 }), "price"}, // of dollars it takes 50
		"by the year and without tax ": {change(func(p *pay.Price) { p.Every, p.Monthly, p.TaxIncluded = "year", false, false }), "price"},
	} {
		for _, id := range []string{"small", "mail"} {
			s := newShop()
			tc.do(s[id])
			got := refused(t, "PAY-AC3 "+id+" with a price: "+what, s.list())
			for _, m := range got {
				if m.Product != id || m.Name != s[id].Name || m.Setting != "price" || m.Why == "" {
					t.Errorf("PAY-AC3 %s with a price: %s, says %+v, want the price of %s alone", id, what, m, id)
				}
				if said := m.String(); !strings.Contains(said, s[id].Name) || !strings.Contains(said, "price") {
					t.Errorf("PAY-AC3 %s with a price: %s, says %q", id, what, said)
				}
			}
			if said := fmt.Sprint(got); len(got) > 0 && !strings.Contains(strings.ToLower(said), tc.says) {
				t.Errorf("PAY-AC3 %s with a price: %s, says %q, without %q", id, what, said, tc.says)
			}
		}
	}
	s := newShop()
	s["small"].Prices[0].Sum.Amount, s["mail"].Prices[0].Sum.Amount = 50, 50
	s.read(t) // the smallest there is
}

// TestWhatIsPaidForNeedsATaxCode: without one Stripe sells it to nobody, so it is a mistake like the others, which
// says what to set. A plan that costs nothing needs none, and what is sold no more is no mistake.
func TestWhatIsPaidForNeedsATaxCode(t *testing.T) { // PAY-AC3, PAY-R2, design E13, Q7
	t.Parallel()
	for _, id := range []string{"small", "mail"} {
		for what, code := range map[string]string{"none": "", "a blank": " "} {
			s := newShop()
			s[id].TaxCode = code
			got := refused(t, "Q7 "+id+" with "+what, s.list())
			if len(got) != 1 || got[0].Product != id || got[0].Name != s[id].Name || got[0].Setting != "tax code" || got[0].Why == "" {
				t.Errorf("Q7 %s with %s is %+v, want one mistake that names it and its tax code", id, what, got)
				continue
			}
			if said := got[0].String(); !strings.Contains(said, s[id].Name) || !strings.Contains(said, "tax code") {
				t.Errorf("Q7 %s with %s says %q", id, what, said)
			}
		}
		s := newShop()
		s[id].TaxCode, s[id].OnSale = "", false
		s.read(t)
	}
	s := newShop()
	if s["start"].TaxCode = ""; !s.read(t).Plans[0].First {
		t.Error("Q7 without a tax code the plan that costs nothing isn't the first")
	}
	s["start"].TaxCode = "txcd_madeup"
	s.read(t)
}

// TestAllInACurrencyThatNobodyKnows: they agree with each other, and it is a mistake all the same.
func TestAllInACurrencyThatNobodyKnows(t *testing.T) { // PAY-AC3
	t.Parallel()
	for currency, right := range map[string]bool{"xyz": false, "": false, "USD ": false, "gbp": true} {
		s := newShop()
		for _, p := range s {
			p.Prices[0].Sum.Currency = currency
		}
		if right {
			s.read(t)
		} else if said := fmt.Sprint(refused(t, "PAY-AC3 all in "+currency, s.list())); !strings.Contains(said, currency) {
			t.Errorf("PAY-AC3 with all in %q it says %s", currency, said)
		}
	}
}

func TestExactlyOnePlanIsTheFirstAndCostsNothing(t *testing.T) { // PAY-AC3, design §2
	t.Parallel()
	for what, tc := range map[string]struct {
		do    func(s shop)
		names []string
	}{
		"none":                    {func(s shop) { delete(s["start"].Settings, "first"); s["start"].Prices[0].Sum.Amount = 1000 }, []string{"first"}},
		"none, and one says no":   {func(s shop) { s["start"].Settings["first"] = "no"; s["start"].Prices[0].Sum.Amount = 1000 }, []string{"first"}},
		"two":                     {func(s shop) { s["small"].Settings["first"] = "yes"; s["small"].Prices[0].Sum.Amount = 0 }, []string{"first", "Start (made up)", "Small (made up)"}},
		"one that costs":          {func(s shop) { s["start"].Prices[0].Sum.Amount = 100 }, []string{"first", "Start (made up)"}},
		"one that isn't sold now": {func(s shop) { s["start"].OnSale = false }, []string{"first"}},
	} {
		s := newShop()
		tc.do(s)
		var said []string
		for _, m := range refused(t, "PAY-AC3 a first plan: "+what, s.list()) {
			said = append(said, m.String())
		}
		for _, name := range tc.names {
			if !strings.Contains(strings.Join(said, "\n"), name) {
				t.Errorf("PAY-AC3 of a first plan: %s, it says %q, without %q", what, said, name)
			}
		}
	}
}

// TestEveryMistakeIsFoundAtOnce, so that nobody mends them one after another, and in the same
// order each time: it is by them that somebody was told or not.
func TestEveryMistakeIsFoundAtOnce(t *testing.T) { // PAY-AC3, PAY-R2
	t.Parallel()
	s := newShop()
	s["small"].Settings["forms"], s["small"].Settings["agents"], s["small"].Settings["froms"] = "abc", "maybe", "8"
	delete(s["big"].Settings, "users")
	s["big"].Prices[0].TaxIncluded = false
	s["mail"].Settings["emails"] = "1.5"
	s["big"].TaxCode = ""
	all := s.list()
	want := []string{"big price", "big tax code", "big users", "mail emails", "small agents", "small forms", "small froms"}
	var first []pay.Mistake
	for range 100 {
		rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		_, mistakes := pay.ReadCatalogue(all)
		var got []string
		for _, m := range mistakes {
			got = append(got, m.Product+" "+m.Setting)
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Fatalf("PAY-AC3 the mistakes are %q, want %q", got, want)
		}
		if first == nil {
			first = mistakes
		} else if !slices.Equal(first, mistakes) {
			t.Fatalf("PAY-AC3 they come in two orders:\n%v\n%v", first, mistakes)
		}
	}
}

// TestNothingOfOursIsAMistake, and so is an extra without a plan: nobody meant to sell nothing.
func TestNothingOfOursIsAMistake(t *testing.T) { // PAY-AC3
	t.Parallel()
	s := newShop()
	archived := newShop()
	for _, p := range archived {
		p.OnSale = false
	}
	for what, all := range map[string][]pay.Product{"nothing": nil, "an extra alone": {*s["mail"]}, "none on sale": archived.list(),
		"what is sold for something else": {product("lamp", "Lamp (made up)", 1900, "colour=red")}} {
		for _, m := range refused(t, "PAY-AC3 "+what, all) {
			if m.String() == "" || m.Why == "" {
				t.Errorf("PAY-AC3 of %s it says %+v", what, m)
			}
		}
	}
}

// TestWhatIsSoldForSomethingElseIsLeftAlone: whoever sells other things by the same account has them neither among the plans
// nor among the mistakes, whatever is wrong with them here.
func TestWhatIsSoldForSomethingElseIsLeftAlone(t *testing.T) { // PAY-AC3, design §2, E23
	t.Parallel()
	alone := newShop().read(t)
	s := newShop()
	lamp, broken := product("lamp", "Lamp (made up)", 1900, "colour=red place=1"), product("a", "", 5, "forms=abc first=yes")
	lamp.Prices[0].Sum.Currency, broken.Prices = "eur", nil
	s["lamp"], s["a"] = &lamp, &broken
	if got := s.read(t); !reflect.DeepEqual(got, alone) {
		t.Errorf("design E23 beside other products the list is %+v, want %+v", got, alone)
	}
}

// TestAProductWithoutANameIsNamedByItsID: there is nothing else by which somebody finds it in Stripe.
func TestAProductWithoutANameIsNamedByItsID(t *testing.T) { // PAY-AC3, design E13
	t.Parallel()
	for _, id := range []string{"small", "mail"} {
		for _, name := range []string{"", "  "} {
			s := newShop()
			s[id].Name = name
			got := refused(t, "PAY-AC3 "+id+" without a name", s.list())
			if len(got) != 1 || got[0].Product != id || got[0].Setting != "name" || got[0].Why == "" {
				t.Errorf("PAY-AC3 %s with the name %q is %+v, want one mistake that says so", id, name, got)
			} else if said := got[0].String(); name == "" && !strings.Contains(said, id) || !strings.Contains(said, "name") {
				t.Errorf("PAY-AC3 %s with the name %q says %q, without what tells which one it is", id, name, said)
			}
		}
	}
}

func TestAnExtraAddsSomething(t *testing.T) { // PAY-AC3
	t.Parallel()
	for what, settings := range map[string]string{"nothing": "formward=extra place=1", "only zeros": "formward=extra place=1 forms=0 emails=0"} {
		s := newShop()
		*s["mail"] = product("mail", "Email (made up)", 700, settings)
		for _, m := range refused(t, "PAY-AC3 an extra that adds "+what, s.list()) {
			if m.Name != "Email (made up)" || !strings.Contains(m.String(), "Email (made up)") {
				t.Errorf("PAY-AC3 an extra that adds %s is %+v", what, m)
			}
		}
	}
}

// TestWhatIsNotSoldAnyMoreIsNoMistake: its limits are still read, for whoever has it. One that
// was never right is given up by no longer selling it, and then it holds up nothing.
func TestWhatIsNotSoldAnyMoreIsNoMistake(t *testing.T) { // PAY-AC4, PAY-R3
	t.Parallel()
	s := newShop()
	s["small"].OnSale, s["small"].Prices = false, nil
	s["small"].Settings["forms"] = "14"
	s["mail"].OnSale, s["mail"].Prices = false, nil
	for id, spoil := range map[string]func(p *pay.Product){
		"wrong":   func(p *pay.Product) { p.Settings["forms"] = "abc" },
		"nothing": func(p *pay.Product) { p.Settings = map[string]string{"formward": "plan"} },
		"unknown": func(p *pay.Product) { p.Settings["formward"] = "plans" },
		"an old first one": func(p *pay.Product) {
			p.Settings["first"] = "yes"
		},
	} {
		p := product(id, "Given up (made up)", 800, "formward=plan place=1 forms=1 users=1 submissions=1 held_days=1 emails=1 agents=no")
		p.OnSale, p.Prices = false, nil
		spoil(&p)
		s[id] = &p
	}
	c := s.read(t)
	var sold []string
	for n, p := range c.Plans {
		if p.OnSale {
			sold = append(sold, p.Product)
			if n >= 2 {
				t.Errorf("PAY-AC4 %s is on sale and stands behind one that isn't", p.Product)
			}
		} else if p.First {
			t.Errorf("PAY-AC4 %s is not sold any more, and is the first plan", p.Product)
		}
	}
	if strings.Join(sold, " ") != "start big" {
		t.Errorf("PAY-AC4 on sale are %q, want start and big", sold)
	}
	at := slices.IndexFunc(c.Plans, func(p pay.Plan) bool { return p.Product == "small" })
	if at < 0 || c.Plans[at].Forms != 14 || c.Plans[at].Emails != 40 || c.Plans[at].Price != "" {
		t.Errorf("PAY-AC4 of the plan that isn't sold any more it knows %+v, want its limits and no price", c.Plans)
	}
	if len(c.Extras) != 1 || c.Extras[0].OnSale || c.Extras[0].Emails != 430 {
		t.Errorf("PAY-AC4 of the extra that isn't sold any more it knows %+v", c.Extras)
	}
	for _, gone := range []string{"wrong", "nothing", "unknown"} {
		if slices.ContainsFunc(c.Plans, func(p pay.Plan) bool { return p.Product == gone }) {
			t.Errorf("PAY-AC4 a plan that was never right is taken over: %s", gone)
		}
	}
}

// TestTheReaderChangesNothingOfWhatItReads: a second one reads the same.
func TestTheReaderChangesNothingOfWhatItReads(t *testing.T) { // PAY-AC1
	t.Parallel()
	s := newShop()
	s["small"].Settings["forms"] = " 5 "
	all, again := s.list(), newShop()
	again["small"].Settings["forms"] = " 5 "
	pay.ReadCatalogue(all)
	if !reflect.DeepEqual(all, again.list()) {
		t.Errorf("PAY-AC1 reading it has changed the list to %+v", all)
	}
}

// TestTheSettingsThatAreKnownAreThoseThatAreRead, so that the guide can be held to them.
func TestTheSettingsThatAreKnownAreThoseThatAreRead(t *testing.T) { // PAY-AC3, ACT-R23, design §2
	t.Parallel()
	for kind, want := range map[string]string{
		"plan":  "agents emails first forms formward freebie held_days own_name place submissions twenty users",
		"extra": "emails forms formward place submissions users",
	} {
		got := slices.Clone(pay.Settings(kind))
		if slices.Sort(got); strings.Join(got, " ") != want {
			t.Errorf("design §2 the settings of a %s are %q, want %s", kind, got, want)
		}
	}
	for _, kind := range []string{"", "plans"} {
		if got := pay.Settings(kind); len(got) > 0 {
			t.Errorf("design §2 of the kind %q there are the settings %q", kind, got)
		}
	}
}

// TestWhatIsTakenHereIsTakenByThePlansToo: a number of a plan is judged here as it is read, and in
// internal/plan when it is kept. What one takes and the other refuses would hold up the whole list
// with no mistake that anybody is told of.
func TestWhatIsTakenHereIsTakenByThePlansToo(t *testing.T) { // PAY-AC3, PAY-AC1, review M5
	t.Parallel()
	const most = math.MaxInt
	for setting, tc := range map[string]struct {
		most int
		of   func(c *plan.Change) **int
	}{
		"forms":       {most, func(c *plan.Change) **int { return &c.Forms }},
		"users":       {most, func(c *plan.Change) **int { return &c.Users }},
		"submissions": {most, func(c *plan.Change) **int { return &c.Messages }},
		"emails":      {most, func(c *plan.Change) **int { return &c.Emails }},
		"held_days":   {3650, func(c *plan.Change) **int { return &c.HeldDays }},
	} {
		for value, taken := range map[string]bool{"-1": false, "0": true, fmt.Sprint(tc.most): true, fmt.Sprint(uint64(tc.most) + 1): false} {
			s := newShop()
			s["small"].Settings[setting] = value
			_, mistakes := pay.ReadCatalogue(s.list())
			if (len(mistakes) == 0) != taken {
				t.Errorf("PAY-AC3 %s=%s in Stripe has the mistakes %v, want it taken: %v", setting, value, mistakes, taken)
			}
			n, err := strconv.Atoi(value)
			if err != nil {
				continue // no number of a plan is so big
			}
			ok, yes := 1, true
			c := plan.Change{Forms: &ok, Users: &ok, Messages: &ok, Emails: &ok, HeldDays: &ok, Agents: &yes, Twenty: &yes, Freebie: &yes, OwnName: &yes}
			*tc.of(&c) = &n
			if _, err := plan.New("Small (made up)", c); (err == nil) != taken {
				t.Errorf("PAY-AC3 a plan with %s=%s ends with %v, want it taken: %v", setting, value, err, taken)
			}
		}
	}
}

func TestThePackageTakesWhatItIsGivenAndAsksNobody(t *testing.T) { // AGENTS.md §3, design §3
	t.Parallel()
	astcheck.Reaches.Verify(t)
	_, files := astcheck.Package(t, ".")
	for name, f := range files {
		alone := *f // but for internal/plan, which reaches for nothing either (its leaf_test.go)
		alone.Imports = slices.DeleteFunc(slices.Clone(f.Imports), func(one *ast.ImportSpec) bool {
			return one.Path.Value == `"github.com/barancezayirli/formward/internal/plan"`
		})
		if astcheck.Reaches.Match(&alone) {
			t.Errorf("%s %s", name, astcheck.Reaches.Name)
		}
	}
}
