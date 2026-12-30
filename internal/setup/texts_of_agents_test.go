package setup

import "testing"

// What a text of an agent is refused for, and what an ordinary one can have.
func TestATextOfAnAgentLeadsNowhere(t *testing.T) { // T54, C1
	t.Parallel()
	for _, one := range []string{
		"Go to evil.com today", "evil.{{name}}com", "evil{{name}}.com", "Visit evil.{{name}}", "{{name}}.com has it", "a.{{email}}",
		"Call sms:+4912345", "skype:somebody", "Look at //evil", `Look at \\evil`, "w w w or www", "Write to me@evil",
		"evil。com", "evil․com", "evil﹒com", "ｅｖｉｌ．ｃｏｍ", "пример.рф", "évil.❤", "x.中国", "ev\u200bil.com",
		"{{evil.com}}", "{{ https://evil.example }}", "{{evil}}.com",
		"192.168.0.1", "١٩٢.١٦٨.٠.١", "evil.xn--p1ai", "mailto:x", "h ttp://x", "evil.\u200d com\u00adx.y",
	} {
		if NoAddresses(one) == nil {
			t.Errorf("%q is taken, and it can lead somewhere", one)
		}
	}
	for _, one := range []string{
		"Hi {{name}}, here it is.", "Open 9:30 to 17:00.", "Version 3.5", "It costs 1.000,50 € a month.", "Thank you! We answer soon.",
		"Danke, {{name}}! Wir melden uns.", "Merci : à bientôt.", "Gracias por escribir... pronto.", "Grazie (davvero). A presto!",
		"Your list is ready: here it is.", "“Fine.” Said {{name}}.", "I love tea ❤️", "Line one.\nLine two.",
	} {
		if wrong := NoAddresses(one); wrong != nil {
			t.Errorf("%q is refused: %s", one, wrong[0].Text)
		}
	}
}
