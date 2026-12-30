// Package skills holds the ready-made jobs for a person's own agent, each a text that it reads
// (planning/specs/tags-and-agents.md R8). The program gives them as they are.
package skills

import "embed"

//go:embed *.md
var files embed.FS

// File is the whole of the skill kept in the file of this name, and false for any other name.
func File(name string) ([]byte, bool) {
	text, err := files.ReadFile(name)
	return text, err == nil
}
