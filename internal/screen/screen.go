// Package screen decides whether a form submission is held for review or
// accepted, and says why.
//
// It is the only package that makes that decision. That is the point of it.
//
// The decision used to be split three ways — the HTTP handler decided what a
// valid sender was, the store decided the form an operator rule was stored in,
// and the matcher decided the form a submission was compared in. Three review
// rounds each found a filter bypass in the seam between two of those owners, and
// each fix closed one seam and left the next. The implementation now lives under
// internal/screen/internal, which Go forbids any other package from importing,
// so the split cannot be recreated: no caller can normalise an address, consult
// the scorer, or match a rule on its own.
//
// Callers hand over what they have — the submitted fields, the client IP, the
// operator's rules, the effective threshold — and get back a verdict. Everything
// the decision needed is an argument and everything it decided is in the return
// value, which is what makes the whole thing characterisable in a golden test
// and fuzzable at a single entry point.
package screen

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/barancezayirli/formward/internal/screen/internal/addr"
	"github.com/barancezayirli/formward/internal/screen/internal/repeat"
	"github.com/barancezayirli/formward/internal/screen/internal/rules"
	"github.com/barancezayirli/formward/internal/screen/internal/score"
)

// DefaultThreshold is the score at or above which a submission is held when
// nothing overrides it. Deliberately conservative: a single weak signal must not
// cross it, because a false positive is expensive to recover.
const DefaultThreshold = score.DefaultThreshold

// MinThreshold and MaxThreshold bound what an operator may set, per instance or
// per form.
//
// They live here rather than at the two places that used to restate the range —
// the form settings handler and config's SPAM_THRESHOLD parsing — because a
// threshold is policy belonging to the decision, and two copies of a policy
// constant is how one of them drifts. Decide clamps to them regardless, so a
// value that reaches it from anywhere else still cannot produce a nonsensical
// verdict.
//
// The floor is 1, not 0: at zero every submission scores at or above the
// threshold and is held with an empty breakdown, which is both useless and
// unexplainable to the operator reading it.
const (
	MinThreshold = 1
	MaxThreshold = 20
)

// Rule kinds and types. These strings are also the CHECK constraint values on
// the filter_rules table, so changing one means a migration.
const (
	KindBlock = rules.KindBlock
	KindAllow = rules.KindAllow

	TypeEmail   = rules.TypeEmail
	TypeDomain  = rules.TypeDomain
	TypeIP      = rules.TypeIP
	TypeCIDR    = rules.TypeCIDR
	TypeKeyword = rules.TypeKeyword
)

// Rule is one operator-defined override, as stored.
type Rule = rules.Rule

// Check identifies which check produced a Signal.
type Check = score.Check

// Signal is one check that fired, and what it contributed to the score.
type Signal = score.Signal

// The complete set of checks. CheckRepeatIP and CheckBlocked are stamped by the
// screener rather than the content scorer, and CheckManual by an operator marking
// an accepted submission as spam, but all are declared with the rest so one list
// is the whole truth.
const (
	CheckMarkup     = score.CheckMarkup
	CheckSQL        = score.CheckSQL
	CheckKeyword    = score.CheckKeyword
	CheckGibberish  = score.CheckGibberish
	CheckURLInName  = score.CheckURLInName
	CheckExtraLinks = score.CheckExtraLinks
	CheckRepeatIP   = score.CheckRepeatIP
	CheckBlocked    = score.CheckBlocked
	CheckManual     = score.CheckManual
)

// AllChecks is every declared Check. Anything walking the set ranges this rather
// than restating it.
var AllChecks = score.AllChecks

// ValidateRule checks a rule value against its type and returns the normalised
// form to store.
//
// Normalising here rather than at the point of storage is what makes matching a
// plain comparison, and — more importantly — it means a rule is stored in
// exactly the form a submission is reduced to. Those being two different
// definitions is what made "Bot <bot@example.com>" invisible to a block rule for
// the address it contains.
//
// What it returns can match some message: a value that could not is refused too.
func ValidateRule(ruleType, value string) (string, error) {
	normal, err := rules.Validate(ruleType, value)
	if err == nil && !rules.CanMatch(Rule{Type: ruleType, Value: normal}) {
		err = fmt.Errorf("no message can match the %s rule for %q", ruleType, normal)
	}
	if err != nil {
		return "", err
	}
	return normal, nil
}

