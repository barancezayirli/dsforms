package letter

// A postal address at the foot of an email to a waitlist holds so many lines and so many
// characters at most.
const (
	PostalLines   = 6
	PostalLongest = 300
)

// Postal is a typed postal address as it is kept: with "\n" between its lines, without what is
// blank at its ends, and else as typed. wrong is a sentence for whoever typed it, "" where the
// address is good; then there is no address.
func Postal(typed string) (address, wrong string) { panic("todo") }
