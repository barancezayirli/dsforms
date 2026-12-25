package hosted

// AwaitPayment is for somebody who is back from the payment page before Stripe told of it. It
// looks at the organization at once and then every few seconds for a minute, beside the answer,
// until what was paid counts. Asked again meanwhile it goes on as it was. A stop ends it, and so
// does the minute: news or the round of the night has the rest. It does nothing without Stripe.
func (b *Background) AwaitPayment(organization string) { panic("todo") }