// NewRule gives the value to store for a rule that somebody adds. A rule that
// would do nothing is refused, and the error is the sentence for that person,
// the same wherever the rule was added.
func NewRule(kind, ruleType, value string) (string, error) {
	typed := strings.Join(strings.Fields(value), " ")
	const noSuchKind = "That kind of rule does not exist."
	switch {
	case typed == "":
		return "", errors.New("Type what the rule is for.")
	case kind != KindBlock && kind != KindAllow:
		return "", errors.New(noSuchKind)
	case kind == KindAllow && ruleType == TypeKeyword:
		return "", errors.New(holdsOnly + ".")
	}
	normal, err := ValidateRule(ruleType, value)
	if err == nil {
		return normal, nil
	}
	var what string
	switch ruleType {
	case TypeEmail:
		what = "it is not an email address"
	case TypeDomain:
		what = "it is not a domain such as example.com"
	case TypeIP:
		what = "it is not an IP address"
	case TypeCIDR:
		what = "it is not an address range such as 45.155.204.0/24"
	case TypeKeyword:
		what = "a keyword needs at least two characters"
	default:
		return "", errors.New(noSuchKind)
	}
	return "", errors.New("A rule can't be made of " + typed + ", because " + what + ".")
}

// holdsOnly is why there is no allow rule for a keyword.
const holdsOnly = "A keyword can only hold a message, never let one through"

// SenderAddressAt is the address that a rule about the sender of a message with these fields
// is made from: the one field "email", in any capitals, or where there is no such field the
// field at, which fields.Rules.Address found. "" is no such field. There is none when several
// fields are called "email", or when it holds no address, and none for which a rule would be
// named as dead.
func SenderAddressAt(fields map[string]string, at string) (string, bool) {
	raw, state := addr.SenderAt(fields, at)
	if state != addr.SenderOne {
		return "", false
	}
	address, ok := addr.Canonical(raw)
	if !ok || !rules.CanMatch(Rule{Type: TypeEmail, Value: address}) {
		return "", false
	}
	return address, true
}

// RuleProblem is a stored rule that can never fire.
type RuleProblem struct {
	RuleID string
	Value  string
	Reason string
	// MatchesText says that the rule still matches a field with exactly its
	// text, so it is not true that it matches nothing.
	MatchesText bool
}

// CheckRules reports stored rules that no message of a person can match. It matters
// most for a block rule, which would otherwise be listed as if it protected.
// Such a rule may have been saved by an older version, or typed into one that
// took it. Each reason is for the person who reads the rules page: what is
// wrong, and what to do.
func CheckRules(rs []Rule) []RuleProblem {
	var out []RuleProblem
	for _, r := range rs {
		if reason := deadReason(r); reason != "" {
			matches := (r.Kind == KindAllow || r.Kind == KindBlock) && rules.MatchesText(r)
			out = append(out, RuleProblem{r.ID, r.Value, reason, matches})
		}
	}
	return out
}

// deadReason is "" for a rule that works.
func deadReason(r Rule) string {
	switch {
	case r.Kind != KindAllow && r.Kind != KindBlock:
		return "This is neither a block rule nor an allow rule, so no message is checked against it. Remove it and add it again."
	case r.Kind == KindAllow && r.Type == TypeKeyword:
		return holdsOnly + ", so this rule does nothing. Remove it."
	case rules.CanMatch(r):
		return ""
	case rules.MatchesText(r):
		return "This is not an email address that anyone can write from, so the rule catches no sender. Remove it and add the address on its own, in small letters."
	}
	switch r.Type {
	case TypeEmail:
		return "This is not an email address as a message is checked against it, so the rule matches nothing. Remove it and add the address on its own, in small letters."
	case TypeDomain:
		return "This is not a domain that a message can come from, so the rule matches nothing. Remove it and add the domain on its own, in small letters."
	case TypeIP:
		return "This is not an IP address in its short form, so the rule matches nothing. Remove it and add the address again."
	case TypeCIDR:
		return "This is not an address range such as 192.0.2.0/24, so the rule matches nothing. Remove it and add the range again."
	case TypeKeyword:
		return "This keyword is blank, so it matches nothing. Remove it."
	}
	return "This is a kind of rule that does not exist, so it matches nothing. Remove it and add it again."
}

