package config

import (
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// Hosted is the settings of the hosted service. Its Dir is empty for an install.
type Hosted struct {
	Dir        string         // HOSTED_DIR, the folder with every database
	TermsURL   string         // TERMS_URL
	PrivacyURL string         // PRIVACY_URL
	Terms      string         // TERMS_VERSION, which version of both: kept with each account
	Own        []netip.Prefix // OWN_ADDRESSES, the service's own network: no webhook goes there
	Contact    string         // CONTACT_EMAIL, where an owner asks for more

	Name        string   // SERVICE_NAME, who runs the service
	Kind        string   // SERVICE_KIND, "person" or "company"
	Address     string   // SERVICE_ADDRESS, where they get post
	Law         string   // SERVICE_LAW, the place whose law holds
	Currency    string   // SERVICE_CURRENCY, as USD
	Helpers     []Helper // HELPER_SERVER, HELPER_EMAIL and HELPER_OTHERS, in this order
	KeepBackups int      // KEEP_BACKUPS_DAYS
	KeepLogs    int      // KEEP_LOGS_DAYS
	KeepVisits  int      // KEEP_VISITS_DAYS

	StripeKey           string // STRIPE_KEY, empty where nobody can pay
	StripeWebhookSecret string // STRIPE_WEBHOOK_SECRET, what Stripe signs its news with
}

// Helper is a company that helps to run the service. A setting has it as "name | place | what for |
// messages", or "no messages" at the end where it never comes near what is sent through a form.
type Helper struct {
	Name, Place, For string
	Messages         bool
}

// BackupDays is KEEP_BACKUPS_DAYS as a command reads it, and an error that names it where it is
// missing or wrong.
func BackupDays() (int, error) { panic("todo") }

// loadHosted reads what the hosted service needs besides the settings of an install; without
// HOSTED_DIR it reads nothing more. It panics with everything that is missing or wrong at once, so that
// nobody has to start it again and again to learn what it asks for.
func loadHosted() Hosted {
	dir := os.Getenv("HOSTED_DIR")
	if dir == "" {
		return Hosted{}
	}
	h := Hosted{Dir: dir, TermsURL: os.Getenv("TERMS_URL"), PrivacyURL: os.Getenv("PRIVACY_URL"),
		Terms: strings.TrimSpace(os.Getenv("TERMS_VERSION"))}
	var wrong []string
	refuse := func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) }

	if os.Getenv("DB_PATH") != "" {
		refuse("DB_PATH is set beside HOSTED_DIR: the first is the data file of an install, the second the folder of the service")
	}
	for _, one := range []struct{ name, what string }{
		{"SECRET_KEY", "it signs what a browser is given back"},
		{"BASE_URL", "the address people reach the service at"},
		{"SMTP_HOST", "the service sends email"},
		{"SMTP_FROM", "the sender of its emails"},
	} {
		if os.Getenv(one.name) == "" {
			refuse("%s is not set: %s", one.name, one.what)
		}
	}
	for _, one := range []struct{ name, value string }{{"TERMS_URL", h.TermsURL}, {"PRIVACY_URL", h.PrivacyURL}} {
		switch {
		case one.value == "":
			refuse("%s is not set: the page that somebody accepts at sign-up", one.name)
		case urlsafe.RelativePath(one.value) || !urlsafe.ConfiguredRedirect(one.value):
			refuse("%s has to be an address that starts with http:// or https://, got %q", one.name, one.value)
		}
	}
	if h.Terms == "" {
		refuse("TERMS_VERSION is not set: which version of both somebody accepts, kept with their account")
	}
	if typed := os.Getenv("CONTACT_EMAIL"); typed == "" {
		refuse("CONTACT_EMAIL is not set: the address an owner writes to for more than their plan has")
	} else if address, ok := oneAddress(typed); ok {
		h.Contact = address
	} else {
		refuse("CONTACT_EMAIL has to be one email address, got %q", typed)
	}
	own := strings.FieldsFunc(os.Getenv("OWN_ADDRESSES"), func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	if len(own) == 0 {
		refuse("OWN_ADDRESSES is not set: the addresses of the service itself, which no webhook may reach")
	}
	for _, one := range own {
		p, err := ownRange(one)
		if err != nil {
			refuse("OWN_ADDRESSES has %q, %v", one, err)
		}
		h.Own = append(h.Own, p)
	}
	h.StripeKey, h.StripeWebhookSecret = stripeSettings(refuse)
	if len(wrong) > 0 {
		panic("the hosted service (HOSTED_DIR) does not start:\n  " + strings.Join(wrong, "\n  "))
	}
	if os.Getenv("DIGEST_TO") != "" {
		log.Printf("config: DIGEST_TO is left out: it would send what every organization holds to one address")
	}
	return h
}

