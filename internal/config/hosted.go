package config

import (
	"errors"
	"fmt"
	"log"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// Hosted is the settings of the hosted service. Its Dir is empty for an install.
type Hosted struct {
	Dir     string         // HOSTED_DIR, the folder with every database
	Own     []netip.Prefix // OWN_ADDRESSES, the service's own network: no webhook goes there
	Contact string         // CONTACT_EMAIL, where an owner asks for more
	Owner   string         // SERVICE_OWNER, the account that may let an agent run the service; empty for nobody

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

	// OPENPANEL_URL, OPENPANEL_CLIENT_ID and OPENPANEL_CLIENT_SECRET, all empty where nothing is counted.
	OpenPanelURL, OpenPanelID, OpenPanelSecret string
}

// Helper is a company that helps to run the service. A setting has it as "name | place | what for |
// messages", or "no messages" at the end where it never comes near what is sent through a form.
type Helper struct {
	Name, Place, For string
	Messages         bool
}

// BackupDays is KEEP_BACKUPS_DAYS as a command reads it, and an error that names it where it is
// missing or wrong.
func BackupDays() (int, error) {
	var why error
	days := daysSetting("KEEP_BACKUPS_DAYS", fewestBackupDays, func(format string, args ...any) { why = fmt.Errorf(format, args...) })
	return days, why
}

// The fewest and the most days that something is kept. The pages say "days", so one is not enough.
// A copy stays a week at least: whoever finds that something is wrong needs one from before it.
// The most is ten years.
const fewestDays, fewestBackupDays, mostDays = 2, 7, 10 * 365

// daysSetting reads a number of days. A refusal names the setting and never says its value.
func daysSetting(name string, fewest int, refuse func(format string, args ...any)) int {
	typed := os.Getenv(name)
	if blank(typed) {
		refuse("%s is not set: how many days it is kept", name)
		return 0
	}
	days, err := strconv.Atoi(typed)
	if err != nil || days < fewest || days > mostDays {
		refuse("%s has to be a whole number of days from %d to %d", name, fewest, mostDays)
		return 0
	}
	return days
}

// blank says that nothing of a text is left without its blanks and the signs that can't be seen.
func blank(text string) bool {
	return strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || sender.Hidden(r) }) == ""
}

// lineSetting reads a setting that the legal pages show: one line, with nothing that turns the
// direction of what follows.
func lineSetting(name, what string, refuse func(format string, args ...any)) string {
	typed := os.Getenv(name)
	switch {
	case blank(typed):
		refuse("%s is not set: %s", name, what)
	case strings.ContainsFunc(typed, sender.BreaksOrTurns):
		refuse("%s has a new line or a sign that can't be seen in it", name)
	default:
		return strings.TrimSpace(typed)
	}
	return ""
}

// helper reads "name | place | what for | messages", or "no messages" at the end.
func helper(text string) (Helper, bool) {
	parts := strings.Split(text, "|")
	if len(parts) != 4 {
		return Helper{}, false
	}
	for i := range parts {
		if parts[i] = strings.TrimSpace(parts[i]); blank(parts[i]) {
			return Helper{}, false
		}
	}
	h := Helper{Name: parts[0], Place: parts[1], For: parts[2], Messages: parts[3] == "messages"}
	return h, h.Messages || parts[3] == "no messages"
}

const aHelper = "name | place | what for | messages, or no messages at the end"

