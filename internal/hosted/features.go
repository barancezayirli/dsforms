package hosted

import (
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// featureWords is how the pages of a plan call one feature of it.
type featureWords struct {
	line         string // in the list of what a plan has
	given, taken string // in what was agreed beside it
	icon, stops  string // and in what stops with another plan
	says         string
	lost         string // in a sentence that names what stops
}

var features = map[plan.Feature]featureWords{
	plan.Agents:  {"Agents", "agents", "no agents", "robot", "Agents stop", "Agents can no longer connect.", "agents"},
	plan.Twenty:  {"Twenty", "Twenty", "no Twenty", "paper-plane-tilt", "Twenty stops", "People are no longer sent to Twenty.", "Twenty"},
	plan.Freebie: {"Freebie", "a freebie", "no freebie", "package", "Freebie stops", "No freebie is given any more.", "the freebie"},
	plan.OwnName: {"Without the Formward name", "“Without the Formward name”", "no “Without the Formward name”",
		"paint-brush", "The Formward name shows again", "It can no longer be taken off.", "taking off the Formward name"},
}

// lostNames are what has has and then has not, as a sentence names it: email and each feature.
func lostNames(has, then plan.InForce) (out []string) {
	if has.Emails > 0 && then.Emails == 0 {
		out = append(out, "email")
	}
	for _, f := range plan.AllFeatures {
		if has.Has(f) && !then.Has(f) {
			out = append(out, features[f].lost)
		}
	}
	return out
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