// Input is everything the decision needs.
type Input struct {
	FormID string
	Fields map[string]string
	// Files has the fields whose value stands for a chosen file, each with the
	// file's name. The name is judged in place of the value, whose other words
	// are not the sender's, as typed text is but for the letters that are no
	// word: a camera's names are none.
	Files map[string]string
	// Apart are the values of the fields that hold several, each by itself: a block rule
	// looks for an address in each, as in a field.
	Apart []string
	// Sender is the field of Fields that has the address of whoever wrote, for an allow rule,
	// where the message has no field "email": fields.Rules.Address finds it.
	Sender    string
	IP        string
	Rules     []Rule
	Threshold int
	// Try names one try of a filled-in form, "" where there is none to tell: a second one of the
	// same is not counted as another message from its IP.
	Try string
}

// Verdict is everything the decision produced.
type Verdict struct {
	// What the repeat check did with this one, for Taken.
	repeated, counted bool

	Hold    bool
	Score   int
	Signals []Signal

	// Threshold is the value actually applied, after clamping.
	//
	// Reported rather than left implicit because the caller persists it: a held
	// submission records the bar it was judged against, and the quarantine meter
	// renders the score against it. Clamping inside Decide without returning the
	// result meant the handler stored its own unclamped number, so a form with a
	// stray threshold of 100 produced a row reading "held — score 20, threshold
	// 100": held at a fifth of its own stated bar, with a breakdown that sums to
	// nothing the operator can reconcile.
	//
	// Before the decision was sealed the handler owned both the clamp and the
	// store call, so they could not disagree. Sealing one without the other is
	// what opened the seam.
	Threshold int

	// Matched reports that an operator rule decided this, and MatchedRuleID names
	// it. The caller counts the hit; screening does not, because that is a
	// database write and this is a pure decision.
	//
	// Two fields rather than testing MatchedRuleID for "": the handler used to
	// gate the hit count on a non-empty id, so a rule with an empty ID would have
	// stopped incrementing the operator's "N blocked" column silently. Unreachable
	// today, since ids are UUIDs — but a lost count is exactly the class of
	// silent wrong number this codebase keeps producing, and a bool makes it a
	// visible bug instead.
	Matched       bool
	MatchedRuleID string
}

// Screener makes the decision. It holds the only mutable state involved — the
// repeat-IP tally — so Decide is otherwise a function of its arguments.
type Screener struct {
	repeats interface {
		SeenTry(formID, ip, try string) (repeated, counted bool)
		Taken(formID, ip, try string, again, repeated, counted bool)
	}
}

// New returns a Screener tracking at most maxTrackedIPs distinct (form, IP)
// pairs. The tally is in-process and does not survive a restart, which is an
// accepted tradeoff rather than an oversight.
func New(maxTrackedIPs int) *Screener {
	return &Screener{repeats: repeat.NewTracker(maxTrackedIPs)}
}

// SenderOK reports whether the submission names exactly one well-formed sender.
//
// Exposed so the handler can reject a malformed submission without owning the
// definition of a sender — that ownership is the thing this package exists to
// hold. Absent is fine (not every form has an email field), and so is a field
// left empty; ambiguous is not,
// because two fields claiming to be the sender means the submitter chooses which
// value is read. A file is no address, whatever it is called.
func (s *Screener) SenderOK(fields, files map[string]string) bool {
	if _, state := addr.SenderAddress(files); state != addr.SenderNone {
		return false
	}
	return addr.SenderValid(fields)
}

// DropEmptyAddress takes an "email" field that was sent empty out of the fields:
// it counts as no address. Ask SenderOK first, which refuses two such fields.
// posted is every value sent under each name; it says false for a field kept
// empty under a name with a value that is filled in.
func (s *Screener) DropEmptyAddress(fields map[string]string, posted map[string][]string) bool {
	return addr.DropEmptySender(fields, posted)
}

