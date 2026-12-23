package webhook

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// The most that Slack takes of a message, read 2026-12-22 on docs.slack.dev: the
// pages of the text object and of the header and section blocks, and the number
// of blocks from the page of blocks. It refuses blocks that are too long
// together too (msg_blocks_too_long, chat.postMessage) without saying how long,
// so slackAllMost is ours.
const (
	slackTextMost    = 3000
	slackHeaderMost  = 150
	slackFieldMost   = 2000
	slackFieldsMost  = 10
	slackBlocksMost  = 50
	slackAllMost     = 10_000
	slackShortLength = 128 // ours: a longer value has a block to itself
)

// Slack reads these three as its own in every text.
var slackWrite = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace

// Slack reads * _ ~ and more in mrkdwn, and none of them can be escaped. So a
// name is bold when it has no sign but these, a "_" only inside a word, and no
// blank at its ends.
var boldName = regexp.MustCompile(`^([ .,-]|[\p{L}\p{M}\p{N}]+(_[\p{L}\p{M}\p{N}]+)*)+$`)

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

// slackLabel is the name of a short field, beside its value.
func slackLabel(name string) slackText {
	// The two asterisks are of the text too.
	written := fit(name, slackFieldMost-2, slackWrite, cutName)
	if !boldName.MatchString(strings.TrimSuffix(written, cutName)) || strings.TrimSpace(written) != written {
		return *plain(written)
	}
	return slackText{Type: "mrkdwn", Text: "*" + written + "*", Verbatim: true}
}

func buildSlack(form store.Form, sub store.Submission) ([]byte, error) {
	named := func(most int) string {
		return heading + fit(form.Name, most-size(heading), slackWrite, cutName)
	}

	fields := filled(sub.Data)
	// The header, the date and the line for what is left out are blocks too.
	const room = slackBlocksMost - 3
	header := named(slackHeaderMost)
	date := "via Formward \u2022 " + sub.CreatedAt.UTC().Format("2006-01-02")
	// All the texts of the blocks together have a limit, and these are among
	// them.
	left := slackAllMost - size(header) - size(date) - size(sender.MoreFields(len(fields)))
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
		if short {
			label := slackLabel(f.Key)
			value := plain(fit(f.Value, slackFieldMost, slackWrite, cutValue))
			if left -= size(label.Text) + size(value.Text); left < 0 {
				break
			}
			pairs = append(pairs, label, *value)
		} else {
			// A long field gets a block of the full width.
			name := fit(f.Key, slackFieldMost, slackWrite, cutName)
			text := name + "\n" + fit(f.Value, slackTextMost-size(name)-1, slackWrite, cutValue)
			if left -= size(text); left < 0 {
				break
			}
			long = append(long, slackBlock{Type: "section", Text: plain(text)})
		}
		shown++
	}

	blocks := append([]slackBlock{{Type: "header", Text: plain(header)}}, long...)
	for i := 0; i < len(pairs); i += slackFieldsMost {
		blocks = append(blocks, slackBlock{Type: "section", Fields: pairs[i:min(i+slackFieldsMost, len(pairs))]})
	}
	if more := len(fields) - shown; more > 0 {
		blocks = append(blocks, slackBlock{Type: "section", Text: plain(sender.MoreFields(more))})
	}
	blocks = append(blocks, slackBlock{
		Type: "context",
		Elements: []slackText{
			{Type: "mrkdwn", Text: date},
		},
	})

	beside := "New submission: " + fit(form.Name, slackTextMost-size(heading), slackWrite, cutName)
	return json.Marshal(slackPayload{Text: beside, Blocks: blocks})
}
