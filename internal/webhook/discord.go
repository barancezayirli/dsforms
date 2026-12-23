package webhook

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// The most that Discord takes of an embed, read 2026-12-22 on docs.discord.com.
const (
	discordTitleMost  = 256
	discordNameMost   = 256
	discordValueMost  = 1024
	discordFieldsMost = 25
	discordAllMost    = 6000
)

var (
	// discordEscape puts a backslash before every sign that Discord reads.
	discordEscape = strings.NewReplacer(
		`\`, `\\`, `*`, `\*`, `_`, `\_`, `~`, `\~`, `|`, `\|`, "`", "\\`",
		`>`, `\>`, `#`, `\#`, `-`, `\-`, `<`, `\<`, `:`, `\:`, `@`, `\@`,
		`[`, `\[`, `]`, `\]`, `(`, `\(`, `)`, `\)`,
	).Replace
	// An address goes on to the next blank or "<", and a backslash in it shows.
	discordAddress = regexp.MustCompile(`https?://[^\s<]+`)
	plainAddress   = regexp.MustCompile(`^https?://[\p{L}\p{M}\p{N}\-._~/?=&%+:@,#]+$`)
)

// discordWrite is typed so that Discord shows it as it is. A plain address
// stays as it is, so that it can be pressed; any other is written as text.
func discordWrite(typed string) string {
	var out strings.Builder
	done := 0
	for _, at := range discordAddress.FindAllStringIndex(typed, -1) {
		if address := typed[at[0]:at[1]]; plainAddress.MatchString(address) {
			out.WriteString(discordEscape(typed[done:at[0]]))
			out.WriteString(address)
			done = at[1]
		}
	}
	out.WriteString(discordEscape(typed[done:]))
	return out.String()
}

type discordPayload struct {
	Username string          `json:"username"`
	Mentions discordMentions `json:"allowed_mentions"`
	Embeds   []discordEmbed  `json:"embeds"`
}

// discordMentions with nothing to parse mentions nobody.
type discordMentions struct {
	Parse []string `json:"parse"`
}

type discordEmbed struct {
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Color       int            `json:"color"`
	Timestamp   string         `json:"timestamp"`
	Footer      discordFooter  `json:"footer"`
	Fields      []discordField `json:"fields"`
}

type discordFooter struct {
	Text string `json:"text"`
}

type discordField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

func buildDiscord(form store.Form, sub store.Submission) ([]byte, error) {
	embed := discordEmbed{
		Title:     heading + fit(form.Name, discordTitleMost-size(heading), discordWrite, cutName),
		Color:     5793266,
		Timestamp: sub.CreatedAt.UTC().Format(time.RFC3339),
		Footer:    discordFooter{Text: "Formward"},
		Fields:    []discordField{},
	}

	fields := filled(sub.Data)
	// All the texts together have a limit, and the line for what is left out
	// is one of them.
	left := discordAllMost - size(embed.Title) - size(embed.Footer.Text) - size(sender.MoreFields(len(fields)))
	for _, f := range fields[:min(len(fields), discordFieldsMost)] {
		name := fit(f.Key, discordNameMost, discordWrite, cutName)
		value := fit(f.Value, discordValueMost, discordWrite, cutValue)
		if left -= size(name) + size(value); left < 0 {
			break
		}
		embed.Fields = append(embed.Fields, discordField{Name: name, Value: value, Inline: len(value) <= 64})
	}
	if more := len(fields) - len(embed.Fields); more > 0 {
		embed.Description = sender.MoreFields(more)
	}

	return json.Marshal(discordPayload{
		Username: "Formward",
		Mentions: discordMentions{Parse: []string{}},
		Embeds:   []discordEmbed{embed},
	})
}