// Taken tells what became of a try that Decide judged, once its message is taken: again is
// that it was there already. An input that names no try has nothing to tell.
func (s *Screener) Taken(in Input, v Verdict, again bool) {
	if in.Try != "" {
		s.repeats.Taken(in.FormID, in.IP, in.Try, again, v.repeated, v.counted)
	}
}

// Decide screens one submission.
//
// Order is deliberate: an allow rule wins outright and skips scoring entirely,
// including the repeat-IP check, which is the point of allowlisting a busy
// office NAT. A block rule holds whatever the content scores.
//
// Calling this records the submission against its IP, so it must be called once
// per submission and not, for example, twice to "check" and then "apply".
func (s *Screener) Decide(in Input) Verdict {
	in.Threshold = ClampThreshold(in.Threshold)
	// Recorded unconditionally, before any short-circuit: the tally is also the
	// record, so skipping it behind a content check would undercount an IP
	// whenever scoring caught the submission first.
	repeated, counted := s.repeats.SeenTry(in.FormID, in.IP, in.Try)
	v := decide(in, repeated)
	v.repeated, v.counted = repeated, counted
	return v
}

// ClampThreshold bounds a threshold into the range a verdict can sensibly be
// produced for, and is the single interpretation of an out-of-range value.
//
// Exported because config resolves SPAM_THRESHOLD before any submission exists
// and needs the same answer this does. The bounds and what a value outside them
// means are one policy; sharing only the constants left the two disagreeing.
//
// Callers already clamp — the settings form and config both do — but the
// decision cannot rely on that, because "the callers are correct" is exactly the
// assumption that made the fuzzer's earlier threshold clamp hide this: a zero
// threshold holds everything with no signals, violating the invariant the same
// fuzzer asserts two properties later.
func ClampThreshold(t int) int {
	switch {
	case t < MinThreshold:
		return DefaultThreshold
	case t > MaxThreshold:
		return MaxThreshold
	default:
		return t
	}
}

// decide is the pure core, split out so it can be fuzzed and characterised
// without the tracker's state.
func decide(in Input, repeated bool) Verdict {
	in.Threshold = ClampThreshold(in.Threshold)
	fields := maps.Clone(in.Fields)
	for field, name := range in.Files {
		// A field that is not the message's, one of the program's own, stays out.
		if _, ok := fields[field]; ok {
			fields[field] = name
		}
	}
	matched, ruleHit := rules.MatchFrom(in.Rules, fields, in.Sender, in.Apart, in.IP)

	switch {
	case ruleHit && matched.Kind == rules.KindAllow:
		return Verdict{Matched: true, MatchedRuleID: matched.ID, Threshold: in.Threshold}

	case ruleHit && matched.Kind == rules.KindBlock:
		// The score is stamped at the threshold so the breakdown still adds up,
		// and the single signal carries the same weight — the content itself
		// scored nothing, and the meter should not imply otherwise.
		//
		// Field stays empty: it means "the form field whose value matched", and
		// putting the rule's *type* there rendered "field cidr · matched" to the
		// operator. The label already says a filter rule fired, and Match
		// carries the rule value.
		return Verdict{
			Hold:          true,
			Score:         in.Threshold,
			Signals:       []Signal{{Check: CheckBlocked, Match: matched.Value, Weight: in.Threshold}},
			Matched:       true,
			MatchedRuleID: matched.ID,
			Threshold:     in.Threshold,
		}

	default:
		sc, signals := score.DetailFields(fields, in.Files, rules.Keywords(in.Rules))
		if repeated {
			// Repeat-IP is stateful and lives outside the scorer, so it is
			// stamped here. Weighted at the threshold so it holds on its own —
			// matching the old behaviour, where a repeat IP was an outright
			// drop — while keeping the breakdown's weights summing to the score.
			signals = append(signals, Signal{Check: CheckRepeatIP, Match: in.IP, Weight: in.Threshold})
			sc += in.Threshold
		}
		return Verdict{Hold: sc >= in.Threshold, Score: sc, Signals: signals, Threshold: in.Threshold}
	}
}
