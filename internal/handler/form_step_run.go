package handler

import (
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// "Run it for" on the page of a step: every message, or those with a tag. The part run-for shows
// it, on the page of each kind that sends something and on that of Twenty.

// runFor is what the part shows.
type runFor struct {
	Tagged    bool
	Tag       string // what stands in the field
	Used      string // the tags of the form
	Error     string
	Autofocus bool
}

const usedOnThisForm = "Used on this form: "

// mostUsedNamed is how many tags stand under the field, the most used first. The field takes any.
const mostUsedNamed = 12

// runsFor is the part as a step stands, with the tags that the form has. Where those can't be read
// the page says that it is not whole.
func (h *AdminHandler) runsFor(data *PageData, form, tag string) runFor {
	run := runFor{Tagged: tag != "", Tag: tag}
	counts, _, err := h.Store.TagCounts(form)
	all := len(counts)
	if err == nil && all > mostUsedNamed {
		all, err = h.Store.HowManyTags(form)
		counts = counts[:mostUsedNamed]
	}
	if err != nil {
		log.Printf("steps: the tags of %s: %v", logline.ID(form), err)
		data.Degraded = true
		return run
	}
	names := make([]string, len(counts))
	for i, one := range counts {
		names[i] = one.Name
	}
	if len(names) > 0 {
		named := strings.Join(names, ", ")
		if others := all - len(names); others > 0 {
			named += fmt.Sprintf(" and %d more", others)
		}
		run.Used = usedOnThisForm + named + "."
	}
	return run
}

// sent takes what was sent with the page, and gives the key of the tag, or what is wrong. A post
// without these fields is for every message. changed says that it is not what is stored.
func (run *runFor) sent(r *http.Request, stored store.Step) (tag string, wrong []setup.Mistake, changed bool) {
	run.Tagged, run.Tag = r.PostFormValue("run_for") == "tag", r.PostFormValue("tag")
	tag, wrong = setup.RunFor(run.Tagged, run.Tag)
	return tag, wrong, len(wrong) > 0 && stored.ID != "" || len(wrong) == 0 && tag != stored.OnlyTag
}

// refused shows what is wrong at the field, which is typed in next where nothing before it is.
func (run *runFor) refused(wrong []setup.Mistake, first bool) {
	for _, one := range wrong {
		run.Error, run.Used, run.Autofocus = one.Text, "", first
	}
}
