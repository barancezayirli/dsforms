package pay

// GoesOn says whether something is paid that goes on by itself: nobody has cancelled all of it,
// and it has not ended.
func (s Standing) GoesOn() bool {
	return s.State != Ended && len(s.Prices) > 0 && (s.NextAt.IsZero() || len(s.Next) > 0)
}
