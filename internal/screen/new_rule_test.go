package screen

import "testing"

// Whoever adds a rule, on the page or through an agent, is told in one sentence what
// is wrong with it, and gets no rule that would do nothing.
func TestARuleThatCantWorkIsRefusedWithItsReason(t *testing.T) { // T15-AC2
	t.Parallel()
	const noSuchKind = "That kind of rule does not exist."
	for _, tt := range []struct {
		kind, ruleType, value string
		saved, refused        string
	}{
		{KindBlock, TypeEmail, " Bot <Bot@Example.com> ", "bot@example.com", ""},
		{KindAllow, TypeDomain, "@Example.com", "example.com", ""},
		{KindBlock, TypeIP, "2001:0DB8::0001", "2001:db8::1", ""},
		{KindAllow, TypeCIDR, "45.155.204.7/24", "45.155.204.0/24", ""},
		{KindBlock, TypeKeyword, "Casino", "casino", ""},

		{KindBlock, TypeEmail, "bot@localhost", "", "A rule can't be made of bot@localhost, because it is not an email address."},
		{KindBlock, TypeDomain, " no \n dot ", "", "A rule can't be made of no dot, because it is not a domain such as example.com."},
		{KindAllow, TypeIP, "45.155.204", "", "A rule can't be made of 45.155.204, because it is not an IP address."},
		{KindBlock, TypeCIDR, "45.155.204.0/99", "", "A rule can't be made of 45.155.204.0/99, because it is not an address range such as 45.155.204.0/24."},
		{KindBlock, TypeKeyword, "a", "", "A rule can't be made of a, because a keyword needs at least two characters."},
		{KindBlock, TypeEmail, " \t ", "", "Type what the rule is for."},
		{KindAllow, TypeKeyword, "invoice", "", "A keyword can only hold a message, never let one through."},
		{"mute", TypeEmail, "ada@example.com", "", noSuchKind},
		{KindBlock, "colour", "blue", "", noSuchKind},
		{"", "", "ada@example.com", "", noSuchKind},
	} {
		saved, err := NewRule(tt.kind, tt.ruleType, tt.value)
		var refused string
		if err != nil {
			refused = err.Error()
		}
		if saved != tt.saved || refused != tt.refused {
			t.Errorf("T15-AC2 a rule to %s the %s %q is saved as %q and refused with %q, want %q and %q",
				tt.kind, tt.ruleType, tt.value, saved, refused, tt.saved, tt.refused)
		}
	}
}

// What the program asks before it takes a message: one sender or none, and a file is
// never one.
func TestAMessageIsRefusedWhenItsSenderIsUnclear(t *testing.T) { // T15-AC2, GRD-D27
	t.Parallel()
	for _, tt := range []struct {
		name          string
		fields, files map[string]string
		ok            bool
	}{
		{"no field for an address", map[string]string{"message": "hello"}, nil, true},
		{"one address", map[string]string{"email": "ada@example.com"}, nil, true},
		{"an address left empty", map[string]string{"email": " "}, nil, true},
		{"an empty address and a file called like one", map[string]string{"email": "", "Email": "a.jpg"}, map[string]string{"Email": "a.jpg"}, false},
		{"an empty address and a full one", map[string]string{"email": "", "Email": "ada@example.com"}, nil, false},
		{"one bad address", map[string]string{"email": "call me"}, nil, false},
		{"two fields", map[string]string{"email": "ada@example.com", "Email": "ada@example.com"}, nil, false},
		{"an address and a file elsewhere", map[string]string{"email": "ada@example.com", "photo": "a.jpg"}, map[string]string{"photo": "a.jpg"}, true},
		{"a file called like an address", map[string]string{"EMAIL": "ada@example.com"}, map[string]string{"EMAIL": "ada@example.com"}, false},
	} {
		if got := New(10).SenderOK(tt.fields, tt.files); got != tt.ok {
			t.Errorf("T15-AC2 %s: accepted %v, want %v", tt.name, got, tt.ok)
		}
	}
}

// The third message from one address to one form is held, whatever it says, and its
// breakdown says why. A rule that allows the sender comes before that.
func TestTheThirdMessageFromOnePlaceIsHeld(t *testing.T) { // T15-AC2
	t.Parallel()
	s := New(10)
	message := func(form, ip, text string, rules ...Rule) Verdict {
		return s.Decide(Input{FormID: form, IP: ip, Threshold: 10, Rules: rules,
			Fields: map[string]string{"email": "ada@example.com", "message": text}})
	}
	const plain = "Could you send me the price list?"
	for n := 1; n <= 2; n++ {
		if v := message("f1", "203.0.113.7", plain); v.Hold || v.Score != 0 {
			t.Errorf("T15-AC2 message %d is held: %v, with %d points, want neither", n, v.Hold, v.Score)
		}
	}
	v := message("f1", "203.0.113.7", plain)
	if !v.Hold || v.Score != 10 || len(v.Signals) != 1 || v.Signals[0] != (Signal{Check: CheckRepeatIP, Match: "203.0.113.7", Weight: 10}) {
		t.Errorf("T15-AC2 the third message: held %v, %d points for %+v, want 10 for its address alone", v.Hold, v.Score, v.Signals)
	}
	if v := message("f1", "203.0.113.7", plain, Rule{ID: "r1", Kind: KindAllow, Type: TypeEmail, Value: "ada@example.com"}); v.Hold {
		t.Error("T15-AC2 a sender who is let through is held for coming often")
	}
	for _, other := range [][2]string{{"f2", "203.0.113.7"}, {"f1", "203.0.113.8"}} {
		if v := message(other[0], other[1], plain); v.Hold {
			t.Errorf("T15-AC2 the first message to %s from %s is held", other[0], other[1])
		}
	}
}

// Of a chosen file the name is judged, not the words the program puts behind it, and
// a file in a field that the message doesn't have is not judged at all.
func TestAChosenFileIsJudgedByItsName(t *testing.T) { // T15-AC2
	t.Parallel()
	kept := map[string]string{"photo": "cheap.jpg (file not kept)", "message": "See the photo."}
	rule := func(keyword string) []Rule {
		return []Rule{{ID: "r1", Kind: KindBlock, Type: TypeKeyword, Value: keyword}}
	}
	for _, tt := range []struct {
		name, keyword string
		files         map[string]string
		found         bool
	}{
		{"a word of its name", "cheap", map[string]string{"photo": "cheap.jpg"}, true},
		{"a word of the program", "not kept", map[string]string{"photo": "cheap.jpg"}, false},
		{"a word that somebody typed", "not kept", nil, true},
		{"a field of the program", "secret", map[string]string{"photo": "cheap.jpg", "_redirect": "secret.jpg"}, false},
	} {
		v := New(10).Decide(Input{FormID: "f1", IP: "203.0.113.7", Threshold: 10, Fields: kept, Files: tt.files, Rules: rule(tt.keyword)})
		if got := len(v.Signals) > 0; got != tt.found {
			t.Errorf("T15-AC2 %s: %q is found %v, want %v (%+v)", tt.name, tt.keyword, got, tt.found, v.Signals)
		}
	}
	if kept["photo"] != "cheap.jpg (file not kept)" {
		t.Errorf("T15-AC2 the message itself says %q after it was judged", kept["photo"])
	}
}
