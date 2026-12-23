package hosted

import (
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// MayInvite takes one invite off what one person and one organization may send in a day, and
// off what may go to one address from all of them, whether or not it has an account. refusal is what
// the page says when there is none left, and "" otherwise. by is the id of an account.
func (a *Accounts) MayInvite(organization, by, email string) (refusal string) { panic("todo") }

// SettleLeavers takes the addresses of those who are out of an organization off its forms, and
// notes it. s is the organization's own database. What fails is found again the next time: it is
// called after each removal, and once a night.
func SettleLeavers(main *service.Main, organization string, s *store.Store) error { panic("todo") }
