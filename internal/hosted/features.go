package hosted

import "github.com/barancezayirli/formward/internal/plan"

// featureWords is how the pages of a plan call one feature of it.
type featureWords struct {
	line         string // in the list of what a plan has
	given, taken string // in what was agreed beside it
	icon, stops  string // and in what stops with another plan
	says         string
}

var features = map[plan.Feature]featureWords{
	plan.Agents:  {"Agents", "agents", "no agents", "robot", "Agents stop", "Agents can no longer connect."},
	plan.Twenty:  {"Twenty", "Twenty", "no Twenty", "paper-plane-tilt", "Twenty stops", "People are no longer sent to Twenty."},
	plan.Freebie: {"Freebie", "a freebie", "no freebie", "package", "Freebie stops", "No freebie is given any more."},
	plan.OwnName: {"Without the Formward name", "“Without the Formward name”", "no “Without the Formward name”",
		"paint-brush", "The Formward name shows again", "It can no longer be taken off."},
}
