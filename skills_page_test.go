package main

import (
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/roles"
)

// The page of the three skills (T55 of phase 5; tags-and-agents.md R8 and AC12; planning/design/batch-4, settings.skills).
// What stands in a skill is in skills_words_test.go, and what only a browser shows in e2e/skills.spec.ts.
//
// The page has nothing that is not drawn, so no text of a skill stands on it: the button copies the file that "Download"
// gives, from the same address, which it names in data-copy-file.

const (
	theSkillsAt = "/admin/skills"
	copySkill   = "Copy for Claude"
	takeSkill   = "Download"
	howToAdd    = "How to add one"
	// addIt is not as it is drawn: agents keep a skill in different places, and the guide says how for one of them.
	addIt       = "Paste it into your agent, or add the file as a skill."
	goThrough   = `"Go through my quarantine."`
	sortNew     = `"Sort my new messages."`
	switchedOff = "Agents are switched off on this server. Set MCP_ENABLED=true first."
)

// drawnSkills are the cards in their order, each with its title, its file and what it says.
var drawnSkills = []struct{ title, file, says string }{
	{"Spam that learns", "spam-that-learns.md", "Looks through your quarantine, suggests block rules and says why. It adds only the ones you agree to."},
	{"Sort by intent", "sort-by-intent.md", "Tags each new message, such as sales lead or support, so an action can follow."},
	{"Build a form", "build-a-form.md", "Say what you need, and get the form with its actions and freebie."},
}

var cardBegins = regexp.MustCompile(`<(?:div|li|section|article)[^>]*\bclass="card[ "][^>]*>`)

// skillCard is the card with this title.
func skillCard(t *testing.T, a answer, title string) answer {
	t.Helper()
	for _, at := range cardBegins.FindAllStringIndex(a.body, -1) {
		if card, _ := block(piece(a, "", a.body[at[0]:]), "the card "+title, cardBegins); strings.HasPrefix(strings.TrimSpace(card.words), title) {
			return card
		}
	}
	t.Fatalf("TAG-AC12 %s has no card %q: %.900s", a.path, title, mainOf(a).words)
	return answer{}
}

// givesIt fails unless a card has what is drawn and no more: what its skill does, a button that copies the file and a link
// that gives it, both from one address.
func givesIt(t *testing.T, v *visitor, a answer, title, file string) {
	t.Helper()
	want, card := contentOf(t, "skills/"+file), skillCard(t, a, title)
	at := slices.IndexFunc(drawnSkills, func(one struct{ title, file, says string }) bool { return one.title == title })
	if says := strings.Join([]string{title, drawnSkills[at].says, copySkill, takeSkill}, " "); card.reads() != says {
		t.Errorf("settings.skills.on the card %q says %q, want what is drawn alone, %q", title, card.reads(), says)
	}
	if strings.Contains(a.body, "license: AGPL") {
		t.Errorf("settings.skills.on %s carries the text of a skill", a.path)
	}
	to := hrefs(card, takeSkill)
	if len(to) != 1 {
		t.Fatalf("settings.skills.on the card %q leads %d times to its file, want once", title, len(to))
	}
	if !slices.ContainsFunc(card.elements, func(el element) bool { return el.name == "button" && el.attr("data-copy-file") == to[0] }) {
		t.Errorf("TAG-AC12 no button of the card %q copies what %s gives", title, to[0])
	}
	got := must(t, v.get(to[0]), http.StatusOK)
	if got.body != want {
		t.Errorf("TAG-AC12 the file of %q is not that of the repository: %.200q", title, got.body)
	}
	if kind := got.header.Get("Content-Type"); kind != "text/markdown; charset=utf-8" {
		t.Errorf("TAG-AC12 the file of %q is sent as %q", title, kind)
	}
	if how, with, err := mime.ParseMediaType(got.header.Get("Content-Disposition")); err != nil || how != "attachment" || with["filename"] != file {
		t.Errorf("TAG-AC12 the file of %q comes as %q, want it saved as %s", title, got.header.Get("Content-Disposition"), file)
	}
}

