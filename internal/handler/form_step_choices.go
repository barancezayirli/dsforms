package handler

import (
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/store"
)

// Kinds of steps whose target is picked among what there is: what a kind has to say of that
// (stepChoosing, in stepLooks), and the pages that read it.

// stepChoosing is what a kind has to choose from, and the words for it.
type stepChoosing struct {
	of func(h *AdminHandler) ([]stepChoice, error)
	// Pick stands in the field while nothing is chosen, and Missing under it when that is sent.
	Pick, Missing string
	// Gone is said on the page of a step whose own one is not there any more, GoneRow in its
	// row of the list.
	Gone, GoneRow string
	// None is said where there is nothing to choose, beside the link Make to MakeAt, which is
	// what of its address stands behind "/admin/".
	None, Make, MakeAt string
}

// stepChoice is one of those to choose from.
type stepChoice struct{ ID, Name string }

// waitlistChoices is that of "Add to a waitlist". What is not drawn: all but its page.
var waitlistChoices = stepChoosing{
	of:   (*AdminHandler).waitlists,
	Pick: "Choose a waitlist", Missing: "Choose a waitlist.",
	Gone: waitlistIsGone, GoneRow: "This waitlist is gone",
	None: "There is no waitlist yet.", Make: "Make a waitlist", MakeAt: "waitlists/new",
}

// waitlists are those a step can put people on.
func (h *AdminHandler) waitlists() ([]stepChoice, error) {
	lists, err := h.Store.ListWaitlists()
	if err != nil {
		return nil, fmt.Errorf("waitlists: %w", err)
	}
	all := make([]stepChoice, len(lists))
	for i, one := range lists {
		all[i] = stepChoice{one.ID, one.Name}
	}
	return all, nil
}

func has(all []stepChoice, id string) bool {
	return slices.ContainsFunc(all, func(c stepChoice) bool { return c.ID == id })
}

// chosenNames is, for each kind of these steps that is chosen among, the names by their ids,
// asked once however many steps have one. A kind whose names can't be read has none.
func (h *AdminHandler) chosenNames(all []store.Step, data *formEditData) map[store.StepKind]map[string]string {
	of := map[store.StepKind]map[string]string{}
	for _, step := range all {
		kind := stepLooks[step.Kind].choices
		if _, asked := of[step.Kind]; asked || kind == nil {
			continue
		}
		of[step.Kind] = nil
		choices, err := kind.of(h)
		if err != nil {
			log.Printf("form settings: %v", err)
			data.Degraded = true
			continue
		}
		names := map[string]string{}
		for _, one := range choices {
			names[one.ID] = one.Name
		}
		of[step.Kind] = names
	}
	return of
}

// chooses adds what there is to choose from to the page of a step of such a kind, and answers
// where that can't be read. stored is the target that the step has, "" for a new one.
func (h *AdminHandler) chooses(w http.ResponseWriter, data *stepFormData, stored string) bool {
	kind := stepLooks[data.Kind.Kind].choices
	if kind == nil {
		return true
	}
	choices, err := kind.of(h)
	if err != nil {
		h.Broke(w, fmt.Errorf("what a step chooses from: %w", err))
		return false
	}
	data.Choosing, data.Choices, data.Type = kind, choices, "select"
	data.Gone = stored != "" && !has(choices, stored)
	picked := strings.TrimSpace(data.Target)
	if !has(choices, picked) {
		data.Options = []map[string]any{{"Value": "", "Label": kind.Pick, "Picked": true}}
	}
	for _, c := range choices {
		data.Options = append(data.Options, map[string]any{"Value": c.ID, "Label": c.Name, "Picked": c.ID == picked})
	}
	return true
}

// chosen is what was chosen, or what is wrong with what was sent.
func (d stepFormData) chosen(typed string) (target, wrong string) {
	id := strings.TrimSpace(typed)
	switch {
	case has(d.Choices, id):
		return id, ""
	case d.Gone && id == "":
		return "", d.Choosing.Gone
	}
	return "", d.Choosing.Missing
}
