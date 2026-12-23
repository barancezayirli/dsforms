package main

import (
	"regexp"
	"testing"
)

// What an owner or a visitor notices after the upgrade and nobody told them, each in
// one paragraph of "What looks different" (GRD-R9, and what the end of phase 1 found).
func TestTheGuideNamesWhatFormsAndProxiesDoDifferently(t *testing.T) { // S5, GRD-R9
	t.Parallel()
	different, at := partOf(contentOf(t, guideFile), regexp.MustCompile(`(?i)\bdifferent\b`))
	if at < 0 {
		t.Fatal("S5 the guide has no part about what looks different")
	}
	const taken = `(?i)\b(?:arrives?|accepted|accepts?|taken|takes?|goes through|gets? through|received)\b`
	for what, patterns := range map[string][]string{
		"that a form's post with files is taken, and that the files are not kept": {
			`(?i)\bfiles?\b`, `(?i)\bforms?\b`, taken,
			`(?i)\b(?:not|never) (?:be )?(?:kept|stored|saved)\b|\b(?:does not|doesn't|never) (?:keep|store|save)\b|\b(?:dropped|thrown away|left out)\b`,
		},
		"that a message with the email field left empty is taken": {`(?i)\bemail\b`, `(?i)\b(?:empty|blank)\b`, taken},
		"that fewer ordinary names are held as random letters": {
			`(?i)\brandom letters\b`, `(?i)\bnames?\b`, `(?i)\b(?:fewer|less|no longer|not)\b`, `(?i)\b(?:held|holds?|quarantine)\b`,
		},
		"which page a visitor gets where a form was deleted": {`(?i)\bdeleted\b`, `(?i)\bform\b`, `(?i)\bvisitors?\b`, `(?i)\bpage\b`},
		"that SMTP_FROM=DSForms <...> keeps the old name as the sender until it is changed": {
			"`SMTP_FROM=DSForms <[^`]*`", `(?i)\b(?:until|unless)\b`, `(?i)\bchanged?\b`,
		},
		"that nginx needs client_max_body_size for backups and files over 1 MB": {
			`\bnginx\b`, "`client_max_body_size[^`]*`", `(?i)\bbackups?\b`, `(?i)\bfiles?\b`, `\b1 MB\b`,
		},
	} {
		matches(t, different, "S5", what, patterns...)
	}
}

// What the guides say of the last changes of phase 1, each in one paragraph.
func TestTheGuidesSayWhatChangedLast(t *testing.T) { // L2, M4, M6, GRD-R9
	t.Parallel()
	different, at := partOf(contentOf(t, guideFile), regexp.MustCompile(`(?i)\bdifferent\b`))
	if at < 0 {
		t.Fatal("the guide has no part about what looks different")
	}
	const eight, zone = `(?i)\b0?8:00\b|\b8 (?:am\b|a\.m\.|in the morning\b)`, `(?i)\btime zone\b`
	waitlists, operations := contentOf(t, "docs/waitlists.md"), contentOf(t, "docs/operations.md")
	for _, says := range []struct {
		where, text, item, what string
		patterns                []string
	}{
		{guideFile, different, "L2", "that who joins a waitlist again in other capitals is on it already", []string{`(?i)\bwaitlist`, `(?i)\bcapital`, `(?i)\b(?:already|again|once|same)\b`}},
		{guideFile, different, "L2", "that a waitlist with both spellings keeps both", []string{`(?i)\b(?:wait)?lists?\b`, `(?i)\b(?:both|two|twice)\b`, `(?i)\b(?:stays?|keeps?|kept|not (?:merged|removed)|nothing is (?:merged|removed))\b`}},
		{guideFile, different, "M4", "that `{{name}}` also takes a field called `full_name`", []string{`\{\{name\}\}`, `\bfull_name\b`}},
		{guideFile, different, "M6", "when the daily email goes out", []string{`(?i)\b(?:daily|every day|each day|once a day)\b`, eight, zone}},
		{guideFile, different, "QA", "that an agent's search lists the newest first", []string{`(?i)\b(?:agent|assistant|MCP)\b`, `(?i)\bsearch`, `(?i)\bnewest\b`}},
		{"docs/waitlists.md", waitlists, "L2", "that another spelling in capitals is the same person", []string{`(?i)\bcapital`, `(?i)\b(?:already|position|same)\b`}},
		{"docs/waitlists.md", waitlists, "M4", "which fields `{{name}}` is taken from", []string{`\{\{name\}\}`, `\bfull_name\b`}},
		{"docs/operations.md", operations, "M6", "when the daily email goes out", []string{`(?i)\b(?:daily|every day|each day|once a day)\b`, eight, zone}},
	} {
		matches(t, says.text, says.item+" "+says.where+":", says.what, says.patterns...)
	}
}
