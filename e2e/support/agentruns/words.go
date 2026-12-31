package agentruns

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What was said, word for word, from the lines that "claude -p --output-format stream-json" prints.

// Spoke is what one turn of the agent was.
type Spoke struct {
	Words   string // what it said and called, and what each tool answered
	Last    string // its last words alone, which are its answer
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
			ended, out.Last = nil, one.Result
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
	aBreak    = regexp.MustCompile(`\\[nrt]$`)
	anAddress = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+\.)+[A-Za-z]{2,}`)
	madeUp    = regexp.MustCompile(`(?i)[@.](example|example\.(com|net|org))$`)
	aToken    = regexp.MustCompile(`(?i)(Bearer )[A-Za-z0-9._~+/-]+=*`)
	aPath     = regexp.MustCompile(`(^|[^A-Za-z0-9.])(/Users|/home|/private|/var/folders|/tmp|/root)(/[^\s"'` + "`" + `\\)]*)`)
)

// Computer is who is at this one, and what it is called.
type Computer struct{ User, Name, Host string }

// names are all that tells of them, each with what is kept in its place. inWords says of one that it is
// taken out only where it is a word of its own: a part of a name is a part of many words.
func (c Computer) names() (all []naming) {
	add := func(what, is string, inWords bool) {
		if what != "" {
			all = append(all, naming{what, is, inWords})
		}
	}
	add(c.User, "a name", false)
	if parts := strings.FieldsFunc(c.Name, func(r rune) bool { return !unicode.IsLetter(r) }); len(parts) > 0 {
		add(c.Name, "a name", false)
		add(strings.Join(parts, ""), "a name", len(parts) == 1)
		for _, part := range parts {
			if utf8.RuneCountInString(part) >= 3 {
				add(part, "a name", true)
			}
		}
	}
	if short, _, _ := strings.Cut(c.Host, "."); short != "" {
		add(c.Host, "a computer", false)
		add(short, "a computer", true)
	}
	return all
}

type naming struct {
	what, is string
	inWords  bool
}

// out is the text without it, in any capitals.
func (n naming) out(text string) string {
	var kept strings.Builder
	from := 0
	for _, at := range regexp.MustCompile(`(?i)`+regexp.QuoteMeta(n.what)).FindAllStringIndex(text, -1) {
		if n.inWords && !isAWord(text, at[0], at[1]) {
			continue
		}
		kept.WriteString(text[from:at[0]] + "[" + n.is + "]")
		from = at[1]
	}
	return kept.String() + text[from:]
}

// isAWord says whether what stands there has no letter beside it, and a number no digit. The n of a new line
// in JSON is none.
func isAWord(text string, from, to int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:from])
	last, _ := utf8.DecodeLastRuneInString(text[:to])
	after, _ := utf8.DecodeRuneInString(text[to:])
	return (!unicode.IsLetter(before) || aBreak.MatchString(text[:from])) && !unicode.IsLetter(after) && !(unicode.IsDigit(last) && unicode.IsDigit(after))
}

// Clean is a text without anything of this computer or of who is at it: the secrets that are handed to
// it, their names, each path of a home or of a temporary folder, and every email address that is not made up.
func Clean(text string, secrets map[string]string, at Computer) string {
	text = aPath.ReplaceAllString(text, "$1[a path]") // before the names, which are in them
	all := at.names()
	for secret, name := range secrets {
		if secret != "" {
			all = append(all, naming{secret, name, false})
		}
	}
	slices.SortStableFunc(all, func(a, b naming) int { return len(b.what) - len(a.what) }) // a name before its parts
	for _, one := range all {
		text = one.out(text)
	}
	text = aToken.ReplaceAllString(text, "$1[a token]")
	return anAddress.ReplaceAllStringFunc(text, func(one string) string {
		if madeUp.MatchString(one) {
			return one
		}
		return "[an address]"
	})
}
