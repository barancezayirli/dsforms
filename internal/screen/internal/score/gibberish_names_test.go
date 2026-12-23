package score

import (
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// Tests of the check for random letters against real names and words, and
// against strings made at random. They ask DetailFields, as a submission does, and
// know nothing of how the check decides.
//
// The names are in two files. names_open.txt is there to be read. Nobody who
// works on the check opens names_unseen.txt: it shows whether the check knows
// names or only the names it was tried on, so what it gets wrong is counted
// here, by language, and never named.

// randomIn is the text of value that counts as random letters, if any does.
func randomIn(value string) (string, bool) {
	_, signals := asks(map[string]string{"company": value})
	for _, s := range signals {
		if s.Check == CheckGibberish {
			return s.Match, true
		}
	}
	return "", false
}

// realName is a surname, a company, a place or a word, as people write it.
type realName struct{ language, kind, text string }

func realNames(t *testing.T, file string) []realName {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var names []realName
	for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		part := strings.Split(line, "\t")
		if len(part) != 3 {
			t.Fatalf("%s, line %d: want a language, a kind and a word", file, i+1)
		}
		names = append(names, realName{part[0], part[1], part[2]})
	}
	return names
}

// halves are the two files, and whether a failure may name what is in them.
var halves = []struct {
	file  string
	named bool
}{{"names_open.txt", true}, {"names_unseen.txt", false}}

// worldLanguages are those whose people the check once took for robots, while the
// average over the names of Europe looked well: each has to have names enough
// for a number of its own.
var worldLanguages = strings.Fields("Igbo Yoruba Hausa Zulu Xhosa Swahili Kinyarwanda Shona Sotho Tswana Akan Somali " +
	"Malay Filipino Maori Samoan Nahuatl Quechua Hindi Bengali Tamil Georgian Armenian Korean Chinese Greek Russian " +
	"Ukrainian Arabic Azerbaijani Greenlandic Maltese")

// byLanguage is the names of a file under their languages, and the languages in order.
func byLanguage(names []realName) (map[string][]realName, []string) {
	of := map[string][]realName{}
	for _, n := range names {
		of[n.language] = append(of[n.language], n)
	}
	return of, slices.Sorted(maps.Keys(of))
}

// The list is what the owner's number is about, so it has to stay what the
// criterion says: at least 300 words, at least ten languages, none twice, and
// none so short that the check never looks at it. Of each of worldLanguages it
// has at least 20.
func TestTheListOfRealNamesIsWhatTheCriterionAsksFor(t *testing.T) { // GRD-AC52
	t.Parallel()
	seen := map[string]bool{}
	for _, half := range halves {
		names := realNames(t, half.file)
		languages, _ := byLanguage(names)
		for _, l := range worldLanguages {
			if len(languages[l]) < 20 {
				t.Errorf("%s has %d names of %s, want at least 20", half.file, len(languages[l]), l)
			}
		}
		for _, n := range names {
			if low := strings.ToLower(n.text); seen[low] {
				t.Errorf("%s: a word is in the list twice", half.file)
			} else {
				seen[low] = true
			}
			if len([]rune(n.text)) < 6 {
				t.Errorf("%s: a word has under 6 letters, too short to prove anything", half.file)
			}
		}
		if len(names) < 300 || len(languages) < 10 {
			t.Errorf("%s has %d words of %d languages, want at least 300 of 10", half.file, len(names), len(languages))
		}
	}
}

func TestAtMostTwoInAHundredRealNamesCountAsRandomLetters(t *testing.T) { // GRD-AC52
	t.Parallel()
	for _, half := range halves {
		t.Run(half.file, func(t *testing.T) {
			t.Parallel()
			names := realNames(t, half.file)
			var wrong []string
			for _, n := range names {
				if _, random := randomIn(n.text); random {
					wrong = append(wrong, n.text)
				}
			}
			which := "which ones stays unsaid: this half is the unseen one"
			if half.named {
				which = strings.Join(wrong, " ")
				t.Logf("%d of %d count as random letters: %s", len(wrong), len(names), which)
			}
			if len(wrong)*100 > len(names)*2 {
				t.Errorf("%d of %d count as random letters, at most %d may: %s", len(wrong), len(names), len(names)*2/100, which)
			}
		})
	}
}

// The average hides a language whose names the check doesn't know.
func TestAtMostOneInTenNamesOfALanguageCountAsRandomLetters(t *testing.T) { // GRD-AC52, GRD-R23
	t.Parallel()
	for _, half := range halves {
		t.Run(half.file, func(t *testing.T) {
			t.Parallel()
			of, languages := byLanguage(realNames(t, half.file))
			for _, l := range languages {
				var wrong []string
				for _, n := range of[l] {
					if _, random := randomIn(n.text); random {
						wrong = append(wrong, n.text)
					}
				}
				if len(wrong)*10 > len(of[l]) {
					which := ""
					if half.named {
						which = ": " + strings.Join(wrong, " ")
					}
					t.Errorf("%s: %d of %d count as random letters, at most %d may%s", l, len(wrong), len(of[l]), len(of[l])/10, which)
				}
			}
		})
	}
}

