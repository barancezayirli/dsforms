package score

import (
	"sort"
	"strings"
)

// maxMatchRunes bounds Signal.Match. The matched text is attacker-controlled: it
// is persisted to spam_signals and rendered in the quarantine breakdown, so it is
// truncated here at capture rather than left for each render site to remember.
// Rendering still goes through html/template's default escaping — never
// template.HTML.
const maxMatchRunes = 200

// Check identifies the check that produced a Signal.
//
// A defined type rather than a bare string because the documented value set had
// already gone stale on arrival: it omitted repeat_ip, which this package does
// not emit. The values are split — this package emits the content checks, and
// internal/screen stamps repeat_ip and rule — so one authoritative list is the
// only thing that keeps them in step. That list is AllChecks; this comment
// deliberately does not restate it or count it.
//
// internal/handler owns the display mapping and nothing else.
//
// It scans to and from SQL exactly like a string.
type Check string

// The complete set. CheckRepeatIP and CheckBlocked are stamped by the submit
// handler rather than by the scorer, but they are declared here so this list is
// the whole truth.
//
// Anything that needs to walk every rule ranges AllChecks below rather than
// restating the values — a second copy of a value set, maintained by memory, is
// the exact defect this type replaced.
const (
	CheckMarkup     Check = "markup"
	CheckSQL        Check = "sql"
	CheckKeyword    Check = "keyword"
	CheckGibberish  Check = "gibberish"
	CheckURLInName  Check = "url_in_name"
	CheckExtraLinks Check = "extra_links"
	CheckRepeatIP   Check = "repeat_ip"
	CheckBlocked    Check = "rule"

	// CheckManual is an operator saying so, rather than any check firing. It is
	// the only value here that no scorer can produce: it is written when a
	// submission that was already accepted is marked as spam by hand.
	//
	// It is declared with the rest because a signal row's rule column has one
	// value set whatever wrote the row, and the quarantine breakdown renders
	// them all through the same lookup. A held submission with no signal at all
	// reads as "held for no recorded reason", which is exactly the unexplained
	// hold the signals table exists to prevent.
	CheckManual Check = "manual"
)

// AllChecks is every declared Check.
//
// Go does not exhaustiveness-check anything here — not a map literal keyed by
// Check, not a switch — so nothing about the type alone makes a forgotten display
// entry a compile error. This slice is what makes it checkable: the display
// coverage test ranges it, and TestAllChecksIsComplete derives the constant list
// from this package's source so the slice cannot fall behind the constants.
var AllChecks = []Check{
	CheckMarkup,
	CheckSQL,
	CheckKeyword,
	CheckGibberish,
	CheckURLInName,
	CheckExtraLinks,
	CheckRepeatIP,
	CheckBlocked,
	CheckManual,
}

// Signal is one rule hit that contributed to a submission's score.
//
// Signals exist so a held submission can explain itself. Score returns a bare
// int, which is enough to decide whether to hold a submission but not enough to
// review that decision later — and because a false positive is unrecoverable
// once dropped, the review is the point.
type Signal struct {
	// Check is the check that fired.
	Check Check

	// Field is the form field whose value matched, or "" for whole-submission
	// rules such as extra_links.
	Field string

	// Match is the text that fired the rule, truncated to maxMatchRunes.
	//
	// For the fixed-marker rules (markup, sql, keyword) this is the marker
	// itself, lowercased, because matching runs against a lowercased copy of the
	// value and byte offsets into that copy are not portable back to the
	// original: strings.ToLower is not *byte*-length-preserving (İ is two bytes
	// and lowers to a one-byte "i"), so an index found in the lowered copy can
	// land mid-rune in the original. Only gibberish and url_in_name, which read
	// the original string directly, carry the submitter's own casing.
	Match string

	// Weight is the number of points this hit contributed. It is stamped from
	// the weight constants rather than hardcoded, so retuning a constant flows
	// through to the stored rows and the UI without touching either.
	Weight int
}

// Detail returns a submission's weighted spam score alongside every rule hit
// that contributed to it. Higher is spammier. All matching is case-insensitive.
//
// The signals are ordered deterministically — fields sorted by name, rules
// within a field in evaluation order, and the whole-submission extra_links hit
// last. Determinism is not cosmetic: Go randomizes map iteration, so ranging
// over data directly would return a differently-ordered breakdown on every call
// for the same submission, and the quarantine panel renders signals in exactly
// the order given here.
//
// The weights always sum to the score. The breakdown panel shows both, and a
// breakdown that does not add up to the number beside it is worse than none.
func Detail(data map[string]string) (int, []Signal) {
	return DetailWith(data, nil)
}

