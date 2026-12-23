package webhook

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// A chat notice. A chat refuses the whole message for one part that is too long
// or empty, and reads some signs as its own, so what a visitor typed, and a
// form's name, is cut to fit, written to show as typed, and measured as sent.

// The most that each service takes, read 2026-12-22. Lengths are in units of
// UTF-16: neither says how it counts an emoji, and this is the larger number.
const (
	// docs.slack.dev: the pages of the text object, and of the header and
	// section blocks. The number of blocks is from the page of blocks.
	slackTextMost    = 3000
	slackHeaderMost  = 150
	slackFieldMost   = 2000
	slackFieldsMost  = 10
	slackBlocksMost  = 50
	slackShortLength = 128 // ours: a longer value has a block to itself

	// docs.discord.com: the limits of an embed.
	discordTitleMost  = 256
	discordNameMost   = 256
	discordValueMost  = 1024
	discordFieldsMost = 25
	discordAllMost    = 6000
)

const (
	noName   = "Field with no name"
	cutName  = "…"
	cutValue = "… (goes on)"
)

// Slack reads these three as its own in every text, and Discord these in a link.
var (
	slackWrite   = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
	discordWrite = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace
)

// size is how long a text is for either service.
func size(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// fit is typed as write makes it, in at most most units. Of one that does not
// fit only the start is read: it is cut between letters, and ends in end.
func fit(typed string, most int, write func(string) string, end string) string {
	used, inRoom := 0, 0
	for at, r := range typed {
		used += size(write(string(r)))
		if used <= most-size(end) {
			inRoom++
		}
		if used > most {
			_, wide := utf8.DecodeRuneInString(typed[at:])
			start, _ := sender.Excerpt(typed[:at+wide], inRoom)
			return write(start) + end
		}
	}
	return write(typed)
}

// filled are the fields that a notice shows, in the order of their names. One
// without a value is not shown, and either service refuses it.
func filled(data map[string]string) []sender.Field {
	var fields []sender.Field
	for _, name := range sortedKeys(data) {
		value := data[name]
		if strings.TrimSpace(value) == "" {
			continue
		}
		if strings.TrimSpace(name) == "" {
			name = noName
		}
		fields = append(fields, sender.Field{Key: name, Value: value})
	}
	return fields
}

const heading = "New Submission: "

// --- Slack payload ---

type slackPayload struct {
	Text   string       `json:"text"`
	Blocks []slackBlock `json:"blocks"`
}

type slackBlock struct {
	Type     string      `json:"type"`
	Text     *slackText  `json:"text,omitempty"`
	Fields   []slackText `json:"fields,omitempty"`
	Elements []slackText `json:"elements,omitempty"`
}

type slackText struct {
	Type string `json:"type"`
	Text string `json:"text"`
	// Verbatim keeps "@here", as it was typed, from mentioning anybody.
	Verbatim bool `json:"verbatim,omitempty"`
}

func plain(text string) *slackText { return &slackText{Type: "plain_text", Text: text} }

func buildSlack(form store.Form, sub store.Submission) ([]byte, error) {
	named := func(most int) string {
		return heading + fit(form.Name, most-size(heading), slackWrite, cutName)
	}

	fields := filled(sub.Data)
	// The header, the date and the line for what is left out are blocks too.
	const room = slackBlocksMost - 3
	var long []slackBlock
	var pairs []slackText // pairs: label then value
	shown := 0
	for _, f := range fields {
		short := len(f.Value) <= slackShortLength
		blocks, items := len(long), len(pairs)
		if short {
			items += 2
		} else {
			blocks++
		}
		if blocks+(items+slackFieldsMost-1)/slackFieldsMost > room {
			break
		}
		shown++
		if short {
			label := "*" + fit(f.Key, slackFieldMost-2, slackWrite, cutName) + "*"
			pairs = append(pairs,
				slackText{Type: "mrkdwn", Text: label, Verbatim: true},
				*plain(fit(f.Value, slackFieldMost, slackWrite, cutValue)))
			continue
		}
		// A long field gets a block of the full width.
		name := fit(f.Key, slackFieldMost, slackWrite, cutName)
		value := fit(f.Value, slackTextMost-size(name)-1, slackWrite, cutValue)
		long = append(long, slackBlock{Type: "section", Text: plain(name + "\n" + value)})
	}

	blocks := append([]slackBlock{{Type: "header", Text: plain(named(slackHeaderMost))}}, long...)
	for i := 0; i < len(pairs); i += slackFieldsMost {
		blocks = append(blocks, slackBlock{Type: "section", Fields: pairs[i:min(i+slackFieldsMost, len(pairs))]})
	}
	if more := len(fields) - shown; more > 0 {
		blocks = append(blocks, slackBlock{Type: "section", Text: plain(sender.MoreFields(more))})
	}
	blocks = append(blocks, slackBlock{
		Type: "context",
		Elements: []slackText{
			{Type: "mrkdwn", Text: "via Formward \u2022 " + sub.CreatedAt.UTC().Format("2006-01-02")},
		},
	})

	return json.Marshal(slackPayload{Text: "New submission: " + fit(form.Name, slackTextMost-size(heading), slackWrite, cutName), Blocks: blocks})
}

// --- Discord payload ---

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