// Every surname of a language with every company and every place of it, as a
// visitor fills in a contact form.
func TestAMessageOfARealSurnameCompanyAndPlaceIsNotHeld(t *testing.T) { // GRD-AC52
	t.Parallel()
	for _, half := range halves {
		t.Run(half.file, func(t *testing.T) {
			t.Parallel()
			of, languages := byLanguage(realNames(t, half.file))
			tried := 0
			for _, l := range languages {
				kinds := map[string][]string{}
				for _, n := range of[l] {
					kinds[n.kind] = append(kinds[n.kind], n.text)
				}
				messages, held, example := 0, 0, ""
				for _, surname := range kinds["surname"] {
					for _, company := range kinds["company"] {
						for _, place := range kinds["place"] {
							messages++
							if holds(map[string]string{"name": surname, "company": company, "address": place}) {
								held++
								if half.named {
									example = ", such as " + surname + ", " + company + ", " + place
								}
							}
						}
					}
				}
				tried += messages
				if messages == 0 && slices.Contains(worldLanguages, l) {
					t.Errorf("%s: no message was tried", l)
				}
				if held > 0 {
					t.Errorf("%s: %d of %d messages are held, want none%s", l, held, messages, example)
				}
			}
			if tried < 1000 {
				t.Fatalf("only %d messages were tried, want at least 1000", tried)
			}
		})
	}
}

func TestAHardSurnameCompanyAndStreetInOneMessageAreNotHeld(t *testing.T) { // GRD-AC52
	t.Parallel()
	for _, m := range []map[string]string{
		{"name": "Anna Schmidt", "company": "Schwarz & Schultz GmbH", "address": "Angstmannstraße 12"},
		{"name": "Grzegorz Brzęczyszczykiewicz", "company": "Szczepański i Wspólnicy", "address": "ul. Świętokrzyska 14, Bydgoszcz"},
		{"name": "Jan Krejčí", "company": "Vrchlický s.r.o.", "address": "Českobrodská 3, Strakonice"},
		{"name": "Rhys Llywelyn", "company": "Gwynedd Crwth Workshop", "address": "Ystradgynlais"},
		{"name": "Ngozi Chukwuemeka", "company": "Nkwocha Ventures", "address": "Nsukka"},
		{"name": "Nkosinathi Mthethwa", "company": "Mkhwanazi Holdings", "address": "Umhlanga"},
		{"name": "MCKNIGHT", "company": "WRIGHT RHYTHMS LTD", "address": "KNIGHTSBRIDGE"},
	} {
		if score, signals := asks(m); score >= DefaultThreshold {
			t.Errorf("%v scores %d and is held: %+v", m, score, signals)
		}
	}
}

func TestANameWithCapitalsInsideIsNoRandomLetters(t *testing.T) { // GRD-R23
	t.Parallel()
	for _, name := range []string{
		"McDonald", "MacLeod", "DeVries", "JavaScript", "PostgreSQL", "YouTube", "McKinsey", "WordPress", "HTML5",
		"GmbH&Co", "ThyssenKrupp", "LinkedIn", "PricewaterhouseCoopers",
	} {
		if text, random := randomIn(name); random {
			t.Errorf("%q counts as random letters: %q", name, text)
		}
	}
}

// Some keyboards and systems send ř as r and a loose háček after it.
func TestANameWrittenWithLooseAccentsIsJudgedLikeAnyOther(t *testing.T) { // GRD-R23
	t.Parallel()
	for _, name := range []string{
		"Dvor\u030ca\u0301kova\u0301", "Szczepan\u0301ski", "Bu\u0308yu\u0308ks\u0327ahin", "Nguye\u0302\u0303n",
		"To\u0308ro\u0308korsza\u0301g", "S\u030cte\u030cpa\u0301nek",
	} {
		if text, random := randomIn(name); random {
			t.Errorf("%q counts as random letters: %q", name, text)
		}
	}
}

// randomLetters is n letters drawn one by one, every letter as likely as any
// other, written as case says, with a digit put in for every four letters when
// digits is set.
func randomLetters(r *rand.Rand, n int, letterCase string, digits bool) string {
	s := make([]rune, n)
	for i := range s {
		s[i] = rune('a' + r.Intn(26))
		if letterCase == "capitals" || letterCase == "first capital" && i == 0 || letterCase == "mixed" && r.Intn(2) == 0 {
			s[i] = unicode.ToUpper(s[i])
		}
	}
	if digits {
		for range n / 4 {
			s = slices.Insert(s, r.Intn(len(s)+1), rune('0'+r.Intn(10)))
		}
	}
	return string(s)
}