// givesNone fails when there is a way to a skill in a part of the page.
func givesNone(t *testing.T, item string, a answer) {
	t.Helper()
	if buttons, links := buttonsOf(a), hrefs(a, takeSkill); slices.Contains(buttons, copySkill) || len(links) > 0 || strings.Contains(a.body, "data-copy-file") {
		t.Errorf("%s %s gives a skill: the buttons %q, the files %q", item, a.path, buttons, links)
	}
}

// oneAfterAnother fails unless a page says all of these, each somewhere after the one before.
func oneAfterAnother(t *testing.T, item string, a answer, says ...string) {
	t.Helper()
	at, all := 0, a.reads()
	for _, one := range says {
		next := strings.Index(all[at:], one)
		if next < 0 {
			t.Fatalf("%s %s does not say %q after what stands before it: %.900s", item, a.path, one, all)
		}
		at += next + len(one)
	}
}

// saysWhatEachDoes fails unless the three stand there as they are drawn, in their order.
func saysWhatEachDoes(t *testing.T, a answer) {
	t.Helper()
	var says []string
	for _, one := range drawnSkills {
		says = append(says, one.title+" "+one.says)
	}
	oneAfterAnother(t, "settings.skills", mainOf(a), says...)
	mainOf(a).saysAll(t, "settings.skills", "Agent skills", "Ready-made jobs for your own agent. They use your access token.")
	if n := mainHeadings(a); n != 1 {
		t.Errorf("settings.skills the page has %d main headings, want one", n)
	}
}

// TestThePageOfTheSkillsGivesEachWhole: as it is drawn, with what somebody copies and what is downloaded one and the same.
func TestThePageOfTheSkillsGivesEachWhole(t *testing.T) { // TAG-AC12, TAG-R8, settings.skills.on
	t.Parallel()
	home, _ := oauthRouter(t, site, true)
	h := theService(t, withApps)
	for where, v := range map[string]*visitor{"an install": admin(t, home), "the service": h.as(h.ada, h.acme)} {
		t.Run(where, func(t *testing.T) {
			a := must(t, v.get(v.root+theSkillsAt), http.StatusOK)
			saysWhatEachDoes(t, a)
			for _, one := range drawnSkills {
				givesIt(t, v, a, one.title, one.file)
			}
			oneAfterAnother(t, "settings.skills.on", mainOf(a), howToAdd, "Give it access", "Make a token, or connect your agent and approve it.",
				"Add the skill", addIt, "Ask for it", goThrough)
			mainOf(a).saysNone(t, "settings.skills.on", "MCP_ENABLED", "switched off", notInPlan)
			if on := slices.IndexFunc(a.elements, func(el element) bool {
				return el.attr("href") == v.root+theSkillsAt && slices.Contains(strings.Fields(el.attr("class")), "on")
			}); on < 0 {
				t.Errorf("settings.skills the place in the menu is not marked as the open one")
			}
		})
	}
}

// TestWhereNoAppCanAskToBeLetInOnlyATokenGivesAccess: the page sends nobody to approve an app that can't ask.
func TestWhereNoAppCanAskToBeLetInOnlyATokenGivesAccess(t *testing.T) { // TAG-R8, settings.skills.on
	t.Parallel()
	r, _ := oauthRouter(t, site, false)
	v := admin(t, r)
	page := mainOf(must(t, v.get(theSkillsAt), http.StatusOK))
	page.saysAll(t, "settings.skills.on", howToAdd, "Make a token")
	page.saysNone(t, "TAG-R8", "approve")
}

