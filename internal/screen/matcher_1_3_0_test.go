package screen

import (
	"net/mail"
	"strings"
)

// The rule for a domain as version 1.3.0 matched it: its code, taken over as it
// was from internal/screen/internal/{rules/rules.go,addr/addr.go} at v1.3.0, but
// for the names. It is what ours is compared with, so it never changes.

func domainMatchedIn130(kind, domain string, data map[string]string) bool {
	addrs := allAddresses130(data)
	if kind == KindAllow {
		addrs = senderAddresses130(data)
	}
	for _, addr := range addrs {
		at := strings.LastIndex(addr, "@")
		if at < 0 {
			continue
		}
		host := addr[at+1:]
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func allAddresses130(data map[string]string) []string {
	var out []string
	for _, v := range data {
		if addr, ok := canonical130(v); ok {
			out = append(out, addr)
		}
	}
	return out
}

func senderAddresses130(data map[string]string) []string {
	raw, found := "", 0
	for k, v := range data {
		if strings.EqualFold(k, "email") {
			found++
			raw = v
		}
	}
	if found != 1 {
		return nil
	}
	if addr, ok := canonical130(raw); ok {
		return []string{addr}
	}
	return nil
}

func canonical130(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if addr, err := mail.ParseAddress(v); err == nil {
		if a, ok := shaped130(asciiLower130(addr.Address)); ok {
			return a, true
		}
	}
	return shaped130(asciiLower130(v))
}

func shaped130(v string) (string, bool) {
	ok := strings.Count(v, "@") == 1 &&
		!strings.ContainsAny(v, " \t\n") &&
		strings.Contains(v[strings.LastIndex(v, "@")+1:], ".")
	if !ok {
		return "", false
	}
	return v, true
}

func asciiLower130(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}
