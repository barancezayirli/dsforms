package weekly

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// What a report is, and what the other end takes for one (T70 of phase 6; LCH-R8, LCH-AC8, E18). What is expected comes from the
// picture settings.analytics.on (planning/design/batch-4), byte for byte, and from what was decided for the task.

// TestAReportIsAsItIsDrawn: the same bytes go out and stand on the page, so they are written to be read.
func TestAReportIsAsItIsDrawn(t *testing.T) { // LCH-AC8, settings.analytics.on
	t.Parallel()
	for _, tt := range []struct {
		of   Report
		want string
	}{
		{Report{Version: "4.0.0", Forms: 4, Messages: 214, Features: []Feature{Waitlists, Agents}},
			"{\n  \"version\": \"4.0.0\",\n  \"forms\": 4,\n  \"messages\": 214,\n  \"features\": [\"waitlists\", \"agents\"]\n}"},
		{Report{Version: "dev"},
			"{\n  \"version\": \"dev\",\n  \"forms\": 0,\n  \"messages\": 0,\n  \"features\": []\n}"},
		{Report{Version: "4.1.0-rc.2", Forms: 1_000_000_000, Messages: 1_000_000_000, Features: []Feature{"twenty"}},
			"{\n  \"version\": \"4.1.0-rc.2\",\n  \"forms\": 1000000000,\n  \"messages\": 1000000000,\n  \"features\": [\"twenty\"]\n}"},
	} {
		if got := tt.of.Body(); got != tt.want {
			t.Errorf("LCH-AC8 %+v goes out as\n%s\nwant\n%s", tt.of, got, tt.want)
		}
		if got, err := Read([]byte(tt.want)); err != nil || got.Version != tt.of.Version || got.Forms != tt.of.Forms || got.Messages != tt.of.Messages || !slices.Equal(got.Features, tt.of.Features) {
			t.Errorf("LCH-R8 it is read as %+v, %v, want %+v", got, err, tt.of)
		}
	}
}

// TestWhateverAnInstallHasItsReportIsTaken: or it would be refused every day for good. Nothing gets in by the version that somebody
// built it with.
func TestWhateverAnInstallHasItsReportIsTaken(t *testing.T) { // LCH-R8, LCH-AC8
	t.Parallel()
	versions := []string{"4.0.0", "4.0.0-rc.1", "dev", "", "v4.0.0", "zz-of-somebody@people.example", "4.0", "4.0.0+zz", "\"}", "4.0.0\n", strings.Repeat("4", 9000), "\xff", "４.０.０"}
	numbers := []int64{0, 1, 214, Most - 1, Most, Most + 1, 1 << 53, 1<<53 + 1, math.MaxInt64, -1, math.MinInt64}
	features := append(slices.Clone(Features), "zz-made-up", "", "Waitlists", "waitlists\"")
	random := rand.New(rand.NewPCG(7, 70))
	for range 3000 {
		r := Report{Version: versions[random.IntN(len(versions))], Forms: numbers[random.IntN(len(numbers))], Messages: numbers[random.IntN(len(numbers))]}
		for range random.IntN(20) {
			r.Features = append(r.Features, features[random.IntN(len(features))])
		}
		body := r.Body()
		if len(body) > MostBytes || strings.Contains(body, "zz") {
			t.Fatalf("LCH-R8 of %+v goes out %.300q", r, body)
		}
		got, err := Read([]byte(body))
		if err != nil {
			t.Fatalf("LCH-R8 %q is sent and isn't taken: %v", body, err)
		}
		want := Report{Version: "dev", Forms: min(max(r.Forms, 0), Most), Messages: min(max(r.Messages, 0), Most)}
		if r.Version == "4.0.0" || r.Version == "4.0.0-rc.1" {
			want.Version = r.Version
		}
		for _, one := range Features {
			if slices.Contains(r.Features, one) {
				want.Features = append(want.Features, one)
			}
		}
		if got.Version != want.Version || got.Forms != want.Forms || got.Messages != want.Messages || !slices.Equal(got.Features, want.Features) {
			t.Fatalf("LCH-R8 %+v arrives as %+v, want %+v", r, got, want)
		}
	}
}