// TestWithAgentsSwitchedOffThePageSaysSoAndWhatToDo: whoever runs an install sets it, and nobody on the service can.
func TestWithAgentsSwitchedOffThePageSaysSoAndWhatToDo(t *testing.T) { // TAG-R8, settings.skills.off
	t.Parallel()
	r, _ := testRouterWith(t, func(d *serverDeps) { d.cfg.MCPEnabled = false })
	v := admin(t, r)
	a := must(t, v.get(theSkillsAt), http.StatusOK)
	saysWhatEachDoes(t, a)
	notice(t, a, switchedOff)
	givesNone(t, "settings.skills.off", mainOf(a))
	mainOf(a).saysNone(t, "settings.skills.off", howToAdd)

	h := theService(t, nil)
	a = h.as(h.ada, h.acme).at("/skills")
	saysWhatEachDoes(t, a)
	notice(t, a, "Agents are switched off just now")
	givesNone(t, "settings.skills.off", mainOf(a))
	mainOf(a).saysNone(t, "settings.skills.off", howToAdd, "MCP_ENABLED", "server")
}

// TestThePageOfTheSkillsWithoutAgentsInThePlan: it says so and whom to ask, and gives nothing that would not work.
func TestThePageOfTheSkillsWithoutAgentsInThePlan(t *testing.T) { // TAG-R8, ORG-AC26
	t.Parallel()
	h := theService(t, withAppsAndContact)
	h.agentsIn(false)
	h.everyRole(func(role roles.Role, v *visitor) {
		a := v.at("/skills")
		a.asksForMore(t, role == roles.Owner)
		saysWhatEachDoes(t, a)
		givesNone(t, "TAG-R8 as "+string(role), mainOf(a))
		mainOf(a).saysNone(t, "TAG-R8 as "+string(role), howToAdd, "MCP_ENABLED", "switched off")
	})
	h.agentsIn(true)
	ada := h.as(h.ada, h.acme)
	givesIt(t, ada, ada.at("/skills"), "Sort by intent", "sort-by-intent.md")

	// A plan that can't be read is trouble, and never "not in your plan".
	h.settled()
	if _, err := h.main.DB().Exec("ALTER TABLE plans RENAME TO zz_plans"); err != nil {
		t.Fatal(err)
	}
	a := must(t, ada.get(ada.root+theSkillsAt), http.StatusOK)
	mainOf(a).saysNone(t, "E15", notInPlan, askUs)
	if !admitsIt.MatchString(a.reads()) {
		t.Errorf("E15 the plan can't be read, and the page says nothing of it: %.700s", mainOf(a).reads())
	}
}

// admitsIt is what a page says that could not be read whole.
var admitsIt = regexp.MustCompile(`(?i)\b(can't|cannot|could not|couldn't) be (read|loaded)\b`)

// TestAMemberGetsTheSkillThatTheirAgentCanDo: adding a rule and setting up a form are for owners and admins, so the other
// two cards say who can, and offer nothing that would be refused.
func TestAMemberGetsTheSkillThatTheirAgentCanDo(t *testing.T) { // TAG-R8, TAG-R4, ORG-R9
	t.Parallel()
	h := theService(t, withApps)
	h.everyRole(func(role roles.Role, v *visitor) {
		home := v.at("")
		if places, _ := menu(home); !slices.Contains(places, "Agent skills "+v.root+theSkillsAt) {
			t.Errorf("TAG-R8 the menu of %s is %q, want the skills in it", role, places)
		}
		a := v.at("/skills")
		saysWhatEachDoes(t, a)
		job, not := goThrough, sortNew
		if role == roles.Member {
			job, not = sortNew, goThrough
		}
		oneAfterAnother(t, "TAG-R8 as "+string(role), mainOf(a), howToAdd, "Add the skill", addIt, "Ask for it", job)
		mainOf(a).saysNone(t, "TAG-R8 as "+string(role)+", what their agent is not asked for", not)
		for _, one := range drawnSkills {
			card := skillCard(t, a, one.title)
			if role != roles.Member || one.file == "sort-by-intent.md" {
				givesIt(t, v, a, one.title, one.file)
				if couldDo.MatchString(card.reads()) {
					t.Errorf("TAG-R8 %s may do %q, and reads who can: %q", role, one.title, card.reads())
				}
				continue
			}
			givesNone(t, "TAG-R8 as a member, "+one.title, card)
			if !couldDo.MatchString(card.reads()) || !regexp.MustCompile(`(?i)\bask\b`).MatchString(card.reads()) {
				t.Errorf("TAG-R8 a member's agent can't do %q, and the card says %q; want who can, and to ask them", one.title, card.reads())
			}
		}
	})
}

