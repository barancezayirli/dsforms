package pay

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
func (m Mistake) String() string { panic("todo") }

// Settings is what a product of this kind, "plan" or "extra", can have set in Stripe, in the
// order the guide has them. Any other one is a mistake.
func Settings(kind string) []string { panic("todo") }

// ReadCatalogue makes the list of what is sold of every product with a setting "formward", or
// says everything that is wrong with it. With one mistake there is no list at all: nobody can
// tell what else was meant. A product that is not on sale any more is read for its limits, and
// what is wrong with it is no mistake: to stop selling it is how a wrong one is given up.
func ReadCatalogue(all []Product) (Catalogue, []Mistake) { panic("todo") }