// stretched is s with one of its letters, whichever, standing 3 to 10 times in a row.
func stretched(r *rand.Rand, s string) string {
	letters := []rune(s)
	at := r.Intn(len(letters))
	for !unicode.IsLetter(letters[at]) {
		at = r.Intn(len(letters))
	}
	return string(slices.Insert(letters, at, slices.Repeat(letters[at:at+1], 2+r.Intn(8))...))
}

// Also with one letter stretched: a random string doesn't hide behind the rule
// that leaves stretched words alone.
func TestNineInTenRandomStringsCountAsRandomLetters(t *testing.T) { // GRD-AC52, GRD-R23
	t.Parallel()
	const tried = 2000
	for _, n := range []int{8, 12, 20} {
		for _, letterCase := range []string{"small", "first capital", "capitals", "mixed"} {
			for _, digits := range []bool{false, true} {
				for _, stretch := range []bool{false, true} {
					name := fmt.Sprintf("%d letters, %s", n, letterCase)
					if digits {
						name += ", with digits"
					}
					if stretch {
						name += ", one letter stretched"
					}
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						// A seed of its own, so that every kind is the same strings on every run.
						r := rand.New(rand.NewSource(int64(18*1000 + n)))
						found := 0
						var missed []string
						for range tried {
							s := randomLetters(r, n, letterCase, digits)
							if stretch {
								s = stretched(r, s)
							}
							if _, random := randomIn(s); random {
								found++
							} else if len(missed) < 8 {
								missed = append(missed, s)
							}
						}
						if found*10 < tried*9 {
							t.Errorf("%d of %d count as random letters, want at least 9 of 10; missed, for example, %v", found, tried, missed)
						}
					})
				}
			}
		}
	}
}

// People stretch a word to say it louder, and laugh in pairs of letters. A
// letter or a pair that stands three times or more in a row is read as twice.
func TestAStretchedWordIsNoRandomLetters(t *testing.T) { // GRD-R23
	t.Parallel()
	for _, word := range []string{
		"Nooooooooo", "Soooooooo", "Pleeeeeease", "Heyyyyyyyy", "Hmmmmmmmm", "Dankeeeeee", "Süüüüüüper", "Çooooook", "Dziękujęęęęęę",
		"Graciaaaaas", "Goooooooool", "hahahahahaha", "ahahahahahah", "jajajajajaja", "hihihihihihi", "kkkkkkkkkk", "aaaaaaaa", "zzzzzzzzzz",
		"NOOOOOOOOO", "HAHAHAHAHAHA", "SÜÜÜÜÜÜPER", "AAAAAAAA", "OWOWOWOWOWOW",
	} {
		for _, value := range []string{word, word + "!!!", "Hello, I would like a quote, " + word + " thank you."} {
			if text, random := randomIn(value); random {
				t.Errorf("in %q, %q counts as random letters", value, text)
			}
		}
	}
	if m := (map[string]string{"name": "Nooooooooo", "company": "hahahahahaha", "message": "Soooooooo good"}); holds(m) {
		t.Errorf("%v is held", m)
	}
}

func TestALongRunOfOneLetterOrPairIsNoRandomLetters(t *testing.T) { // GRD-R23
	t.Parallel()
	var wrong []string
	for a := 'a'; a <= 'z'; a++ {
		for b := 'a'; b <= 'z'; b++ { // the same letter twice is the run of one letter
			run := strings.Repeat(string(a)+string(b), 100)
			// One letter more ends the run in half a pair.
			for _, value := range []string{run, run + string(a), strings.ToUpper(run)} {
				if _, random := randomIn(value); random {
					wrong = append(wrong, value[:4]+"…")
				}
			}
		}
	}
	if len(wrong) > 0 {
		t.Errorf("%d of %d runs count as random letters, such as %v", len(wrong), 26*26*3, wrong[:min(8, len(wrong))])
	}
}

func TestARandomStringBesideAnOrdinarySentenceIsFoundAndNamed(t *testing.T) { // GRD-R23
	t.Parallel()
	for _, random := range []string{"xKqZjWmB", "zzzxqjvbn", "XKCDQWRTPLM", "Gfngfxr", "qzxv7kjwpt"} {
		for _, message := range []string{
			random + " Hello, I would like a quote for a new kitchen.",
			"Hello, I would like " + random + " a quote for a new kitchen.",
			"Dzień dobry, proszę o wycenę kuchni.\n" + random,
			"McDonald JavaScript " + random,
		} {
			if text, ok := randomIn(message); !ok || text != random {
				t.Errorf("in %q the text found is %q, want %q", message, text, random)
			}
		}
	}
}
