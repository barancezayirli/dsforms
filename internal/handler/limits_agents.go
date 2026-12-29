package handler

import "strings"

// What is said where the plan of an organization of the hosted service has no agents, on a
// page and to an agent. An install has no plan.

// AgentsNotInPlan is what an app or an agent is told.
const AgentsNotInPlan = "Agents are not in the plan of this organization."

// AgentsPlan is what the plan of an organization says of agents, read at each question.
type AgentsPlan interface {
	// Agents says whether the plan has them, and where it has not, whom to ask for more.
	Agents() (in bool, more More, err error)
}

// More is whom somebody asks for more than their plan has.
type More struct {
	Organization string   // its name, as somebody typed it: what the email is about
	Contact      string   // the address an owner writes to
	Owners       []string // the emails of those who can change the plan
	Plans        Plans
}

// Plans is where an owner finds a plan that has more, and of what: a plan on sale, in place of
// theirs and with their extras and exception, would have more of it than they have now. The zero
// one is that of a service without Stripe.
type Plans struct {
	At                                     string // the page of the plans, "" where none can be chosen
	Forms, Users, Messages, Emails, Agents bool
	Twenty, Freebie, OwnName               bool
	// AddEmail is where an owner adds emails to the plan that they have, "" where no extra that
	// they can add would give more than now. For emails it comes before At.
	AddEmail string
}

// limitBox is what the part "notice" of parts.html is given for what stands in the way. For
// what is not in the plan that is an icon, a title, a sentence and whom to ask: whoever may
// change the plan has one button. It is nil for none.
type limitBox map[string]any

// agentsBox is the box for whoever may, or may not, change the plan, and nil where the plan
// has agents. A nil plan is an install's, which has them.
func agentsBox(plan AgentsPlan, changesThePlan bool) (limitBox, error) {
	if plan == nil {
		return nil, nil
	}
	in, more, err := plan.Agents()
	if err != nil || in {
		return nil, err
	}
	const does = "With agents in your plan you can let an agent read, sort and set up your forms."
	asking := Asking{More: more, Changes: changesThePlan}
	return asking.Box(more.Plans.Agents, "robot", "Agents are not in your plan", does), nil
}

// NamedInWords is named for a sentence that is made in Go.
func NamedInWords(names []string, last string) string {
	var out strings.Builder
	for _, piece := range named(names, last) {
		if piece.Strong {
			piece.Text = Isolate(piece.Text)
		}
		out.WriteString(piece.Text)
	}
	return out.String()
}

// named is some names in a sentence, each set apart, with last between the last two.
func named(names []string, last string) (words []Piece) {
	for i, one := range names {
		switch {
		case i == 0:
		case i == len(names)-1:
			words = append(words, Piece{Text: last})
		default:
			words = append(words, Piece{Text: ", "})
		}
		words = append(words, Piece{Text: one, Strong: true})
	}
	return words
}
