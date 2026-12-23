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
