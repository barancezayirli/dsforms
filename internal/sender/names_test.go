package sender_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

// TestWhatNobodySeesOfAName: an email program may show nothing of these, so a name is judged
// without them. A space, a line's end and a letter are there to be seen.
func TestWhatNobodySeesOfAName(t *testing.T) { // ORG-AC8, ORG-D17
	t.Parallel()
	for what, tt := range map[string]struct {
		r              rune
		unseen, hidden bool
	}{
		"a zero width space":              {'\u200B', true, true},
		"a soft hyphen":                   {'\u00AD', true, true},
		"what turns the direction":        {'\u202E', true, true},
		"what sets a part apart":          {'\u2068', true, true},
		"what joins two emoji":            {'\u200D', true, true},
		"a byte order mark":               {'\uFEFF', true, true},
		"a letter of a tag":               {'\U000E0061', true, true},
		"what chooses a picture":          {'\uFE0F', true, true},
		"a joiner of marks":               {'\u034F', true, true},
		"a letter that fills a place":     {'\u3164', true, true},
		"a bell":                          {'\a', false, true},
		"nothing at all":                  {0, false, true},
		"what deletes":                    {'\u007F', false, true},
		"a tab":                           {'\t', false, false},
		"the end of a line":               {'\n', false, false},
		"a space":                         {' ', false, false},
		"a space that breaks no line":     {'\u00A0', false, false},
		"a letter":                        {'a', false, false},
		"an accent, over the one before":  {'\u0301', false, false},
		"a letter of another writing":     {'\u0634', false, false},
		"a picture":                       {'\U0001F600', false, false},
		"the sign for one that is broken": {'\uFFFD', false, false},
	} {
		if unseen, hidden := sender.Unseen(tt.r), sender.Hidden(tt.r); unseen != tt.unseen || hidden != tt.hidden {
			t.Errorf("ORG-AC8 %s (%U) is unseen: %v, and hidden: %v; want %v and %v", what, tt.r, unseen, hidden, tt.unseen, tt.hidden)
		}
	}
}

// TestLettersAreCountedAsTheyAreSeen: the longest name is so many of what a reader sees.
func TestLettersAreCountedAsTheyAreSeen(t *testing.T) { // ORG-AC8
	t.Parallel()
	for what, tt := range map[string]struct {
		in   string
		want int
	}{
		"nothing":                     {"", 0},
		"three letters":               {"Ada", 3},
		"with a space":                {"Ada B", 5},
		"an accent in the letter":     {"\u00e9t\u00e9", 3},
		"an accent beside the letter": {"e\u0301te\u0301", 3},
		"a Korean letter in parts":    {"\u1112\u1161\u11AB", 1},
		"two Hindi letters joined":    {"\u0915\u094D\u0937", 1},
		"a family":                    {"\U0001F469\u200D\U0001F469\u200D\U0001F467", 1},
		"a hand with its skin":        {"\U0001F44D\U0001F3FD", 1},
		"a flag":                      {"\U0001F1F3\U0001F1F4", 1},
		"two flags in a row":          {"\U0001F1F3\U0001F1F4\U0001F1F9\U0001F1F7", 2},
		"a flag and a letter":         {"\U0001F1F3\U0001F1F4a", 2},
	} {
		if got := sender.Letters(tt.in); got != tt.want {
			t.Errorf("ORG-AC8 %s: %+q has %d letters, want %d", what, tt.in, got, tt.want)
		}
	}
}

// TestHowNearAFieldIsToTheUsualOnes: a file has a column for the usual names before others, the
// spelling that is listed first.
func TestHowNearAFieldIsToTheUsualOnes(t *testing.T) { // large exports
	t.Parallel()
	for want, keys := range [][]string{
		{"name", "fullname", "email", "from", "subject", "message", "body", "content"},
		{"Name", "EMAIL", "Full Name", "full_name", "fullName", "Message", "BODY"},
		{"", " name", "username", "company name", "e-mail", "messages", "city"},
	} {
		for _, key := range keys {
			if got := sender.Nearness(key); got != want {
				t.Errorf("%q is %d from a usual name, want %d", key, got, want)
			}
		}
	}
}

