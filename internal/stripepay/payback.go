package stripepay

import (
	"context"
	"slices"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/stripe/stripe-go/v87"
)

// PayBack gives back all that was paid for an invoice, and says how much of it has come back
// in all, also by an earlier call. Nothing of a payment whose money is gone by a dispute, or
// may yet be (lost).
func (c *Client) PayBack(ctx context.Context, key, invoice string) (pay.Money, error) {
	ctx, done := within(ctx)
	defer done()
	i, err := c.bill(ctx, invoice)
	if err != nil {
		return pay.Money{}, err
	}
	out := pay.Money{Currency: string(i.Currency)}
	err = eachKey(key, func(key string) error {
		taken, err := c.taken(ctx, invoice)
		if err != nil {
			return err
		}
		for _, m := range taken {
			// Of a disputed payment the bank has its part, or decides about it yet.
			if !m.charged || m.disputed || m.givenBack >= m.taken {
				continue
			}
			params := &stripe.RefundCreateParams{PaymentIntent: stripe.String(m.intent)}
			keyed(&params.Params, key+"/"+m.intent)
			if err := c.refund(ctx, params); err != nil {
				return err
			}
		}
		if taken, err = c.taken(ctx, invoice); err != nil {
			return err
		}
		out.Amount = 0
		for _, m := range taken {
			out.Amount += m.givenBack
		}
		return nil
	})
	if err != nil {
		return pay.Money{}, failed(ctx, "paying back", err)
	}
	return out, nil
}

// PayBackPart gives back so much of an invoice that this sum has come back in all, and says how
// much has: first on the payment, and what is beyond what was paid, which a credit paid, onto the
// customer's balance, which Stripe takes off the next invoices. What came back by an earlier call
// or by hand counts, so twice is the same as once. Nothing is asked of the card of a disputed
// payment, and nothing at all while the bank still decides.
func (c *Client) PayBackPart(ctx context.Context, key, invoice string, inAll pay.Money) (pay.Money, error) {
	ctx, done := within(ctx)
	defer done()
	i, err := c.bill(ctx, invoice)
	if err != nil {
		return pay.Money{}, err
	}
	out := pay.Money{Currency: string(i.Currency)}
	if inAll.Currency != out.Currency {
		return pay.Money{}, failed(ctx, "paying back a part in another currency", errUnsure)
	}
	// What a credit paid of it: what its lines asked for, beyond what it took.
	var credited int64
	if i.Customer != nil && inAll.Amount > i.AmountPaid {
		_, _, charged, _, _, err := c.charged(ctx, i)
		if err != nil {
			return pay.Money{}, err
		}
		credited = min(byCredit(i, charged), inAll.Amount-i.AmountPaid)
	}
	err = eachKey(key, func(key string) error {
		taken, err := c.taken(ctx, invoice)
		if err != nil {
			return err
		}
		var onBalance int64
		if credited > 0 {
			all, err := c.onBalance(ctx, i.Customer.ID)
			if err != nil {
				return err
			}
			onBalance = all.beyond[invoice]
		}
		rest := inAll.Amount - onBalance
		for _, m := range taken {
			rest -= m.givenBack
		}
		for _, m := range taken {
			if !m.charged || m.disputed || m.givenBack >= m.taken || rest <= 0 {
				continue
			}
			part := min(rest, m.taken-m.givenBack)
			params := &stripe.RefundCreateParams{PaymentIntent: stripe.String(m.intent), Amount: stripe.Int64(part)}
			// Told apart from what goes back by hand, or by the bank (pay.Payment.Ours).
			// (https://docs.stripe.com/api/refunds/create)
			params.AddMetadata(metaOurs, metaBeyond)
			keyed(&params.Params, key+"/"+m.intent)
			if err := c.refund(ctx, params); err != nil {
				return err
			}
			rest -= part
		}
		if credit := min(rest, credited-onBalance); credit > 0 && !slices.ContainsFunc(taken, func(m money) bool { return m.undecided }) {
			if err := c.toBalance(ctx, key, i, credit); err != nil {
				return err
			}
			onBalance += credit
		}
		if taken, err = c.taken(ctx, invoice); err != nil {
			return err
		}
		out.Amount = onBalance
		for _, m := range taken {
			out.Amount += m.givenBack
		}
		return nil
	})
	if err != nil {
		return pay.Money{}, failed(ctx, "paying back a part", err)
	}
	return out, nil
}