// TestNothingElseIsTaken, and the reason repeats nothing of it: it is said to whoever sent it, and may stand in a log.
func TestNothingElseIsTaken(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	const good = `{"version": "4.0.0", "forms": 4, "messages": 214, "features": ["waitlists", "agents"]}`
	with := func(was, is string) string {
		if strings.Count(good, was) != 1 {
			t.Fatalf("%q stands %d times in the report that is changed", was, strings.Count(good, was))
		}
		return strings.Replace(good, was, is, 1)
	}
	if _, err := Read([]byte(good)); err != nil {
		t.Fatalf("LCH-R8 a report on one line is refused, so this tests nothing: %v", err)
	}
	for what, body := range map[string]string{
		"nothing": "", "a blank": " ", "null": "null", "a list": "[]", "a list of one": "[" + good + "]", "a text": `"zz-word"`, "a number": "4", "no JSON": "zz-word", "a form": "version=4.0.0&forms=4",
		"an empty object": "{}", "one that breaks off": strings.TrimSuffix(good, "}"), "two": good + good, "more behind it": good + " zz-word", "a zero behind it": good + "\x00",
		"a field more": with(`"forms"`, `"zz-word": "zz-word", "forms"`), "an address": with(`"forms"`, `"address": "zz-word.example", "forms"`), "a field twice": with(`"forms"`, `"forms": 3, "forms"`), "a field in capitals": with(`"forms"`, `"Forms"`),
		"a field twice, once in capitals": with(`"forms"`, `"FORMS": 3, "forms"`),
		"no version":                      with(`"version": "4.0.0", `, ``), "no forms": with(`"forms": 4, `, ``), "no messages": with(`"messages": 214, `, ``), "no features": with(`, "features": ["waitlists", "agents"]`, ``),
		"a version that is null": with(`"4.0.0"`, `null`), "forms that are null": with(`"forms": 4`, `"forms": null`), "features that are null": with(`["waitlists", "agents"]`, `null`),
		"fewer than none": with(`"forms": 4`, `"forms": -1`), "fewer messages than none": with(`214`, `-214`), "too many": with(`"forms": 4`, `"forms": 1000000001`), "too many messages": with(`214`, `1000000001`),
		"more than JSON holds": with(`214`, `9007199254740993`), "more than a number holds": with(`214`, `18446744073709551830`), "a very long one": with(`214`, strings.Repeat("9", 400)), "a very large one": with(`214`, `1e400`),
		"a half": with(`214`, `214.5`), "one with a point": with(`214`, `214.0`), "one with a power": with(`214`, `2e2`), "a number as a text": with(`214`, `"214"`), "a yes": with(`214`, `true`),
		"an empty version": with(`4.0.0`, ``), "words": with(`4.0.0`, `zz-word`), "an address as the version": with(`4.0.0`, `zz-word.example`), "a link": with(`4.0.0`, `https://zz-word.example/`), "code": with(`4.0.0`, `<script>zz-word</script>`),
		"a version with a blank": with(`4.0.0`, `4.0.0 `), "with a line": with(`4.0.0`, `4.0.0\n`), "with two numbers": with(`4.0.0`, `4.0`), "with four": with(`4.0.0`, `4.0.0.0`), "with a word behind it": with(`4.0.0`, `4.0.0-zz-word`), "with a long number": with(`4.0.0`, `4.0.`+strings.Repeat("1", 60)), "that is a number": with(`"4.0.0"`, `4`),
		"other digits":      with(`4.0.0`, `٤.0.0`),
		"a made-up feature": with(`"agents"`, `"zz-word"`), "an empty one": with(`"agents"`, `""`), "one in capitals": with(`"agents"`, `"Agents"`), "one twice": with(`"agents"`, `"waitlists"`), "a feature that is a number": with(`"agents"`, `4`), "a feature that is null": with(`"agents"`, `null`), "a list in the list": with(`"agents"`, `["agents"]`),
		"features as a text": with(`["waitlists", "agents"]`, `"agents"`), "features as an object": with(`["waitlists", "agents"]`, `{"agents": true}`),
		"signs that are none": with(`4.0.0`, "4.0.0\xff"), "a deep one": strings.Repeat("[", 4000), "a long one": good + strings.Repeat(" ", MostBytes),
	} {
		got, err := Read([]byte(body))
		if err == nil {
			t.Errorf("LCH-R8 %s is taken as %+v: %.200q", what, got, body)
			continue
		}
		if !reflect.DeepEqual(got, Report{}) {
			t.Errorf("LCH-R8 %s is refused, and %+v is given all the same", what, got)
		}
		if why := err.Error(); strings.Contains(why, "zz-word") || strings.Contains(why, "214") || len(why) > 200 {
			t.Errorf("LCH-R8 why %s is refused repeats it: %q", what, why)
		}
	}
}