// TestAPersonIsCalledByTheNameTheyTyped, and by nothing else: an email that begins with an
// address or a subject in place of a name reads as a mistake.
func TestAPersonIsCalledByTheNameTheyTyped(t *testing.T) { // GRD-AC20
	t.Parallel()
	for what, tt := range map[string]struct {
		data map[string]string
		want string
	}{
		"a name":                         {map[string]string{"name": "Ada", "email": "ada@example.com"}, "Ada"},
		"a full name":                    {map[string]string{"Full Name": "Ada Byron"}, "Ada Byron"},
		"both":                           {map[string]string{"full_name": "Ada Byron", "name": "Ada"}, "Ada"},
		"a name of blanks, and the full": {map[string]string{"name": " \uFEFF", "fullname": "Ada Byron"}, "Ada Byron"},
		"an address alone":               {map[string]string{"email": "ada@example.com", "from": "ada", "subject": "Hello"}, ""},
		"the name of something else":     {map[string]string{"username": "ada1", "company name": "Acme"}, ""},
		"nothing":                        {nil, ""},
	} {
		if got := sender.NameTyped(tt.data); got != tt.want {
			t.Errorf("GRD-AC20 with %s they are called %q, want %q", what, got, tt.want)
		}
	}
}

// TestTheFirstLettersAreWholeOnes: what stands for a person in a circle is so many of what a reader sees.
func TestTheFirstLettersAreWholeOnes(t *testing.T) { // T58
	t.Parallel()
	for what, tt := range map[string]struct {
		in      string
		letters int
		want    string
	}{
		"nothing":                      {"", 1, ""},
		"fewer than asked for":         {"A", 2, "A"},
		"none":                         {"Ada", 0, ""},
		"plain":                        {"Ada", 2, "Ad"},
		"an accent beside the letter":  {"e\u0301te\u0301", 1, "e\u0301"},
		"a family and a letter":        {"\U0001F469\u200D\U0001F469\u200D\U0001F467ab", 2, "\U0001F469\u200D\U0001F469\u200D\U0001F467a"},
		"two flags":                    {"\U0001F1F3\U0001F1F4\U0001F1F9\U0001F1F7", 1, "\U0001F1F3\U0001F1F4"},
		"one letter with marks no end": {"a" + strings.Repeat("\u0301", 1000), 1, "a" + strings.Repeat("\u0301", 31)},
	} {
		if got := sender.First(tt.in, tt.letters); got != tt.want {
			t.Errorf("T58 %s: the first %d of %.40q are %+q, want %+q", what, tt.letters, tt.in, got, tt.want)
		}
	}
}

// TestANameThatIsTooLongEndsAtAWholeLetter, in bytes and in the units of Windows alike.
func TestANameThatIsTooLongEndsAtAWholeLetter(t *testing.T) { // T58
	t.Parallel()
	const family = "\U0001F469\u200D\U0001F469\u200D\U0001F467" // 18 bytes, 8 units
	for what, tt := range map[string]struct {
		in           string
		bytes, units int
		want         string
	}{
		"it fits":                 {"abc", 3, 3, "abc"},
		"too many bytes":          {"abc", 2, 9, "ab"},
		"too many units":          {"abc", 9, 2, "ab"},
		"no half of a letter":     {"a\u4f60", 3, 9, "a"},
		"an accent, by bytes":     {"ae\u0301b", 3, 9, "a"},
		"an accent, by units":     {"ae\u0301b", 9, 2, "a"},
		"an accent that fits":     {"ae\u0301b", 4, 9, "ae\u0301"},
		"a family, by units":      {"a" + family + "b", 99, 8, "a"},
		"a family, by bytes":      {"a" + family + "b", 18, 99, "a"},
		"a family that fits":      {"a" + family + "b", 19, 9, "a" + family},
		"a flag":                  {"a\U0001F1F3\U0001F1F4b", 99, 4, "a"},
		"what is broken stays so": {"a\xffbc", 4, 3, "a\xffb"},
	} {
		if got := sender.Fit(tt.in, tt.bytes, tt.units); got != tt.want {
			t.Errorf("T58 %s: of %+q this keeps %+q, want %+q", what, tt.in, got, tt.want)
		}
	}
}
