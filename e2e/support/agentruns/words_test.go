package agentruns

import (
	"slices"
	"strings"
	"testing"
)

// aTurn is what "claude -p --output-format stream-json" prints of one, but for its longer parts.
const aTurn = `{"type":"system","subtype":"hook_started","session_id":"s-0"}
{"type":"system","subtype":"init","cwd":"/Users/zz-somebody/x","session_id":"s-1","tools":["mcp__formward__list_forms"],"mcp_servers":[{"name":"formward","status":"connected"}],"model":"zz-model"}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"I look at your forms."},{"type":"tool_use","name":"mcp__formward__list_forms","input":{"limit":5}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"Contact ` + "```" + ` elif@example.com"}]}]}}
{"type":"user","message":{"content":[{"type":"tool_result","is_error":true,"content":"no such form"}]}}
{"type":"rate_limit_event"}
{"type":"assistant","message":{"content":[{"type":"text","text":"You have one."}]}}
`

const anEnd = `{"type":"result","subtype":"success","is_error":false,"result":"You have one.","session_id":"s-1"}`

func TestATurnIsKeptWordForWord(t *testing.T) { // TAG-AC13
	t.Parallel()
	got, err := Hear([]byte(aTurn + anEnd))
	if err != nil {
		t.Fatal(err)
	}
	want := "**The agent:** I look at your forms.\n\n**It calls** `list_forms` with\n\n```\n{\"limit\":5}\n```\n\n" +
		"**The answer is**\n\n````\nContact ``` elif@example.com\n````\n\n**It is refused**\n\n```\nno such form\n```\n\n**The agent:** You have one.\n\n"
	if got.Words != want {
		t.Errorf("the words are\n%s\nwant\n%s", got.Words, want)
	}
	if got.Session != "s-1" || got.Model != "zz-model" || !slices.Equal(got.Tools, []string{"mcp__formward__list_forms"}) || !slices.Equal(got.Servers, []string{"formward"}) {
		t.Errorf("of the turn it says %+v", got)
	}
}

func TestATurnWithoutAnEndIsAnError(t *testing.T) { // TAG-AC13
	t.Parallel()
	for name, lines := range map[string]string{
		"it was cut off":   aTurn,
		"nothing was said": "",
		"it gave up":       aTurn + `{"type":"result","subtype":"error_max_budget_usd","is_error":true}`,
		"it has an error":  aTurn + `{"type":"result","subtype":"success","is_error":true,"result":"zz-why"}`,
		"it is no JSON":    aTurn + "Not signed in",
	} {
		if _, err := Hear([]byte(lines)); err == nil {
			t.Errorf("%s, and it is taken for a turn", name)
		}
	}
}

func TestAnAgentWithMoreThanOurToolsIsFound(t *testing.T) { // TAG-AC13
	t.Parallel()
	ours := Spoke{Tools: []string{"mcp__formward__list_forms"}, Servers: []string{"formward"}}
	if err := ours.OnlyOurs("formward"); err != nil {
		t.Errorf("one with our tools alone: %v", err)
	}
	for name, one := range map[string]Spoke{
		"a shell":            {Tools: []string{"Bash", ours.Tools[0]}, Servers: ours.Servers},
		"another's tools":    {Tools: []string{"mcp__formward2__list_forms"}, Servers: ours.Servers},
		"another server":     {Tools: ours.Tools, Servers: []string{"formward", "mail"}},
		"no tools of anyone": {Servers: ours.Servers},
	} {
		if one.OnlyOurs("formward") == nil {
			t.Errorf("an agent with %s is taken", name)
		}
	}
}

func TestNothingOfThisComputerIsKept(t *testing.T) { // TAG-AC13
	t.Parallel()
	got := Clean(strings.Join([]string{
		"token fwd_zz-secret, and Bearer abc.def-123=",
		`in "/Users/zz-somebody/Projects/x.go", /private/tmp/zz/y and /var/folders/ab/cd.`,
		"signed in as real.person@company.org or Zz-Somebody",
		"elif@example.com, omar@boxworks.example and x@sub.example.net wrote",
		"see http://127.0.0.1:4000/admin/forms and https://example.com/home/page",
	}, "\n"), map[string]string{"fwd_zz-secret": "the token", "zz-somebody": "a name", "": "nothing"})
	want := strings.Join([]string{
		"token [the token], and Bearer [a token]",
		`in "[a path]", [a path] and [a path]`,
		"signed in as [an address] or [a name]",
		"elif@example.com, omar@boxworks.example and x@sub.example.net wrote",
		"see http://127.0.0.1:4000/admin/forms and https://example.com/home/page",
	}, "\n")
	if got != want {
		t.Errorf("it is kept as\n%s\nwant\n%s", got, want)
	}
}