// TestTheFeaturesAreOneShortList that both ends go by: each is there once, by a plain word, and all of them fit into a report.
func TestTheFeaturesAreOneShortList(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	want := []Feature{"waitlists", "freebies", "fields", "tags", "rules", "chats", "webhooks", "twenty", "email", "digest", "agents"}
	if !slices.Equal(Features, want) || len(Features) > 12 {
		t.Errorf("LCH-R8 the features are %q, want %q", Features, want)
	}
	body := Report{Version: "4.0.0-rc.99", Forms: Most, Messages: Most, Features: Features}.Body()
	if len(body) > MostBytes || !json.Valid([]byte(body)) {
		t.Errorf("LCH-R8 with everything on it is %d bytes long: %s", len(body), body)
	}
}

// TestItIsSentToTheServiceAlone: with https, to the address that the other end answers at, and nothing of an install in it.
func TestItIsSentToTheServiceAlone(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	at, err := url.Parse(Address)
	if err != nil || at.Scheme != "https" || at.Host == "" || at.Path != Path || at.RawQuery != "" || at.User != nil || at.Fragment != "" || at.Port() != "" {
		t.Errorf("LCH-R8 it is sent to %q, want https, a domain and %s", Address, Path)
	}
}

// TestWhenAReportIsDue is the rule by itself, on both sides of each moment.
func TestWhenAReportIsDue(t *testing.T) { // LCH-R8, LCH-AC8, E18
	t.Parallel()
	now := time.Date(2026, time.December, 22, 9, 0, 0, 0, time.UTC)
	const day, week = 24 * time.Hour, 7 * 24 * time.Hour
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	taken := func(d time.Duration) State {
		return State{On: true, Sent: "{}", SentAt: ago(d), Tried: ago(d), Last: Arrived}
	}
	unknown := func(d time.Duration) State {
		return State{On: true, Sent: "{}", SentAt: ago(d), Tried: ago(d), Last: Unknown}
	}
	notGone := func(d time.Duration) State { return State{On: true, Tried: ago(d), Last: NotGone} }
	for what, tt := range map[string]struct {
		s    State
		want bool
	}{
		"off, never on":                      {State{}, false},
		"off, one was taken long ago":        {State{Sent: "{}", SentAt: ago(9 * week), Tried: ago(9 * week), Last: Arrived}, false},
		"off, one never left":                {State{Tried: ago(3 * day), Last: NotGone}, false},
		"on, none went":                      {State{On: true}, true},
		"one was taken now":                  {taken(0), false},
		"a day ago":                          {taken(day), false},
		"a second less than a week ago":      {taken(week - time.Second), false},
		"a week ago":                         {taken(week), true},
		"a year ago, the program didn't run": {taken(52 * week), true},
		"one never left now":                 {notGone(0), false},
		"one never left 22 hours ago":        {notGone(22 * time.Hour), false},
		// The looks are an hour apart: due only after a whole day, it would come after up to 25 hours.
		"one never left 23 hours ago": {notGone(23 * time.Hour), true},
		"one never left a day ago":    {notGone(day), true},
		"after one that was taken, a day ago": {
			State{On: true, Sent: "{}", SentAt: ago(week + day), Tried: ago(day), Last: NotGone}, true},
		"after one that was taken, an hour ago": {
			State{On: true, Sent: "{}", SentAt: ago(week + time.Hour), Tried: ago(time.Hour), Last: NotGone}, false},
		"one left an hour ago, and nobody knows more": {unknown(time.Hour), false},
		"one left 22 hours ago":                       {unknown(22 * time.Hour), false},
		"one left 23 hours ago":                       {unknown(23 * time.Hour), true},
		// The clock was set back since.
		"one was taken in an hour from now": {taken(-time.Hour), false},
		"one was taken in a year from now":  {taken(-52 * week), true},
		"one never left in a year from now": {notGone(-52 * week), true},
	} {
		if got := tt.s.Due(now); got != tt.want {
			t.Errorf("E18 %s: due is %v, want %v", what, got, tt.want)
		}
	}
	// A clock that says a day before there was this release is wrong, whatever stands there: many a small computer begins in 1970.
	for _, wrong := range []time.Time{{}, time.Unix(0, 0), time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, time.November, 30, 23, 59, 59, 0, time.UTC)} {
		for what, s := range map[string]State{"none went": {On: true}, "one was taken": taken(0), "one never left": notGone(0), "one left": unknown(0), "one was taken a year before": {On: true, Sent: "{}", SentAt: wrong.AddDate(-1, 0, 0), Tried: wrong.AddDate(-1, 0, 0), Last: Arrived}} {
			if s.Due(wrong) {
				t.Errorf("E18 at %v, where %s: it is due, by a clock that is wrong", wrong, what)
			}
		}
	}
	for days := range 60 {
		if s := taken(time.Duration(-days) * day); days > 14 && !s.Due(now) {
			t.Errorf("E18 with the clock set back by %d days the next has to wait for longer than two weeks", days)
		}
	}
}