// Stripe is Stripe's two as a command reads them: both "" where neither is set, and an error
// that names each setting that is wrong.
func Stripe() (key, secret string, err error) {
	var wrong []string
	key, secret = stripeSettings(func(format string, args ...any) { wrong = append(wrong, fmt.Sprintf(format, args...)) })
	if len(wrong) > 0 {
		return "", "", errors.New(strings.Join(wrong, "; "))
	}
	return key, secret, nil
}

// stripeSettings reads Stripe's two, which come together or not at all. A refusal names the
// setting and never says its value, not a part of it.
func stripeSettings(refuse func(format string, args ...any)) (key, secret string) {
	key, secret = os.Getenv("STRIPE_KEY"), os.Getenv("STRIPE_WEBHOOK_SECRET")
	if key == "" && secret == "" {
		return "", ""
	}
	for _, one := range []struct {
		name, value, what string
		begins            []string
	}{
		{"STRIPE_KEY", key, "Stripe's secret or restricted key", []string{"sk_test_", "sk_live_", "rk_test_", "rk_live_"}},
		{"STRIPE_WEBHOOK_SECRET", secret, "the secret Stripe signs its news with", []string{"whsec_"}},
	} {
		switch {
		case one.value == "":
			refuse("%s is not set, and the other of Stripe's two is: set both or neither", one.name)
		case strings.ContainsFunc(one.value, unicode.IsSpace):
			refuse("%s has a blank or a new line in it", one.name)
		case !slices.ContainsFunc(one.begins, func(b string) bool { return len(one.value) > len(b) && strings.HasPrefix(one.value, b) }):
			refuse("%s is not %s: it starts with %s and goes on", one.name, one.what, strings.Join(one.begins, " or "))
		}
	}
	return key, secret
}

// oneAddress is the email address a setting holds, with something on both sides of its "@".
func oneAddress(typed string) (string, bool) {
	_, address, err := sender.ReadAddress(typed)
	at := strings.LastIndex(address, "@")
	return address, err == nil && at > 0 && at < len(address)-1 && sender.ReadsAsItself(address)
}

// wrapped are the addresses of the new style that carry an old one inside.
var wrapped = []netip.Prefix{netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16")}

// ownRange reads one address or range. What would be left out without a word is refused:
// it would leave a way in.
func ownRange(text string) (netip.Prefix, error) {
	var none netip.Prefix
	var p netip.Prefix
	if strings.Contains(text, "/") {
		parsed, err := netip.ParsePrefix(text)
		if err != nil {
			return none, fmt.Errorf("which is no range of addresses: %w", err)
		}
		p = parsed
	} else {
		a, err := netip.ParseAddr(text)
		if err != nil || a.Zone() != "" {
			return none, fmt.Errorf("which is no address")
		}
		p = netip.PrefixFrom(a, a.BitLen())
	}
	if a := p.Addr(); a.Is4In6() { // an old address, written the new way
		if p.Bits() < 96 {
			return none, fmt.Errorf("which is wider than the old addresses it wraps")
		}
		p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
	}
	for _, w := range wrapped {
		if p.Bits() >= w.Bits() && w.Contains(p.Addr()) {
			return none, fmt.Errorf("which wraps an old address: write that one")
		}
	}
	return p.Masked(), nil
}
