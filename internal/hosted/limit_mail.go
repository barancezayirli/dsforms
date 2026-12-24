package hosted

import "github.com/barancezayirli/formward/internal/orgs"

// The emails to the owners of an organization about a limit of its month, and what sends the
// emails of an organization at all (T14 of phase 2).

// Limits is the Limits of an organization that is open. Each copy of its tally is followed by
// one look at whether its owners are to be told of a limit, as each night is.
func (b *Background) Limits(o *orgs.Org) *Limits { panic("todo") }

// Mail sends the emails of an organization by m, for its pages and for what goes on when nobody
// asks. It is the one place that decides whether the plan has them, right before each.
func (b *Background) Mail(organization string, m Emails) Emails { panic("todo") }