// TakeBack writes onto the customer's balance what undoes what an invoice that took no money did
// to it: what it left there as a credit is taken off, though never below what was there before
// it, and what it was paid by from there is on it again. It is marked with the invoice, and so done
// once (pay.Payment.Undone). Stripe takes no transaction of nothing, so where nothing is to be
// taken or given, a cent is given, to have the mark.
// (https://docs.stripe.com/api/customer_balance_transactions/create)
func (c *Client) TakeBack(ctx context.Context, key, invoice string) error {
	ctx, done := within(ctx)
	defer done()
	i, err := c.bill(ctx, invoice)
	if err != nil {
		return err
	}
	if i.Customer == nil {
		return failed(ctx, "taking back", errUnsure)
	}
	err = eachKey(key, func(key string) error {
		ours, err := c.onBalance(ctx, i.Customer.ID)
		if err != nil {
			return err
		}
		if _, is := ours.undone[i.ID]; is {
			return nil
		}
		customer, err := c.sc.V1Customers.Retrieve(ctx, i.Customer.ID, nil)
		if err != nil {
			return err
		}
		var cents int64 // above zero it takes from the credit
		if i.Total < 0 {
			// What somebody gave by hand since is theirs: what is left of this one's own, at most.
			var byHand int64
			for _, one := range ours.all { // the newest first
				if one.Invoice != nil && one.Invoice.ID == i.ID && one.Metadata[metaOurs] == "" {
					break // the invoice's own: all further on is from before it
				}
				// (type "adjustment" is what somebody writes there,
				// https://docs.stripe.com/api/customer_balance_transactions/object)
				if one.Type == stripe.CustomerBalanceTransactionTypeAdjustment && one.Metadata[metaOurs] == "" && one.Amount < 0 {
					byHand -= one.Amount
				}
			}
			cents = min(-i.Total, max(0, max(0, -customer.Balance)-max(0, -i.StartingBalance)-byHand))
		} else {
			cents = -max(0, i.Total-i.AmountPaid)
		}
		if cents == 0 {
			cents = -1
		}
		params := &stripe.CustomerBalanceTransactionCreateParams{Customer: stripe.String(i.Customer.ID),
			Amount: stripe.Int64(cents), Currency: stripe.String(string(i.Currency)),
			Metadata: map[string]string{metaOurs: metaUndone, metaInvoice: i.ID}}
		keyed(&params.Params, key)
		return inTurn(ctx, func() error {
			made, err := c.sc.V1CustomerBalanceTransactions.Create(ctx, params)
			switch {
			case err != nil:
				return err
			case repeated(made.LastResponse): // what is there already was read just now
				return errStale
			}
			return nil
		})
	})
	if err != nil {
		return failed(ctx, "taking back", err)
	}
	return nil
}

// toBalance writes a credit of so much onto the balance of the customer of an invoice, marked
// with that invoice. (https://docs.stripe.com/api/customer_balance_transactions/create)
func (c *Client) toBalance(ctx context.Context, key string, i *stripe.Invoice, cents int64) error {
	params := &stripe.CustomerBalanceTransactionCreateParams{Customer: stripe.String(i.Customer.ID),
		Amount: stripe.Int64(-cents), Currency: stripe.String(string(i.Currency)),
		Metadata: map[string]string{metaOurs: metaBeyond, metaInvoice: i.ID}}
	keyed(&params.Params, key+"/balance")
	return inTurn(ctx, func() error {
		made, err := c.sc.V1CustomerBalanceTransactions.Create(ctx, params)
		switch {
		case err != nil:
			return err
		case repeated(made.LastResponse): // what is there already was read just now
			return errStale
		}
		return nil
	})
}

// refund asks for one. Where it was given back already, or is disputed by now, that is no
// failure.
func (c *Client) refund(ctx context.Context, params *stripe.RefundCreateParams) error {
	err := inTurn(ctx, func() error {
		made, err := c.sc.V1Refunds.Create(ctx, params)
		switch {
		case err != nil:
			return err
		case repeated(made.LastResponse): // what is still to give back was looked at just now
			return errStale
		case made.Status != stripe.RefundStatusSucceeded && made.Status != stripe.RefundStatusPending:
			return errUnsure
		}
		return nil
	})
	if said(err, "charge_already_refunded", "charge_disputed") {
		return nil
	}
	return err
}
