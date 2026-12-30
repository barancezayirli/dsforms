package fields

// Joined is what is kept of a field that was sent with these values, in the order they came:
// all of them, joined by ", ", each that is empty left out and each that is the same kept once.
// One value alone stays as it was sent.
//
// A stub: T57 of phase 5 writes it.
func Joined(values []string) string { return "" }

// First is what is kept of a field that holds an address: the first of these values that is filled
// in, as it was sent. The later ones do nothing. One value alone stays as it was sent.
//
// A stub: T57 of phase 5 writes it.
func First(values []string) string { return "" }