// TestOnlyTheSkillsAreFiles: whatever else is asked for below the page is not there, and nothing of it is said back.
func TestOnlyTheSkillsAreFiles(t *testing.T) { // TAG-R8
	t.Parallel()
	r, _ := oauthRouter(t, site, true)
	v := admin(t, r)
	must(t, v.get(theSkillsAt+"/build-a-form.md"), http.StatusOK)
	for _, not := range []string{"zz-none.md", "build-a-form", "Build-A-Form.md", "build-a-form.md.md", "..%2Fgo.mod", "..%2f..%2fgo.mod", "%2e%2e%2fLICENSE", "skills.go", ".", "%00", "build-a-form.md%00", "*.md", "%5Cbuild-a-form.md"} {
		if a := v.get(theSkillsAt + "/" + not); a.status != http.StatusNotFound || strings.Contains(a.body, "zz-none") {
			t.Errorf("TAG-R8 %s is answered %d: %.200q", not, a.status, a.body)
		}
	}
	// Nobody who is not signed in is given one.
	if a := newVisitor(t, r).get(theSkillsAt + "/build-a-form.md"); a.status != http.StatusFound && a.status != http.StatusSeeOther || !strings.Contains(a.to, "/admin/login") {
		t.Errorf("TAG-R8 without a sign-in a file is answered %d, to %q", a.status, a.to)
	}
}

// TestWhoeverHasNoAgentYetIsLedToTheSkills, beside the way to a new token.
func TestWhoeverHasNoAgentYetIsLedToTheSkills(t *testing.T) { // TAG-R8, settings.tokens.none
	t.Parallel()
	home, _ := oauthRouter(t, site, true)
	byToken, _ := testRouterWith(t, func(d *serverDeps) {
		d.cfg = config.Config{BaseURL: site, SecretKey: d.cfg.SecretKey, RateBurst: 100, RatePerMinute: 600, MCPEnabled: true}
	})
	h := theService(t, withApps)
	for where, v := range map[string]*visitor{"an install": admin(t, home), "one where no app can ask": admin(t, byToken), "the service": h.as(h.ada, h.acme)} {
		a := must(t, v.get(v.root+addToken), http.StatusOK)
		a.saysAll(t, "settings.tokens.none", "No agent has access")
		if to := hrefs(mainOf(a), "See the skills"); !slices.Equal(to, []string{v.root + theSkillsAt}) {
			t.Errorf("settings.tokens.none on %s \"See the skills\" leads to %q, want %s", where, to, v.root+theSkillsAt)
		}
	}
}

// TestTheGuideForAgentsNamesTheSkills, each by the title it has on the page, and the page; and how one is added to Claude
// Code, which wants a folder with the name of the skill and the file in it called SKILL.md.
func TestTheGuideForAgentsNamesTheSkills(t *testing.T) { // TAG-R8
	t.Parallel()
	guide := strings.Join(strings.Fields(contentOf(t, "docs/mcp.md")), " ")
	for _, says := range []string{"Agent skills", drawnSkills[0].title, drawnSkills[1].title, drawnSkills[2].title, "`SKILL.md`", "a folder with the skill's name", "skills folder"} {
		if !strings.Contains(guide, says) {
			t.Errorf("TAG-R8 docs/mcp.md does not say %q", says)
		}
	}
}