// DetailWith is Detail plus operator-supplied keywords, which the screener
// takes from the operator's rules.
//
// Custom keywords score at the same keywordWeight as the built-in list rather
// than short-circuiting to a hold. That is deliberate and is the whole reason
// they run through the scorer: it preserves the rule that a single keyword hit
// never holds a submission on its own, so an operator who adds an overly broad
// word does not silently start losing real mail. An operator who genuinely
// wants an instant hold has block rules for that.
func DetailWith(data map[string]string, extraKeywords []string) (int, []Signal) {
	return DetailFields(data, nil, extraKeywords)
}

// DetailFields is DetailWith for a message with files: the value in data of a
// field in files is a file's name, which the check for gibberish leaves out.
func DetailFields(data, files map[string]string, extraKeywords []string) (int, []Signal) {
	keywords := spamKeywords
	if len(extraKeywords) > 0 {
		// Deduplicate against the built-in list and against itself, or a
		// keyword supplied twice would score twice for one hit.
		seen := make(map[string]bool, len(spamKeywords)+len(extraKeywords))
		for _, kw := range spamKeywords {
			seen[kw] = true
		}
		keywords = append([]string(nil), spamKeywords...)
		for _, kw := range extraKeywords {
			kw = strings.ToLower(strings.TrimSpace(kw))
			if kw == "" || seen[kw] {
				continue
			}
			seen[kw] = true
			keywords = append(keywords, kw)
		}
	}

	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	score := 0
	links := 0
	var signals []Signal

	for _, key := range keys {
		value := data[key]
		lower := strings.ToLower(value)

		// Count distinct links. "http" matches http:// and https://; "www."
		// catches scheme-less URLs; subtract "//www." so a scheme+www URL
		// (e.g. https://www.example.com) counts once, not twice.
		links += strings.Count(lower, "http") + strings.Count(lower, "www.") - strings.Count(lower, "//www.")

		// HTML/BBCode link markup — each match alone is enough to hold.
		// Repeats of one marker collapse into a single signal carrying their
		// combined weight: three anchors are one reason, not three, and the
		// breakdown renders one box per signal.
		for _, marker := range markupLinkMarkers {
			if n := strings.Count(lower, marker); n > 0 {
				weight := markupWeight * n
				score += weight
				signals = append(signals, Signal{Check: CheckMarkup, Field: key, Match: marker, Weight: weight})
			}
		}

		// SQL injection probe — same tier as markup; these strings do not occur
		// in real prose.
		for _, marker := range sqlInjectionMarkers {
			if n := strings.Count(lower, marker); n > 0 {
				weight := markupWeight * n
				score += weight
				signals = append(signals, Signal{Check: CheckSQL, Field: key, Match: marker, Weight: weight})
			}
		}

		// High-confidence keyword hits, once per keyword however often it recurs.
		for _, kw := range keywords {
			if strings.Contains(lower, kw) {
				score += keywordWeight
				signals = append(signals, Signal{Check: CheckKeyword, Field: key, Match: kw, Weight: keywordWeight})
			}
		}

		// A URL inside a name-like field.
		if nameFieldKeys[strings.ToLower(key)] && containsLink(lower) {
			score += urlInNameWeight
			signals = append(signals, Signal{
				Check: CheckURLInName, Field: key, Match: truncateMatch(value), Weight: urlInNameWeight,
			})
		}

		// Gibberish/synthetic-looking field value. Deliberately checked against
		// the original-case value, not lower — lowercasing would destroy the
		// case-transition signal the heuristic relies on.
		_, isFile := files[key]
		if token, ok := gibberishToken(value); ok && !isFile {
			score += gibberishWeight
			signals = append(signals, Signal{
				Check: CheckGibberish, Field: key, Match: truncateMatch(token), Weight: gibberishWeight,
			})
		}
	}

	// Each link past the first. One signal for the whole submission, not one per
	// link: the pile-up is the evidence, and no single field owns it.
	if links > 1 {
		weight := extraLinkWeight * (links - 1)
		score += weight
		signals = append(signals, Signal{Check: CheckExtraLinks, Weight: weight})
	}

	return score, signals
}

// truncateMatch bounds submitter-supplied text at maxMatchRunes, counting runes
// rather than bytes so a multi-byte value is never cut mid-character.
func truncateMatch(s string) string {
	runes := []rune(s)
	if len(runes) <= maxMatchRunes {
		return s
	}
	return string(runes[:maxMatchRunes])
}
