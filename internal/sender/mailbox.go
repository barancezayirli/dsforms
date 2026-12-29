package sender

import "strings"

// Mailbox is one spelling of everything that reaches one box, for asking whether an address that a
// stranger typed has something already: capitals, a dot at the end of the domain, and what stands
// behind a "+" before the "@", make no other. It is "" where nothing was typed.
func Mailbox(typed string) string {
	_, address, err := ReadAddress(WithoutDot(TrimBlank(typed)))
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

// CountedBox is what the few emails of a day are counted by, for an address that a stranger typed.
// It is coarser than Mailbox: a domain with a sign beyond ASCII can be written in many ways (wide
// letters, other dots, "ü" or "xn--") that nothing here maps onto one, so all such domains count as
// one for what stands before the "@". Two people of one name at two of them share the count.
func CountedBox(typed string) string {
	box := Mailbox(typed)
	at := strings.LastIndex(box, "@")
	if at < 0 || !beyondASCII(box[at+1:]) {
		return box
	}
	return box[:at] + "@(beyond ASCII)"
}

// beyondASCII says that a domain, in small letters, has a sign beyond ASCII, as written or in the
// form that stands for one.
func beyondASCII(domain string) bool {
	return strings.ContainsFunc(domain, func(r rune) bool { return r >= 0x80 }) ||
		strings.HasPrefix(domain, "xn--") || strings.Contains(domain, ".xn--")
}
