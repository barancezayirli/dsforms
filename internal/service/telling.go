package service

// Telling is a text of whoever runs the service to the owners of all organizations, or of those
// on one plan.
type Telling struct {
	Subject, Text string
	Plan          string // the id of a plan; "" is all
}

// Tell notes whom a text is to be sent to, for the service that runs to send it, and says how many
// they are. already says that the same text was noted before: whoever has it doesn't get it again.
func (m *Main) Tell(t Telling) (people int, already bool, err error) {
	panic("todo: T65")
}
