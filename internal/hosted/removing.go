package hosted

import "context"

// Delete deletes an organization for good, for an owner who has typed its name (design, E18). It
// returns once nobody finds it any more. What is left is done behind, in this order: its
// subscription is ended at Stripe, its database is closed and deleted with its exports, and then
// what the main database has of it goes. Wherever that is cut off, a start and each night go on
// from there.
//
// Whether something is paid that goes on is asked of Stripe first, where it is a customer there:
// it may have been cancelled a moment ago. Where Stripe doesn't answer what is kept here counts.
// The errors are those of service.DeleteOrganization, and nothing is changed then.
func (b *Background) Delete(ctx context.Context, organization, typed, by string) error { panic("todo") }
