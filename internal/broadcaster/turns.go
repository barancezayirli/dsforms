package broadcaster

// Turns is how many emails several workers have under way at one moment. Whoever waits for a
// turn gets it in the order in which they asked, so that a worker with thousands to send
// holds up no other for longer than one email of each.
type Turns struct{}

// NewTurns lets so many go on at once.
func NewTurns(atOnce int) *Turns { panic("todo") }