// helpers reads who helps to run the service: the server, the email, then the others. The
// first two have every message, so they can't say that they come near none.
func helpers(refuse func(format string, args ...any)) (all []Helper) {
	for _, one := range []struct{ name, what string }{
		{"HELPER_SERVER", "the company whose server it runs on, as " + aHelper},
		{"HELPER_EMAIL", "the company that sends its emails, as " + aHelper},
	} {
		typed := lineSetting(one.name, one.what, refuse)
		if typed == "" {
			continue
		}
		h, ok := helper(typed)
		if !ok || !h.Messages {
			refuse("%s has to be name | place | what for | messages: every message goes through it", one.name)
		}
		all = append(all, h)
	}
	if blank(os.Getenv("HELPER_OTHERS")) {
		return all
	}
	others := lineSetting("HELPER_OTHERS", "", refuse)
	if others == "" {
		return all
	}
	for _, typed := range strings.Split(others, ";") {
		if blank(typed) {
			continue
		}
		h, ok := helper(typed)
		if !ok {
			refuse("HELPER_OTHERS has to be %s, one after another with ; between", aHelper)
			break
		}
		all = append(all, h)
	}
	return all
}

var aCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// oneSlashOff is an address without the "/" after its host, where that is all that stands there:
// every address that is shown is this one with a path after it. Anything else is as it was.
func oneSlashOff(address string) string {
	if at, err := url.Parse(address); err == nil && at.Path == "/" && at.RawQuery == "" && at.Fragment == "" {
		return strings.TrimSuffix(address, "/")
	}
	return address
}

// theAddress is BASE_URL of the service, its scheme in small letters and without one "/" at its
// end. It is a host and no more, since every address of the service is made by adding a path to
// it. Whoever signs in there types a password, so it is https, but on the computer the service
// runs on.
func theAddress(typed string) (string, bool) {
	at, err := url.Parse(typed)
	if err != nil || at.User != nil || at.Opaque != "" || at.Hostname() == "" ||
		at.RawQuery != "" || at.ForceQuery || strings.Contains(typed, "#") || at.Path != "" && at.Path != "/" {
		return "", false
	}
	own := slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, at.Hostname())
	if at.Scheme != "https" && (at.Scheme != "http" || !own) {
		return "", false
	}
	_, rest, is := strings.Cut(typed, "://")
	return oneSlashOff(at.Scheme + "://" + rest), is
}

// unused are the settings that the pages of our own took the place of.
var unused = []string{"TERMS_URL", "PRIVACY_URL", "TERMS_VERSION"}

