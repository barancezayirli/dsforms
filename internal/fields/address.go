package fields

// Address is the field of a message that holds the address of whoever wrote it, by the name that
// it has in the message. ok is false where nobody gave one.
//
// A stub: T50 of phase 5 writes it.
func (r Rules) Address(data map[string]string) (field string, ok bool) { return "", false }
