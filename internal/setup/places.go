package setup

import (
	"net/url"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// Places are those that the messages and the visitors of an organization, or of an install, go to
// already. What an agent sets up works at once where it leads to one of them, and waits for a person
// where it does not (design E8 of phase 5).
type Places struct {
	// People are the email addresses of the person that the agent acts for, and of everybody who is
	// in the organization now.
	People []string
	// Left are the addresses of those who are out of it: none of them is known, whatever still
	// writes there.
	Left []string
	// Steps are those of every form, those that are off too.
	Steps []store.Step
	// Twenty says that one is connected.
	Twenty bool
}

// New says whether a step of this kind with this target leads to a place that is not among them.
// Whatever it can't tell is new. A step that is off, as one that waits is, makes no place known.
func (p Places) New(kind store.StepKind, target string) bool {
	switch kind {
	case store.StepEmail:
		return !p.writesTo(target)
	case store.StepSlack, store.StepDiscord, store.StepWebhook:
		return !p.calls(target)
	case store.StepPage:
		return !p.shows(target)
	case store.StepWaitlist:
		return false // the people stay with us
	case store.StepTwenty:
		return !p.Twenty
	}
	return true
}

// on says whether a step that is on is one that match takes.
func (p Places) on(match func(store.Step) bool) bool {
	return slices.ContainsFunc(p.Steps, func(s store.Step) bool { return s.On && match(s) })
}

// writesTo says whether an email already goes to the person that the text names.
func (p Places) writesTo(target string) bool {
	_, ok := p.spelled(target)
	return ok
}

// Spelled is the address of an email step as it is to be stored: where it is known, as whoever
// has it or a step that is on writes it, so that no other spelling of it is written to.
func (p Places) Spelled(target string) string {
	if known, ok := p.spelled(target); ok {
		return known
	}
	return target
}

func (p Places) spelled(target string) (string, bool) {
	to, ok := mailbox(target)
	if !ok {
		return "", false
	}
	is := func(other string) bool {
		known, ok := mailbox(other)
		return ok && known == to
	}
	if slices.ContainsFunc(p.Left, is) {
		return "", false
	}
	if at := slices.IndexFunc(p.People, is); at >= 0 {
		return p.People[at], true
	}
	for _, s := range p.Steps {
		if s.On && s.Kind == store.StepEmail && is(s.Target) {
			return s.Target, true
		}
	}
	return "", false
}

// Gone says whether an email address that was known as that of a member, when before was read,
// is that of nobody in it now.
func Gone(target string, before, after Places) bool {
	to, ok := mailbox(target)
	is := func(other string) bool {
		known, ok := mailbox(other)
		return ok && known == to
	}
	return ok && (slices.ContainsFunc(after.Left, is) || slices.ContainsFunc(before.People, is) && !slices.ContainsFunc(after.People, is))
}

// SameAction says whether two steps of a form do the same for the same messages, however the
// place is written.
func SameAction(a, b store.Step) bool {
	if a.Kind != b.Kind || a.OnlyTag != b.OnlyTag {
		return false
	}
	if a.Kind == store.StepEmail {
		if one, ok := mailbox(a.Target); ok {
			other, ok := mailbox(b.Target)
			return ok && one == other
		}
		return a.Target == b.Target
	}
	return sameWebAddress(a.Target, b.Target)
}

// sameWebAddress says whether two web addresses, or two ids, are one place.
func sameWebAddress(a, b string) bool {
	server, rest, ok := apart(a)
	if !ok {
		return a == b
	}
	otherServer, otherRest, ok := apart(b)
	return ok && server == otherServer && rest == otherRest
}

// mailbox is the one address that an email with this text goes to, in the spelling by which
// addresses are compared.
func mailbox(typed string) (string, bool) {
	_, address, err := sender.ReadAddress(sender.WithoutDot(sender.TrimBlank(typed)))
	if err != nil || !strings.Contains(address, "@") {
		return "", false
	}
	return sender.Folded(address), true
}

// calls says whether messages already go to this address, as a chat or as a webhook.
func (p Places) calls(target string) bool {
	_, _, ok := apart(target)
	return ok && p.on(func(s store.Step) bool {
		if s.Kind != store.StepSlack && s.Kind != store.StepDiscord && s.Kind != store.StepWebhook {
			return false
		}
		return sameWebAddress(s.Target, target)
	})
}

// shows says whether visitors already go to this page: it is our own, or some form leads to exactly
// this one. Another page of a site is another place: on a shared host it can be a stranger's.
func (p Places) shows(target string) bool {
	if target == "" {
		return true
	}
	_, _, full := apart(target)
	return (full || urlsafe.RelativePath(target)) && p.on(func(s store.Step) bool {
		if s.Kind != store.StepPage {
			return false
		}
		if !full {
			return s.Target == target
		}
		return sameWebAddress(s.Target, target)
	})
}

// apart is a full web address as its scheme with its server, and all that stands behind them. How
// the first two are written, and the port that a scheme has anyway, make no other place; everything
// behind them does, since the words of an address can be its password. It is false for anything
// else, and for one with a name before an "@" or a sign that two readers take in two ways.
func apart(typed string) (server, rest string, ok bool) {
	address := strings.TrimSpace(typed)
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return "", "", false
	}
	_, after, found := strings.Cut(address, "://")
	if !found {
		return "", "", false
	}
	end := strings.IndexAny(after, "/?#")
	if end < 0 {
		end = len(after)
	}
	host := after[:end]
	if strings.ContainsAny(host, `@\%`) {
		return "", "", false
	}
	port := ":443"
	if u.Scheme == "http" {
		port = ":80"
	}
	name := strings.TrimSuffix(sender.ASCIILower(host), port)
	// A dot at the end of the name of a server makes no other one of it.
	if at := strings.LastIndex(name, ":"); at >= 0 && !strings.Contains(name[at:], "]") {
		name = strings.TrimSuffix(name[:at], ".") + name[at:]
	} else {
		name = strings.TrimSuffix(name, ".")
	}
	return u.Scheme + "://" + name, after[end:], true
}
