package handler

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
	Contact string   // the address an owner writes to
	Owners  []string // the emails of those who can change the plan
}

// limitBox is what the part "limit" of parts.html shows: what is not in the plan, and whom
// to ask. It has one button.
type limitBox struct {
	Icon, Title string
	// Text is the sentence, and Words go on after it: names are set apart.
	Text     string
	Words    []Piece
	Link     string
	LinkText string
}

// agentsBox is the box for whoever may, or may not, change the plan, and nil where the plan
// has agents. A nil plan is an install's, which has them.
func agentsBox(plan AgentsPlan, changesThePlan bool) (*limitBox, error) {
	if plan == nil {
		return nil, nil
	}
	in, more, err := plan.Agents()
	if err != nil || in {
		return nil, err
	}
	const does = " to let an agent read, sort and set up your forms."
	box := &limitBox{Icon: "robot", Title: "Agents are not in your plan", Link: "mailto:" + more.Contact, LinkText: "Ask us for more"}
	switch {
	case changesThePlan || len(more.Owners) == 0:
		box.Text = "Upgrade" + does
	default:
		who := ", the owner,"
		if len(more.Owners) > 1 {
			who = ", an owner,"
		}
		box.Text = "Ask "
		box.Words = append(named(more.Owners, " or "), Piece{Text: who + " to upgrade" + does})
	}
	return box, nil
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
