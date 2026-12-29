package hosted

import (
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// featureWords is how the pages of a plan call one feature of it.
type featureWords struct {
	line         string // in the list of what a plan has
	given, taken string // in what was agreed beside it
	icon, stops  string // and in what stops with another plan
	says         string
	lost         string // in a sentence that names what stops; "" for one with words of its own
}

var features = map[plan.Feature]featureWords{
	plan.Agents:  {"Agents", "agents", "no agents", "robot", "Agents stop", "Agents can no longer connect.", "agents"},
	plan.Twenty:  {"Twenty", "Twenty", "no Twenty", "paper-plane-tilt", "Twenty stops", "People are no longer sent to Twenty.", "Twenty"},
	plan.Freebie: {"Freebie", "a freebie", "no freebie", "package", "Freebie stops", "No freebie is given any more.", "the freebie"},
	plan.OwnName: {"Without the Formward name", "“Without the Formward name”", "no “Without the Formward name”",
		"paint-brush", "The Formward name shows again", "It can no longer be taken off.", ""},
}

// goesWith is what has has and then has not: email and each feature, as a sentence names them, and
// whether the Formward name, which could be taken off, shows again.
func goesWith(has, then plan.InForce) (what []string, nameShows bool) {
	if has.Emails > 0 && then.Emails == 0 {
		what = append(what, "email")
	}
	for _, f := range plan.AllFeatures {
		switch {
		case !has.Has(f) || then.Has(f):
		case f == plan.OwnName:
			nameShows = true
		default:
			what = append(what, features[f].lost)
		}
	}
	return what, nameShows
}

// stopSaid is "email stops", or "email and Twenty stop". "" for nothing.
func stopSaid(what []string) string {
	verb := " stops"
	switch {
	case len(what) == 0:
		return ""
	case len(what) > 1 || what[0] == features[plan.Agents].lost:
		verb = " stop"
	}
	return sqlfile.List(what) + verb
}

// andStopSaid follows the plan that somebody goes to.
func andStopSaid(what []string) string {
	if len(what) == 0 {
		return ""
	}
	return " and " + stopSaid(what)
}

// thenStops follows the plan that somebody goes to. Where only extras stop it is as drawn,
// " and Email stops". With anything of the plan it is a sentence of its own, without its full
// stop: ". Email stops". "" where nothing is lost. An extra keeps the name that its owner typed.
func thenStops(extras, what []string, nameShows bool) string {
	if len(what) == 0 && !nameShows {
		return andStopSaid(extras)
	}
	said := stopSaid(append(slices.Clone(extras), what...))
	if nameShows {
		if said != "" {
			said += ", and "
		}
		said += "the Formward name shows again"
	}
	if len(extras) == 0 { // the first word is ours
		said = strings.ToUpper(said[:1]) + said[1:]
	}
	return ". " + said
}
