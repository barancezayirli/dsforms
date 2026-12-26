package pay

// GoesOn says whether something is paid that goes on by itself: nobody has cancelled all of it,
// and it has not ended. What was chosen last counts, also where Stripe has yet to hear of it.
func (s Standing) GoesOn() bool {
	if s.State == Ended || len(s.Prices) == 0 || s.Chosen == ChoseToEnd {
		return false
	}
	return s.Chosen == ChoseToGoOn || s.NextAt.IsZero() || len(s.Next) > 0
}
