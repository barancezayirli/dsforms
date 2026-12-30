package handler

import (
	"log"
	"mime"
	"net/http"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/skills"
	"github.com/go-chi/chi/v5"
)

// The page of the ready-made skills and their files. It stands with the tokens' handler, which
// knows whether agents are on and whether the plan has them.

// drawnSkill is a skill as its card says it. asks is what a person has to be allowed for their
// agent to do the job: the permissions at the start of the text ask no more.
type drawnSkill struct {
	Title, Icon, Says, file string
	asks                    roles.Action
}

var drawnSkills = []drawnSkill{
	{"Spam that learns", "shield-check", "Looks through your quarantine, suggests block rules and says why. It adds only the ones you agree to.", "spam-that-learns.md", roles.Rules},
	{"Sort by intent", "list-numbers", "Tags each new message, such as sales lead or support, so an action can follow.", "sort-by-intent.md", roles.Mark},
	{"Build a form", "plus-circle", "Say what you need, and get the form with its actions and freebie.", "build-a-form.md", roles.Forms},
}

// skillCard is one of them for whoever looks: Takes, they are offered the file at To, and
// OthersOnly, it could be taken here but their agent could not do it.
type skillCard struct {
	drawnSkill
	To                string
	Takes, OthersOnly bool
}

type skillsData struct {
	PageData
	Skills []skillCard
	// Off is the notice of agents that are switched off, and Box that of a plan without them.
	Off map[string]any
	Box limitBox
	// How says that the three steps stand below, and Approves that an app can ask to be let in.
	How, Approves bool
	// Ask is what step 3 has a person say to their agent: a job that it can do for them.
	Ask string
}

// SkillsPage renders the cards. Where no agent would get in, no card offers its file.
func (h *TokensHandler) SkillsPage(w http.ResponseWriter, r *http.Request) {
	data := skillsData{PageData: h.Shell(w, r, "Agent skills", "skills"), Approves: h.OAuthEnabled}
	box, err := agentsBox(h.Of, h.Can(r, roles.ChangePlan))
	if err != nil {
		log.Printf("skills: the plan: %v", err)
		data.Degraded = true
	}
	data.Box = box
	switch {
	case h.MCPEnabled:
	case h.Hosted:
		data.Off = map[string]any{"Kind": "info", "Icon": "warning", "Text": "Agents are switched off just now."}
	default:
		data.Off = map[string]any{"Kind": "info", "Icon": "warning", "Words": []Piece{
			{Text: "Agents are switched off on this server. Set "}, {Text: "MCP_ENABLED=true", Code: true}, {Text: " first."}}}
	}
	data.Ask = "Go through my quarantine."
	if !h.Can(r, roles.Rules) {
		data.Ask = "Sort my new messages."
	}
	open := h.MCPEnabled && box == nil && err == nil
	data.How = open
	for _, one := range drawnSkills {
		may := h.Can(r, one.asks)
		data.Skills = append(data.Skills, skillCard{drawnSkill: one, To: h.Root + "/admin/skills/" + one.file,
			Takes: open && may, OthersOnly: open && !may})
	}
	h.Render(w, "skills.html", data)
}

// SkillFile gives the text of a skill as a file, the same to everybody.
func (h *TokensHandler) SkillFile(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "file")
	text, ok := skills.File(name)
	if !ok {
		h.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	if _, err := w.Write(text); err != nil {
		log.Printf("skills: sending a file: %v", err) // the browser has gone
	}
}
