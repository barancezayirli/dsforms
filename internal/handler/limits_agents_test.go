package handler

import (
	"regexp"
	"strings"
	"testing"
)

// planned is a plan of agents that says what it is told to.
type planned struct {
	in     bool
	owners []string
}

func (p planned) Agents() (bool, More, error) {
	return p.in, More{Contact: "hello@forms.example", Owners: p.owners}, nil
}

// TestTheBoxOfAPlanWithoutAgents: it is the part of a notice, with a title. Whoever can change
// the plan has one button, and anybody else is told whom to ask, and no address.
func TestTheBoxOfAPlanWithoutAgents(t *testing.T) { // ORG-AC26
	t.Parallel()
	const does = " to let an agent read, sort and set up your forms."
	for what, c := range map[string]struct {
		owners  []string
		changes bool
		says    string
	}{
		"an owner":   {[]string{"ada@example.com"}, true, "Upgrade" + does},
		"one owner":  {[]string{"ada@example.com"}, false, "Ask ada@example.com, the owner, to upgrade" + does},
		"two owners": {[]string{"ada@example.com", "ben@example.com"}, false, "Ask ada@example.com or ben@example.com, an owner, to upgrade" + does},
	} {
		box, err := agentsBox(planned{owners: c.owners}, c.changes)
		if err != nil {
			t.Fatal(err)
		}
		var page strings.Builder
		if err := allTemplates(t)["tokens.html"].ExecuteTemplate(&page, "notice", box); err != nil {
			t.Fatalf("ORG-AC26 %s: the box is not drawn by the part of a notice: %v", what, err)
		}
		text := strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(page.String(), " ")), " ")
		text = strings.NewReplacer(" ,", ",").Replace(text)
		for _, want := range []string{"Agents are not in your plan", c.says} {
			if !strings.Contains(text, want) {
				t.Errorf("ORG-AC26 %s is not told %q, but %q", what, want, text)
			}
		}
		if links := strings.Count(page.String(), "<a "); !c.changes {
			if links > 0 || strings.Contains(page.String(), "hello@forms.example") || strings.Contains(text, "Ask us for more") {
				t.Errorf("ORG-AC26 %s: the box leads somebody who can't change the plan on: %s", what, page.String())
			}
		} else if n := strings.Count(page.String(), `<a class="btn btn-primary" href="mailto:hello@forms.example"`); n != 1 || links != 1 || !strings.Contains(text, "Ask us for more") {
			t.Errorf("ORG-AC26 %s: the box has %d such buttons: %s", what, n, page.String())
		}
	}
	for what, plan := range map[string]AgentsPlan{"an install": nil, "a plan with agents": planned{in: true}} {
		if box, err := agentsBox(plan, true); box != nil || err != nil {
			t.Errorf("ORG-AC26 %s has the box %v, %v", what, box, err)
		}
	}
}
