package hosted

import (
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// AgentPages is what the pages of one organization ask the main database about its agents, its
// tokens and its connected apps, read at each question.
type AgentPages struct {
	Main    *service.Main
	ID      string
	Contact string // where an owner asks for more
	Sells   bool   // plans can be chosen and paid: Stripe is set up
	// Clock is the service's: nil is the computer's.
	Clock func() time.Time
}

var (
	_ handler.OrganizationTokens = AgentPages{}
	_ handler.Approving          = AgentPages{}
)

// Agents is what the plan says now, and where it has none, whom to ask.
func (a AgentPages) Agents() (bool, handler.More, error) {
	may, err := a.Main.InForce(a.ID)
	if err != nil || may.Has(plan.Agents) {
		return err == nil, handler.More{}, err
	}
	more, err := a.More()
	return false, more, err
}

// Looks keeps note of who has the question of an app open, in the list of apps that it is of.
type Looks struct{ Apps *access.Accounts }

// LookedAt keeps an app whose question userID has open.
func (l Looks) LookedAt(clientID, userID string, until time.Time) error {
	return access.LookedAt(l.Apps, clientID, userID, until)
}

// LetGo says that userID has it open no more.
func (l Looks) LetGo(clientID, userID string) error {
	return access.LetGo(l.Apps, clientID, userID)
}

// LookedAt is Looks.LookedAt of the customers' apps.
func (a AgentPages) LookedAt(clientID, userID string, until time.Time) error {
	return Looks{a.Main.Accounts}.LookedAt(clientID, userID, until)
}

// LetGo is Looks.LetGo of the customers' apps.
func (a AgentPages) LetGo(clientID, userID string) error {
	return Looks{a.Main.Accounts}.LetGo(clientID, userID)
}

// Tokens are those of the organization that userID may end.
func (a AgentPages) Tokens(userID string) ([]handler.OwnedToken, []handler.OwnedApp, error) {
	tokens, apps, err := a.Main.TokensFor(a.ID, userID)
	if err != nil {
		return nil, nil, err
	}
	var ownedTokens []handler.OwnedToken
	for _, one := range tokens {
		ownedTokens = append(ownedTokens, handler.OwnedToken{APIToken: one.APIToken, Email: one.Email})
	}
	var ownedApps []handler.OwnedApp
	for _, one := range apps {
		ownedApps = append(ownedApps, handler.OwnedApp{OAuthGrant: one.OAuthGrant, Email: one.Email})
	}
	return ownedTokens, ownedApps, nil
}

// EndToken ends a token, where by may do that now.
func (a AgentPages) EndToken(id, by string) (bool, error) {
	return ended(a.Main.EndToken(a.ID, id, by))
}

// EndApp is EndToken for a connected app.
func (a AgentPages) EndApp(id, by string) (bool, error) {
	return ended(a.Main.EndApp(a.ID, id, by))
}

func ended(err error) (bool, error) {
	if errors.Is(err, service.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Marks says whose each mark is to userID, by the members and their roles of now.
func (a AgentPages) Marks(userID string) (store.Marks, error) {
	members, err := a.Main.Members(a.ID)
	if err != nil {
		return nil, fmt.Errorf("whose marks are whose: %w", err)
	}
	of := map[string]service.Membership{}
	for _, one := range members {
		of[one.UserID] = one
	}
	asker := of[userID]
	return func(person string) (string, bool) {
		one, in := of[person]
		if !in {
			return "", false
		}
		return one.Email, asker.UserID != "" && roles.As(asker.Role).MayEnd(person == userID, one.Role)
	}, nil
}
