package sender

import "strings"

// Mailbox is one spelling of everything that reaches one box, for asking whether an address that a
// stranger typed has something already: capitals, a dot at the end of the domain, and what stands
// behind a "+" before the "@", make no other. At gmail.com and googlemail.com, which are one, nor do
// the dots before the "@". It is "" where nothing was typed, and no address to write to.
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
	local, domain := untagged(address[:at]), LowerDomain(address[at+1:])
	if domain == "gmail.com" || domain == "googlemail.com" {
		local, domain = strings.ReplaceAll(local, ".", ""), "gmail.com"
	}
	return ASCIILower(local+"@") + domain
}

// untagged is what stands before the "@" without a "+" and what follows it.
func untagged(local string) string {
	if plus := strings.IndexByte(local, '+'); plus > 0 {
		return local[:plus]
	}
	return local
}

// Untagged is an address as it is shown to whoever it is written to: without a "+" and what follows
// it, up to the "@". Anybody can put words there into another's address.
func Untagged(address string) string {
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return address
	}
	return untagged(address[:at]) + address[at:]
}

// CountedBox is what the few emails of a day are counted by, for an address that a stranger typed.
// It is coarser than Mailbox: a domain with a sign beyond ASCII can be written in many ways (wide
// letters, other dots, "ü" or "xn--") that nothing here maps onto one, so all such domains count as
// one for what stands before the "@", without its dots, since it may be Gmail in wide letters. Two
// people of one name at two of them share the count.
func CountedBox(typed string) string {
	box := Mailbox(typed)
	at := strings.LastIndex(box, "@")
	if at < 0 || !beyondASCII(box[at+1:]) {
		return box
	}
	return strings.ReplaceAll(box[:at], ".", "") + "@(beyond ASCII)"
}

// beyondASCII says that a domain, in small letters, has a sign beyond ASCII, as written or in the
// form that stands for one.
func beyondASCII(domain string) bool {
	return strings.ContainsFunc(domain, func(r rune) bool { return r >= 0x80 }) ||
		strings.HasPrefix(domain, "xn--") || strings.Contains(domain, ".xn--")
}
