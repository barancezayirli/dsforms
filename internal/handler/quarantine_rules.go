package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The filter rules screen.

// filterRulesData backs the Filter rules screen.
type filterRulesData struct {
	PageData
	Block     []screen.Rule
	Allow     []screen.Rule
	Keywords  []screen.Rule
	Threshold int
	Error     string
	// Typed is the rule that was not saved, as it was typed.
	Typed screen.Rule

	// Problems are stored rules that can never fire — typically written under an
	// older normalisation. A block rule in that state fails open while looking
	// active, so the operator is told rather than left to discover it.
	Problems []screen.RuleProblem
}

// ErrorIn says which list the rule that was not saved was for: "block",
// "keyword" or "allow".
func (d filterRulesData) ErrorIn() string {
	switch {
	case d.Typed.Type == screen.TypeKeyword:
		return "keyword"
	case d.Typed.Kind == screen.KindAllow:
		return "allow"
	}
	return "block"
}

// Wrong says whether the rule that was not saved was for this list.
func (d filterRulesData) Wrong(list string) bool { return d.Error != "" && d.ErrorIn() == list }

// BlockTyped, KeywordTyped and AllowTyped are what stands in each list's fields:
// what was typed there and not saved, or nothing.
func (d filterRulesData) BlockTyped() screen.Rule {
	if d.Error != "" && d.ErrorIn() == "block" && d.Typed.Type != "" {
		return d.Typed
	}
	return screen.Rule{Type: screen.TypeEmail}
}

// KeywordTyped is the keyword that was not saved.
func (d filterRulesData) KeywordTyped() string {
	if d.ErrorIn() == "keyword" {
		return d.Typed.Value
	}
	return ""
}

// AllowTyped is the address and note that were not saved.
func (d filterRulesData) AllowTyped() screen.Rule {
	if d.ErrorIn() == "allow" {
		return d.Typed
	}
	return screen.Rule{}
}

// Dead says how many rules can never match, and what to do about them.
func (d filterRulesData) Dead() string {
	n := len(d.Problems)
	if n == 0 {
		return ""
	}
	return plural(n, "rule") + " can never match. They were saved in a form this version no longer produces, " +
		"so they are not filtering anything. Remove and re-add each one."
}

// RulesPage renders the operator's block/allow lists and custom keywords.
func (h *QuarantineHandler) RulesPage(w http.ResponseWriter, r *http.Request) {
	h.renderRules(w, r, "", screen.Rule{})
}

func (h *QuarantineHandler) renderRules(w http.ResponseWriter, r *http.Request, errMsg string, typed screen.Rule) {
	rules, err := h.Store.ListFilterRules()
	if err != nil {
		h.broke(w, fmt.Errorf("rules: list: %w", err))
		return
	}

	problems := screen.CheckRules(rules)
	if len(problems) > 0 {
		log.Printf("rules: %d rule(s) can never match; see the filter rules screen", len(problems))
	}

	data := filterRulesData{
		PageData:  h.Shell(w, r, "Filter rules", "rules"),
		Threshold: h.DefaultThreshold,
		Error:     errMsg,
		Typed:     typed,
		Problems:  problems,
	}
	for _, rule := range rules {
		// Every column is named explicitly. A rule with an unrecognised Kind used
		// to land in Block by default, which told the operator a sender was
		// blocked while filter.Match — which iterates only {KindAllow, KindBlock}
		// — never matched it. Claiming a protection that does not exist is worse
		// than omitting the row.
		switch {
		case rule.Type == screen.TypeKeyword:
			data.Keywords = append(data.Keywords, rule)
		case rule.Kind == screen.KindAllow:
			data.Allow = append(data.Allow, rule)
		case rule.Kind == screen.KindBlock:
			data.Block = append(data.Block, rule)
		default:
			log.Printf("rules: rule %s has unknown kind %q; not displayed", rule.ID, rule.Kind)
		}
	}
	h.Render(w, "rules.html", data)
}

// AddRule creates a block, allow or keyword rule. From a held message, which the
// form then names as "held", it leads back to that message.
func (h *QuarantineHandler) AddRule(w http.ResponseWriter, r *http.Request) {
	typed := screen.Rule{
		Kind:  r.PostFormValue("kind"),
		Type:  r.PostFormValue("type"),
		Value: r.PostFormValue("value"),
		Note:  r.PostFormValue("note"),
	}
	held := r.PostFormValue("held")

	_, err := h.Store.AddFilterRule(typed.Kind, typed.Type, typed.Value, typed.Note)
	kind, msg := "success", "Rule added."
	if err != nil {
		var invalid store.InvalidRuleError
		switch {
		case errors.Is(err, store.ErrRuleExists):
			msg = "That rule already exists."
		case errors.As(err, &invalid):
			kind, msg = "error", refusal(typed)
		case held == "":
			h.broke(w, err)
			return
		default:
			log.Printf("rules: add: %v", err)
			kind, msg = "error", "That rule could not be saved."
		}
		// On the page of the rules the person sees what they typed again. A
		// wrong value is the operator mistyping, so nothing is logged.
		if held == "" {
			h.renderRules(w, r, msg, typed)
			return
		}
	}
	flash.Set(w, h.SecretKey, kind, msg)
	if held != "" {
		backToMessage(w, r, held)
		return
	}
	http.Redirect(w, r, "/admin/rules", http.StatusSeeOther)
}

// refusal says in a sentence what is wrong with a rule that can't be one. The
// program's own error is for the log.
func refusal(typed screen.Rule) string {
	value := strings.Join(strings.Fields(typed.Value), " ")
	if value == "" {
		return "Type what the rule is for."
	}
	var what string
	switch {
	case typed.Kind != screen.KindBlock && typed.Kind != screen.KindAllow:
		return "That kind of rule does not exist."
	case typed.Type == screen.TypeEmail:
		what = "it is not an email address"
	case typed.Type == screen.TypeDomain:
		what = "it is not a domain such as example.com"
	case typed.Type == screen.TypeIP:
		what = "it is not an IP address"
	case typed.Type == screen.TypeCIDR:
		what = "it is not an address range such as 45.155.204.0/24"
	case typed.Type == screen.TypeKeyword:
		what = "a keyword needs at least two characters"
	default:
		return "That kind of rule does not exist."
	}
	return "A rule can't be made of " + value + ", because " + what + "."
}

// DeleteRule removes a rule.
func (h *QuarantineHandler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	removed, err := h.Store.DeleteFilterRule(id)
	switch {
	case err != nil:
		log.Printf("rules: delete %s: %v", id, err)
		flash.Set(w, h.SecretKey, "error", "That rule could not be removed.")
	case !removed:
		// Confirming a removal that did not happen leaves the operator believing
		// the filter is configured differently than it is.
		log.Printf("rules: delete %s: no such rule", id)
		flash.Set(w, h.SecretKey, "error", "That rule no longer exists.")
	default:
		flash.Set(w, h.SecretKey, "success", "Rule removed.")
	}
	http.Redirect(w, r, "/admin/rules", http.StatusSeeOther)
}
