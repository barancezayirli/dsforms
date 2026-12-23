package main

import (
	"regexp"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
)

// Whoever waits for the daily email reads in the log at what hour of which place it goes.
func TestTheStartSaysInWhichTimeZoneTheDigestGoes(t *testing.T) { // M6, C3
	t.Parallel()
	built := forAnyFolder(t)
	refused := regexp.MustCompile(`TZ\b`)
	for what, tt := range map[string]struct {
		set  []string
		says string // the zone in force
		not  string // what is set and can't be loaded
	}{
		"a zone":                {[]string{"TZ=Europe/Berlin"}, `Europe/Berlin`, ""},
		"UTC by its name":       {[]string{"TZ=UTC"}, `UTC`, ""},
		"set to nothing":        {[]string{"TZ="}, `UTC`, ""},
		"a zone that is none":   {[]string{"TZ=Europe/Berlim"}, `UTC`, `Europe/Berlim`},
		"nothing at all is set": {nil, `(?:UTC|[A-Z]\w+/[\w/+-]+|.*[+-]\d\d:?\d\d)`, ""}, // this computer's, by a name that says which
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.last = slices.Concat(mailingBy(postbox.Open(t)), []string{"DIGEST_TO=ops@example.com"}, tt.set)
			p.start(t)
			log := p.logged()
			if !regexp.MustCompile(`daily at 08:00, ` + tt.says + `(?:[ )]|$)`).MatchString(log) {
				t.Errorf("C3 the log does not say \"daily at 08:00, %s\":\n%s", tt.says, log)
			}
			if tt.not == "" && refused.MatchString(log) {
				t.Errorf("C3 nothing is wrong with TZ, and the log speaks of it:\n%s", log)
			}
			if tt.not != "" && !regexp.MustCompile(`(?m)^.*TZ\b.*`+tt.not+`.*UTC`).MatchString(log) {
				t.Errorf("C3 no line says that TZ, %s, can't be used, and that UTC is:\n%s", tt.not, log)
			}
		})
	}
}
