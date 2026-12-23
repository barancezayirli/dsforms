package hosted

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/service"
)

// TestTheInviteNamesWhoInvitesOnce: the title begins with the inviter, whom the letter
// sets in a place of their own, and the subject names them too.
func TestTheInviteNamesWhoInvitesOnce(t *testing.T) { // ORG-AC10
	t.Parallel()
	e := inviteLetter("ada@people.example", "Acme", service.Member, "http://forms.example/invite/x")
	text, _, err := letter.Render(e.Letter)
	if err != nil {
		t.Fatal(err)
	}
	title := strings.Split(text, "\n\n")[1]
	for what, got := range map[string]string{"the title": title, "the subject": e.subject} {
		if !strings.HasPrefix(got, "ada@people.example invites you to ") || strings.Count(got, "ada@people.example") != 1 {
			t.Errorf("%s is %q, and names who invites once, at its start", what, got)
		}
	}
}
