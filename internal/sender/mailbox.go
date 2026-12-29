package sender

import "strings"

// Mailbox is one spelling of everything that reaches one box, for counting what goes to an address
// that a stranger typed: capitals, and what stands behind a "+" before the "@", make no other. It is
// "" where nothing was typed.
func Mailbox(typed string) string {
	_, address, err := ReadAddress(typed)
	if err != nil {
		address = TrimBlank(typed)
	}
	const longest = 320 // no address is longer
	address = address[:min(len(address), longest)]
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return ASCIILower(address)
	}
	local := address[:at]
	if plus := strings.IndexByte(local, '+'); plus > 0 {
		local = local[:plus]
	}
	// One that needs no quotes and one in them name one box.
	return ASCIILower(local+"@") + LowerDomain(address[at+1:])
}
