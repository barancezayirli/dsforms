package cli

// "formward tell <file>": a text of whoever runs the service to the owners.

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

const usageOfTell = "Usage: formward tell <file> [plan=<plan>]"

// tell notes the text of a file, whose first line is the subject, with an empty line after it.
// The service that runs sends it.
func (c command) tell(dir string, args []string) int {
	if len(args) < 1 || len(args) > 2 {
		return c.fail(usageOfTell)
	}
	plan := ""
	if len(args) == 2 {
		p, ok := strings.CutPrefix(args[1], "plan=")
		if !ok || p == "" {
			return c.fail(usageOfTell)
		}
		plan = p
	}
	subject, text, problem := toTell(args[0])
	if problem != "" {
		return c.fail("Error: %s", problem)
	}
	return c.onMain(dir, func(m *service.Main) int {
		unreached := 0
		people, already, err := m.Tell(service.Telling{Subject: subject, Text: text, Plan: plan, Unreached: &unreached})
		if err != nil {
			return c.refused(err)
		}
		who := sender.Counted(people, "person", "people")
		if already {
			fmt.Fprintf(c.out, "This text was noted already. It is for %s, and who has it gets no second one.\n", who)
			if unreached > 0 {
				fmt.Fprintf(c.out, "%s could not be told: the mail server refused the address.\n", sender.Count(unreached))
			}
			return 0
		}
		fmt.Fprintf(c.out, "Noted for %s: the service sends it within a minute.\n", who)
		return 0
	})
}

// toTell reads the subject and the text of a file, or says what is wrong with it.
func toTell(file string) (subject, text, problem string) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", "", err.Error()
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return "", "", "the file is no text"
	}
	all := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n")
	subject, rest, _ := strings.Cut(all, "\n")
	empty, text, _ := strings.Cut(rest, "\n")
	subject, text = strings.TrimSpace(subject), strings.TrimSpace(text)
	switch {
	case subject == "":
		return "", "", "the first line is the subject, and is empty"
	case strings.TrimSpace(empty) != "":
		return "", "", "after the subject comes an empty line, and then the text"
	case text == "":
		return "", "", "there is no text after the subject"
	}
	return subject, text, ""
}
