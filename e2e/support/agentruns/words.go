package agentruns

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// What was said, word for word, from the lines that "claude -p --output-format stream-json" prints.

// Spoke is what one turn of the agent was.
type Spoke struct {
	Words   string // what it said and called, and what each tool answered
	Session string // to go on with
	Model   string
	Tools   []string // all that it could call
	Servers []string // all that it was led to
}

// block is a piece of a message, of the agent or of a tool.
type block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"is_error"`
}

// Hear reads a turn. It fails where the agent did not come to an end by itself.
func Hear(lines []byte) (Spoke, error) {
	var out Spoke
	var words strings.Builder
	ended := errors.New("the agent never came to an end")
	for line := range strings.Lines(string(lines)) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var one struct {
			Type, Subtype, Model string
			Session              string                            `json:"session_id"`
			Tools                []string                          `json:"tools"`
			Servers              []struct{ Name string }           `json:"mcp_servers"`
			IsError              bool                              `json:"is_error"`
			Result               string                            `json:"result"`
			Message              struct{ Content json.RawMessage } `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			return out, fmt.Errorf("a line that is no JSON: %w", err)
		}
		switch one.Type {
		case "system":
			if one.Subtype != "init" {
				continue
			}
			out.Session, out.Model, out.Tools = one.Session, one.Model, one.Tools
			for _, server := range one.Servers {
				out.Servers = append(out.Servers, server.Name)
			}
		case "assistant", "user":
			for _, b := range blocks(one.Message.Content) {
				switch b.Type {
				case "text":
					fmt.Fprintf(&words, "**%s:** %s\n\n", map[string]string{"assistant": "The agent", "user": "To the agent"}[one.Type], b.Text)
				case "tool_use":
					_, name, _ := strings.Cut(strings.TrimPrefix(b.Name, "mcp__"), "__")
					fmt.Fprintf(&words, "**It calls** `%s` with\n\n%s\n\n", name, quoted(string(b.Input)))
				case "tool_result":
					var said strings.Builder
					for _, part := range blocks(b.Content) {
						said.WriteString(part.Text)
					}
					fmt.Fprintf(&words, "**%s**\n\n%s\n\n", map[bool]string{false: "The answer is", true: "It is refused"}[b.IsError], quoted(said.String()))
				}
			}
		case "result":
			ended = nil
			if one.IsError || one.Subtype != "success" {
				ended = fmt.Errorf("the agent ended with %q: %s", one.Subtype, one.Result)
			}
		}
	}
	out.Words = words.String()
	return out, ended
}

// blocks are the pieces of a content, which is a text alone at times.
func blocks(raw json.RawMessage) (all []block) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []block{{Type: "text", Text: text}}
	}
	_ = json.Unmarshal(raw, &all) // of another shape: nothing that is said
	return all
}

// quoted is a text as a block of code, whatever fences are in it.
func quoted(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + strings.TrimSpace(text) + "\n" + fence
}

// OnlyOurs is why the agent could do more than call the tools of this server: nil where it could not.
func (s Spoke) OnlyOurs(server string) error {
	var others []string
	for _, tool := range s.Tools {
		if !strings.HasPrefix(tool, "mcp__"+server+"__") {
			others = append(others, tool)
		}
	}
	for _, one := range s.Servers {
		if one != server {
			others = append(others, one)
		}
	}
	switch {
	case len(others) > 0:
		return fmt.Errorf("the agent also has %q", others)
	case len(s.Tools) == 0:
		return errors.New("the agent has no tools")
	}
	return nil
}

var (
	anAddress = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+\.)+[A-Za-z]{2,}`)
	madeUp    = regexp.MustCompile(`(?i)[@.](example|example\.(com|net|org))$`)
	aToken    = regexp.MustCompile(`(?i)(Bearer )[A-Za-z0-9._~+/-]+=*`)
	aPath     = regexp.MustCompile(`(^|[^A-Za-z0-9.])(/Users|/home|/private|/var/folders|/tmp|/root)(/[^\s"'` + "`" + `\\)]*)`)
)

// Clean is a text without anything of this computer or of who is at it: the secrets and names that are
// handed to it, each path of a home or of a temporary folder, and every email address that is not made up.
func Clean(text string, secrets map[string]string) string {
	text = aPath.ReplaceAllString(text, "$1[a path]") // before the names, which are in them
	for secret, name := range secrets {
		if secret != "" {
			text = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(secret)).ReplaceAllLiteralString(text, "["+name+"]")
		}
	}
	text = aToken.ReplaceAllString(text, "$1[a token]")
	return anAddress.ReplaceAllStringFunc(text, func(one string) string {
		if madeUp.MatchString(one) {
			return one
		}
		return "[an address]"
	})
}