// loadHosted reads what the hosted service needs besides the settings of an install, and BASE_URL
// as the service takes it; without HOSTED_DIR it reads nothing. It panics with everything that is
// missing or wrong at once, so that nobody has to start it again and again to learn what it asks
// for.
func loadHosted() (Hosted, string) {
	dir := os.Getenv("HOSTED_DIR")
	if dir == "" {
		return Hosted{}, ""
	}
	h := Hosted{Dir: dir}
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
	base := os.Getenv("BASE_URL")
	if address, ok := theAddress(base); ok {
		base = address
	} else if base != "" {
		refuse("BASE_URL has to be https:// and a host, with nothing after it and no name or password in it: only localhost, 127.0.0.1 and [::1] are reached with http://")
	}
	h.Name = lineSetting("SERVICE_NAME", "who runs the service, as the legal pages name them", refuse)
	if h.Kind = lineSetting("SERVICE_KIND", "person or company", refuse); h.Kind != "" && h.Kind != "person" && h.Kind != "company" {
		refuse("SERVICE_KIND has to be person or company")
	}
	h.Address = lineSetting("SERVICE_ADDRESS", "where they get post, on one line", refuse)
	h.Law = lineSetting("SERVICE_LAW", "the place whose law holds", refuse)
	if h.Currency = lineSetting("SERVICE_CURRENCY", "the currency of what is answered for, as USD", refuse); h.Currency != "" && !aCurrency.MatchString(h.Currency) {
		refuse("SERVICE_CURRENCY has to be three capital letters, as USD")
	}
	h.Helpers = helpers(refuse)
	h.KeepBackups = daysSetting("KEEP_BACKUPS_DAYS", fewestBackupDays, refuse)
	h.KeepLogs = daysSetting("KEEP_LOGS_DAYS", fewestDays, refuse)
	h.KeepVisits = daysSetting("KEEP_VISITS_DAYS", fewestDays, refuse)
	if typed := os.Getenv("CONTACT_EMAIL"); typed == "" {
		refuse("CONTACT_EMAIL is not set: the address an owner writes to for more than their plan has")
	} else if address, ok := oneAddress(typed); ok {
		h.Contact = address
	} else {
		refuse("CONTACT_EMAIL has to be one email address, got %q", typed)
	}
	// What was typed isn't repeated: it may be somebody's address, and this goes to the log.
	if typed := sender.TrimBlank(os.Getenv("SERVICE_OWNER")); typed != "" {
		if address, ok := oneAddress(typed); ok && !strings.ContainsFunc(typed, sender.Hidden) {
			h.Owner = address
		} else {
			refuse("SERVICE_OWNER has to be one email address, that of the account that may let an agent run the service")
		}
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
	h.OpenPanelURL, h.OpenPanelID, h.OpenPanelSecret = openPanelSettings(refuse)
	if len(wrong) > 0 {
		panic("the hosted service (HOSTED_DIR) does not start:\n  " + strings.Join(wrong, "\n  "))
	}
	if os.Getenv("DIGEST_TO") != "" {
		log.Printf("config: DIGEST_TO is left out: it would send what every organization holds to one address")
	}
	if set := slices.DeleteFunc(slices.Clone(unused), func(name string) bool { return os.Getenv(name) == "" }); len(set) > 0 {
		log.Printf("config: %s: not used any more, the service has its own legal pages", strings.Join(set, ", "))
	}
	return h, base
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
	set, sound := together(refuse, "the other of Stripe's two is: set both or neither", "STRIPE_KEY", "STRIPE_WEBHOOK_SECRET")
	for i, one := range []struct {
		name, what string
		begins     []string
	}{
		{"STRIPE_KEY", "Stripe's secret or restricted key", []string{"sk_test_", "sk_live_", "rk_test_", "rk_live_"}},
		{"STRIPE_WEBHOOK_SECRET", "the secret Stripe signs its news with", []string{"whsec_"}},
	} {
		value := set[i]
		if sound[i] && !slices.ContainsFunc(one.begins, func(b string) bool { return len(value) > len(b) && strings.HasPrefix(value, b) }) {
			refuse("%s is not %s: it starts with %s and goes on", one.name, one.what, strings.Join(one.begins, " or "))
		}
	}
	return set[0], set[1]
}

// together reads settings that come all or none. A refusal names the setting and never says its
// value; missing is what it says of one that is not set. sound says which of them hold a value
// with no blank in it, and none does where none is set.
func together(refuse func(format string, args ...any), missing string, names ...string) (values []string, sound []bool) {
	values, sound = make([]string, len(names)), make([]bool, len(names))
	for i, name := range names {
		values[i] = os.Getenv(name)
	}
	if !slices.ContainsFunc(values, func(v string) bool { return v != "" }) {
		return values, sound
	}
	for i, value := range values {
		switch {
		case value == "":
			refuse("%s is not set, and %s", names[i], missing)
		case strings.ContainsFunc(value, unicode.IsSpace):
			refuse("%s has a blank or a new line in it", names[i])
		default:
			sound[i] = true
		}
	}
	return values, sound
}

// openPanelSettings reads OpenPanel's three, which come together or not at all. The secret goes
// with every event, so the address is one that theAddress takes: https, but on this computer. A
// refusal names the setting and never says its value.
func openPanelSettings(refuse func(format string, args ...any)) (address, id, secret string) {
	set, _ := together(refuse, "another of OpenPanel's three is: set all of them or none", "OPENPANEL_URL", "OPENPANEL_CLIENT_ID", "OPENPANEL_CLIENT_SECRET")
	address, id, secret = set[0], set[1], set[2]
	if address != "" {
		taken, ok := theAddress(address)
		if !ok {
			refuse("OPENPANEL_URL has to be https:// and a host, with nothing after it and no name or password in it: only localhost, 127.0.0.1 and [::1] are reached with http://")
		}
		address = taken
	}
	return address, id, secret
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
