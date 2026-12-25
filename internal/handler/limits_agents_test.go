package handler

import "testing"

// planned is a plan of agents that says what it is told to.
type planned struct {
	in     bool
	owners []string
}

func (p planned) Agents() (bool, More, error) {
	return p.in, More{Organization: "Boxworks", Contact: "hello@forms.example", Owners: p.owners}, nil
}

// TestTheBoxOfAPlanWithoutAgents: it is the part of a notice, with a title. Whoever can change
// the plan has one button, and anybody else is told whom to ask, and no address.
func TestTheBoxOfAPlanWithoutAgents(t *testing.T) { // ORG-AC26
	t.Parallel()
	const does = "let an agent read, sort and set up your forms."
	for what, c := range map[string]struct {
		owners  []string
		changes bool
		asks    string
	}{
		"an owner":     {[]string{"ada@example.com"}, true, ""},
		"one owner":    {[]string{"ada@example.com"}, false, "Ask ada@example.com, the owner, for more."},
		"two owners":   {[]string{"ada@example.com", "ben@example.com"}, false, "Ask ada@example.com or ben@example.com, an owner, for more."},
		"three owners": {[]string{"a@example.com", "b@example.com", "c@example.com"}, false, "Ask a@example.com, b@example.com or c@example.com, an owner, for more."},
		"five owners": {[]string{"a@example.com", "b@example.com", "c@example.com", "d@example.com", "e@example.com"}, false,
			"Ask a@example.com, b@example.com, c@example.com and 2 more, an owner, for more."},
	} {
		box, err := agentsBox(planned{owners: c.owners}, c.changes)
		if err != nil {
			t.Fatal(err)
		}
		asksRightly(t, "ORG-AC26 "+what, box, c.changes, "Boxworks", "Agents are not in your plan", does, c.asks)
	}
	for what, plan := range map[string]AgentsPlan{"an install": nil, "a plan with agents": planned{in: true}} {
		if box, err := agentsBox(plan, true); box != nil || err != nil {
			t.Errorf("ORG-AC26 %s has the box %v, %v", what, box, err)
		}
	}
}
