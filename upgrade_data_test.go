package main

import (
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// everyColumn is every table and column of 1.3.0, and what of it the first start may
// change. TestEveryColumnIsCompared holds the list to the old database itself, so
// a table or column can't be left out, and one that a later version renames or
// drops fails here until its values are looked for where they went.
var everyColumn = []struct{ table, columns, may string }{
	{"users", "id username password is_default_password created_at", ""},
	{"forms", "id name email_to redirect webhook_url webhook_format created_at spam_threshold", ""},
	{"submissions", "id form_id data ip read created_at is_held spam_score held_threshold held_at notified", "id = '{held 31 days}'"},
	{"spam_signals", "id submission_id rule field match_text weight", "submission_id = '{held 31 days}'"},
	{"filter_rules", "id kind type value note hits created_at", ""},
	{"sessions", "token_hash user_id created_at expires_at", ""},
	{"api_tokens", "id user_id name token_hash scopes form_ids created_at last_used_at expires_at grant_id", ""},
	{"oauth_clients", "id name redirect_uris grant_types created_at", ""},
	{"oauth_auth_codes", "code_hash client_id user_id redirect_uri code_challenge resource scopes form_ids expires_at used_at grant_id", ""},
	{"oauth_grants", "id client_id user_id redirect_uri scopes form_ids created_at last_used_at", ""},
	{"oauth_refresh_tokens", "token_hash grant_id expires_at used_at", ""},
	{"waitlists", "id name redirect confirm_subject confirm_body created_at", ""},
	{"waitlist_entries", "id waitlist_id email data ip created_at", ""},
	// The email that was cut off is finished: TestAnEmailCutOffIsFinishedOnce.
	{"broadcasts", "id waitlist_id subject body created_at", ""},
	{"broadcasts", "status", "id = '{email cut off}'"},
	{"deliveries", "id broadcast_id email", ""},
	{"deliveries", "status error attempts updated_at", "broadcast_id = '{email cut off}' AND email IN ({pending})"},
	{"sqlite_sequence", "name seq", ""},
	// The index of the search. Its rows are SQLite's own: TestTheSearchFindsWhatItFound.
	{"submissions_fts", "data", "rowid IN (SELECT rowid FROM submissions WHERE id = '{held 31 days}')"},
	{"submissions_fts_data", "id", "1"},
	{"submissions_fts_data", "block", "1"},
	{"submissions_fts_idx", "segid term pgno", "1"},
	{"submissions_fts_docsize", "id sz", "1"},
	{"submissions_fts_config", "k v", "1"},
}

// columnsSince is, for each column that an old version did not have, what is true
// of it in every row that version wrote.
var columnsSince = map[string]string{
	"api_tokens.grant_id": "grant_id = ''", // since 1.2.0: the token was made by a person, for no app
	// What a plan's limits need, and an install has none: no message waits, a held one has the
	// days it had, and its text can be read.
	"submissions.waits_until":      "waits_until = ''",
	"submissions.held_until":       "held_until = ''",
	"submissions.unread_text":      "unread_text = 0",
	"waitlist_entries.waits_until": "waits_until = ''",
	// No email that an old version queued waits for a try.
	"deliveries.waits_until": "waits_until = ''",
	// What is still to be told of one that was given back or let in: nothing of a row that
	// an old version wrote.
	"submissions.chat_notice":        "chat_notice = 0",
	"submissions.send_tries":         "send_tries = 0",
	"submissions.sending_until":      "sending_until = ''",
	"submissions.chat_tries":         "chat_tries = 0",
	"submissions.chat_until":         "chat_until = ''",
	"waitlist_entries.confirm_owed":  "confirm_owed = 0",
	"waitlist_entries.send_tries":    "send_tries = 0",
	"waitlist_entries.sending_until": "sending_until = ''",
	// A form of before accepts any field, and its trap is the one in every copy of the code.
	"forms.chosen_fields": "chosen_fields = 0",
	"forms.trap":          "trap = '_honeypot'",
	// It has no ready-made form yet, and no message was sent in one.
	"forms.ready_title":    "ready_title = ''",
	"forms.ready_button":   "ready_button = ''",
	"forms.ready_thanks":   "ready_thanks = ''",
	"forms.ready_colours":  "ready_colours = ''",
	"submissions.sent_key": "sent_key = ''",
	// Nobody had left, or had a link to.
	"waitlist_entries.left_at":   "left_at = ''",
	"waitlist_entries.leave_key": "leave_key = ''",
	// What waited and was let in: an install has none.
	"forms.came_in":     "came_in = ''",
	"waitlists.came_in": "came_in = ''",
	// Its settings are steps (upgrade_steps_test.go).
	"forms.steps_made": "steps_made = 1",
	// No agent made it. Whether a message of it was removed before, nobody can say any more.
	// The first start removes the one that is held for 31 days, and notes it for its form.
	"forms.had_messages": "had_messages = 0",
	"forms.made_by":      "made_by = ''",
	"forms.made_at":      "made_at = ''",
}

// madeByTheStart is where the first start on the old data leaves something else in such a column. A link
// to leave is made with the first email to somebody (design §2 of phase 4): those have one to whom it
// sent what was cut off, and nobody else.
var madeByTheStart = map[string]string{
	"waitlist_entries.leave_key": "(leave_key <> '') = (email IN ({pending}) AND waitlist_id = (SELECT waitlist_id FROM broadcasts WHERE id = '{email cut off}'))",
	"forms.had_messages":         "had_messages = (id = '{contact}' AND name = 'Contact')", // not that of 1.1.0, which has none so old
}

func inPlace(old *oldInstall, condition string) string {
	for name, id := range old.ID {
		condition = strings.ReplaceAll(condition, "{"+name+"}", id)
	}
	return strings.ReplaceAll(condition, "{pending}", "'"+strings.Join(old.Mail["pending"], "', '")+"'")
}

// tables lists the tables of a database, and the columns of each.
func tables(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	if err := support.Each(db, "SELECT t.name, c.name FROM sqlite_master t, pragma_table_info(t.name) c WHERE t.type = 'table'", func(row []string) error {
		out[row[0]] = append(out[row[0]], row[1])
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// rowsOf returns the rows of a table in their order, each as one line of text
// with the values just as the file has them.
func rowsOf(t *testing.T, db *sql.DB, table string, columns []string, but string) []string {
	t.Helper()
	exact := make([]string, len(columns))
	for i, c := range columns {
		exact[i] = "hex(" + c + ")" // a date is not read as one, and a wrong letter is not mended
	}
	query := "SELECT " + strings.Join(columns, " || '', ") + " || '', " + strings.Join(exact, " || '.' || ") + " FROM " + table
	if but != "" {
		query += " WHERE NOT (" + but + ")"
	}
	var out []string
	if err := support.Each(db, query+" ORDER BY rowid", func(row []string) error {
		out = append(out, fmt.Sprintf("%q", row))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// allRows returns every row of every table but the search's own.
func allRows(t *testing.T, path string) map[string][]string {
	t.Helper()
	return rowsWith(t, path, tables(t, openRead(t, path)))
}

// rowsWith is every row of these tables, with these columns of each.
func rowsWith(t *testing.T, path string, all map[string][]string) map[string][]string {
	t.Helper()
	db := openRead(t, path)
	out := map[string][]string{}
	for table, columns := range all {
		if !strings.HasPrefix(table, "submissions_fts") {
			out[table] = rowsOf(t, db, table, columns, "")
		}
	}
	if len(out) < 5 {
		t.Fatalf("%s holds only the tables %v", path, slices.Sorted(maps.Keys(out)))
	}
	return out
}

// uncompared says which columns of a database the list misses, and what is in
// the list and not in the database.
func uncompared(has map[string][]string, compared map[string][]string) []string {
	var out []string
	for table, columns := range has {
		for _, c := range columns {
			if !slices.Contains(compared[table], c) {
				out = append(out, table+"."+c+" is compared by nothing")
			}
		}
	}
	for table, columns := range compared {
		for _, c := range columns {
			if !slices.Contains(has[table], c) {
				out = append(out, table+"."+c+" is not in the old database")
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestEveryColumnIsCompared(t *testing.T) { // GRD-AC3
	t.Parallel()
	compared := map[string][]string{}
	for _, k := range everyColumn {
		compared[k.table] = append(compared[k.table], strings.Fields(k.columns)...)
	}
	eachOld(t, func(t *testing.T, version string, _ *oldInstall, before, _ string) {
		has := tables(t, openRead(t, before))
		for _, problem := range uncompared(has, compared) {
			if version == image && (strings.HasPrefix(problem, "oauth_") || strings.HasPrefix(problem, "api_tokens.grant_id ")) {
				continue // came after it: columnsSince
			}
			t.Errorf("GRD-AC3 %s", problem)
		}
	})

	// The check itself: it must see a table and a column nobody thought of.
	has := map[string][]string{"invoices": {"id"}, "users": {"id", "phone"}, "forms": {"id"}}
	want := []string{"forms.color is not in the old database", "invoices.id is compared by nothing", "users.phone is compared by nothing"}
	if got := uncompared(has, map[string][]string{"users": {"id"}, "forms": {"id", "color"}}); !slices.Equal(got, want) {
		t.Errorf("with two columns too many and one too few it says %q, want %q", got, want)
	}
}

// TestTheOldDataWouldShowALoss: a comparison says nothing about a column that is
// empty in every row, or a table with one row.
func TestTheOldDataWouldShowALoss(t *testing.T) { // GRD-AC3
	t.Parallel()
	eachOld(t, func(t *testing.T, _ string, _ *oldInstall, before, _ string) {
		db := openRead(t, before)
		for table, columns := range tables(t, db) {
			if strings.HasPrefix(table, "submissions_fts") || table == "sqlite_sequence" {
				continue
			}
			if n := value(t, db, "SELECT count(*) FROM "+table); n == "0" || n == "1" {
				t.Errorf("%s has %s rows", table, n)
			}
			for _, c := range columns {
				if value(t, db, "SELECT count(*) FROM "+table+" WHERE "+c+" || '' NOT IN ('', '0', '{}')") == "0" {
					t.Errorf("%s.%s says nothing in any row", table, c)
				}
			}
		}
	})
}

func TestEveryRowIsKept(t *testing.T) { // GRD-AC3, GRD-R3
	t.Parallel()
	eachOld(t, func(t *testing.T, version string, old *oldInstall, before, after string) {
		was, now := openRead(t, before), openRead(t, after)
		had, has := tables(t, was), tables(t, now)
		for _, k := range everyColumn {
			if k.may == "1" {
				continue
			}
			if had[k.table] == nil { // the check of every column says for which this may be
				if n := value(t, now, "SELECT count(*) FROM "+k.table); n != "0" {
					t.Errorf("GRD-R3 %s, which %s did not have, has %s rows after the first start", k.table, version, n)
				}
				continue
			}
			columns, but := slices.DeleteFunc(strings.Fields(k.columns), func(c string) bool { return !slices.Contains(had[k.table], c) }), inPlace(old, k.may)
			a, b := rowsOf(t, was, k.table, columns, but), rowsOf(t, now, k.table, columns, but)
			if len(a) == 0 {
				t.Errorf("%s: nothing to compare", k.table)
			}
			if len(a) != len(b) {
				t.Errorf("GRD-AC3 %s has %d rows, had %d", k.table, len(b), len(a))
			}
			for i := range min(len(a), len(b)) {
				if a[i] != b[i] {
					t.Errorf("GRD-AC3 %s, row %d is\n%.600s\nwas\n%.600s", k.table, i, b[i], a[i])
					break
				}
			}
		}
		for table, columns := range had {
			for _, c := range has[table] {
				if slices.Contains(columns, c) {
					continue
				}
				want, known := columnsSince[table+"."+c]
				if made := madeByTheStart[table+"."+c]; made != "" {
					want = inPlace(old, made)
				}
				if !known {
					t.Errorf("GRD-R3 %s.%s is new since %s: write in columnsSince what an old row has there", table, c, version)
				} else if n := value(t, now, "SELECT count(*) FROM "+table+" WHERE NOT ("+want+")"); n != "0" {
					t.Errorf("GRD-R3 %s.%s, new since %s: %s old rows do not have %s", table, c, version, n, want)
				}
			}
		}
		if got := value(t, now, "SELECT count(*) FROM submissions WHERE id = ?", old.ID["held 31 days"]); got != "0" {
			t.Error("GRD-AC3 the message held for 31 days is still there")
		}
		if got := value(t, now, "SELECT count(*) FROM broadcasts WHERE status != 'done'"); got != "0" {
			t.Errorf("GRD-R3 %s emails to a waitlist are not done", got)
		}
	})
}

// TestDatesAreMovedToToday: the helper moves every date there is, and only by
// that is a stored message as old as it was.
func TestDatesAreMovedToToday(t *testing.T) {
	t.Parallel()
	old, before, _ := upgraded(t)
	db := openRead(t, before)
	for called, days := range map[string]string{"held 31 days": "31", "held 29 days": "29", "held by an agent": "2"} {
		// The upgrade was a moment ago, so the whole days are the same.
		if got := value(t, db, "SELECT cast((unixepoch('now') - unixepoch(held_at)) / 86400 AS INTEGER) || '' FROM submissions WHERE id = ?", old.ID[called]); got != days {
			t.Errorf("%q is held for %s days today, want %s", called, got, days)
		}
	}
	moved, err := support.DateColumns(db)
	if err != nil {
		t.Fatal(err)
	}
	date := regexp.MustCompile(`^\d{4}-\d\d-\d\d[T ]\d\d:\d\d`)
	for table, columns := range tables(t, db) {
		for _, c := range columns {
			isDate := slices.Contains(moved, [2]string{table, c})
			if err := support.Each(db, "SELECT DISTINCT "+c+" || '' FROM "+table+" WHERE "+c+" || '' != ''", func(row []string) error {
				if date.MatchString(row[0]) != isDate {
					t.Errorf("%s.%s holds %.40q, and is it moved? %v", table, c, row[0], isDate)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := support.MoveText("a 2026-12-31T23:59:59Z b 2026-02-28 23:00:00 c 2026-12-31", 2*time.Hour); got != "a 2027-01-01T01:59:59Z b 2026-03-01 01:00:00 c 2026-12-31" {
		t.Errorf("the dates in a text became %q", got)
	}
}

func TestAnAgentIsToldTheSame(t *testing.T) { // GRD-AC3, GRD-AC5: counts, settings, marks, reasons, scores, dates, rules
	t.Parallel()
	eachOld(t, func(t *testing.T, version string, old *oldInstall, _, after string) {
		r, _ := serve(t, after)
		old.answersAsBefore(t, through(r), old.Token[map[string]string{last: "everything", image: "agent"}[version]])
	})
}

func TestTheSearchFindsWhatItFound(t *testing.T) { // GRD-AC3
	t.Parallel()
	eachOld(t, func(t *testing.T, _ string, _ *oldInstall, _, after string) {
		if _, err := openOld(t, after).Exec("INSERT INTO submissions_fts(submissions_fts, rank) VALUES ('integrity-check', 1)"); err != nil {
			t.Errorf("GRD-AC3 the index of the search does not fit the messages: %v", err)
		}
	})
}

func TestTheSettingsAreShownAsTheyWere(t *testing.T) { // GRD-AC3
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	owner := as(t, r, s, "admin")
	if len(old.Settings) != 8 { // five forms and three waitlists
		t.Fatalf("the old version showed %d pages of settings, want 8", len(old.Settings))
	}
	pages := map[string]url.Values{}
	for path, fields := range old.Settings {
		was := url.Values{}
		for field, value := range fields {
			was.Set(field, value)
		}
		id, isForm := strings.CutPrefix(path, "/admin/forms/")
		if !isForm {
			pages[path] = was
			continue
		}
		// What was one page of a form is in sections now, each field in one of them.
		sections, placed := inSections(strings.TrimSuffix(id, "/edit"), was), 0
		maps.Copy(pages, sections)
		for _, has := range sections {
			placed += len(has)
		}
		for _, field := range []string{"redirect", "webhook_url", "webhook_format"} { // steps since T34 of phase 4
			placed += len(was[field])
		}
		var want, got []string
		add := func(title, target string) {
			if target != "" {
				want = append(want, title+" "+target)
			}
		}
		add("Send me an email", was.Get("email_to"))
		add(map[string]string{"slack": "Post to Slack", "discord": "Post to Discord", "generic": "Send to a webhook"}[was.Get("webhook_format")], was.Get("webhook_url"))
		add("Show a page", was.Get("redirect"))
		form := strings.TrimSuffix(id, "/edit")
		for _, one := range listOf(owner.theList(form)) {
			got = append(got, one.title+" "+filled(t, must(t, owner.get(one.at), http.StatusOK), one.at).Get("target"))
			if !one.on {
				t.Errorf("GRD-AC3 the step %q of %s is off", one.title, form)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("GRD-AC3 after a submit the form %s has %q, want %q", form, got, want)
		}
		if placed != len(was) {
			t.Errorf("GRD-AC3 %s: %d of its %d settings have a section", path, placed, len(was))
		}
	}
	for path, was := range pages {
		now := filled(t, must(t, owner.get(path), http.StatusOK), path)
		for field, values := range was {
			value := values[0]
			// A browser sends each line of a text field with both marks, and a page may hold either.
			if got := strings.ReplaceAll(now.Get(field), "\r\n", "\n"); !now.Has(field) || got != strings.ReplaceAll(value, "\r\n", "\n") {
				t.Errorf("GRD-AC3 %s: %s is %q, was %q", path, field, got, value)
			}
		}
		// Saved as the page shows them, they stay the same.
		must(t, owner.post(path, now), http.StatusFound)
		if again := filled(t, must(t, owner.get(path), http.StatusOK), path); again.Encode() != now.Encode() {
			t.Errorf("GRD-AC3 %s: saved unchanged, it is %v, was %v", path, again, now)
		}
	}
}

// beforeLeaving is the start of each line of a waitlist's download, which says after it when somebody
// left (design E57 of phase 4).
var beforeLeaving = regexp.MustCompile(`(?m)^(?:position,email,joined_at|\d+,[^,\n]+,\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ)`)

// beforeTags is the start of each line of a form's download, which has the tags of the message after it (T51).
var beforeTags = regexp.MustCompile(`(?m)^(?:id,submitted_at,ip,read|[0-9a-f-]{36},\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ,[^,\n]*,(?:true|false))`)

// withColumn is a download with one column more after the start of each line, which is empty but for its name.
func withColumn(file string, before *regexp.Regexp, last, name string) string {
	return before.ReplaceAllStringFunc(file, func(start string) string {
		if strings.HasSuffix(start, ","+last) {
			return start + "," + name
		}
		return start + ","
	})
}

// TestTheDownloadsAreTheSame, to the byte, but for the new column of a waitlist, in which nobody has left, and that of a
// form, in which no message has a tag.
func TestTheDownloadsAreTheSame(t *testing.T) { // GRD-AC3, E57, TAG-AC3
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	owner := as(t, r, s, "admin")
	if len(old.Exports) != 8 {
		t.Fatalf("the old version gave %d files, want 8", len(old.Exports))
	}
	for path, was := range old.Exports {
		got, want := must(t, owner.get(path), http.StatusOK).body, support.MoveText(was, old.by)
		if strings.HasPrefix(path, "/admin/waitlists/") {
			want = withColumn(want, beforeLeaving, "joined_at", "left_at")
		} else {
			want = withColumn(want, beforeTags, "read", "tags")
		}
		if at := difference(got, want); at >= 0 {
			t.Errorf("GRD-AC3 %s is, from byte %d,\n%.200q\nwas\n%.200q", path, at, got[at:], want[at:])
		}
	}
}

// difference is where two texts are first not the same, or -1.
func difference(a, b string) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return min(len(a), len(b))
	}
	return -1
}

// aTokenLine is a line of the list of tokens: the id, the name, the permissions, the forms and the last use. How wide a column
// is goes by the longest permissions there are, of which a token of before has none (T53).
var aTokenLine = regexp.MustCompile(`(?m)^(ID|[0-9a-f-]{36}) +(\S.*?) +(SCOPES|(?:read|write|delete|tag|setup)(?:,\w+)*) +(REACH|all forms|[0-9a-f,-]{36,}) +(LAST USED|a date|never)$`)

func TestTheCommandsListTheSame(t *testing.T) { // GRD-AC3: people, and everybody's tokens with their rights and forms
	t.Parallel()
	eachOld(t, func(t *testing.T, version string, old *oldInstall, _, after string) {
		p := newProgram(t, forAnyFolder(t))
		p.db = after
		lastUsed := regexp.MustCompile(`(?m)\d{4}-\d\d-\d\d \d\d:\d\d$`) // to the minute, so moving it can round
		if want := map[string]int{last: 4, image: 1}[version]; len(old.Commands) != want {
			t.Fatalf("the old version was given %d commands, want %d", len(old.Commands), want)
		}
		for words, was := range old.Commands {
			out, err := p.run(nil, strings.SplitN(words, " ", 3)...).Output()
			want := lastUsed.ReplaceAllString(support.MoveText(was, old.by), "a date")
			got := lastUsed.ReplaceAllString(string(out), "a date")
			if strings.HasPrefix(want, "ID ") { // whoever has no token is told so
				lines := strings.Count(strings.TrimSpace(want), "\n") + 1
				if n := len(aTokenLine.FindAllString(want, -1)); n != lines {
					t.Fatalf("GRD-AC3 %d of the %d lines of the old %q are read:\n%s", n, lines, words, want)
				}
				got, want = aTokenLine.ReplaceAllString(got, "$1|$2|$3|$4|$5"), aTokenLine.ReplaceAllString(want, "$1|$2|$3|$4|$5")
			}
			if err != nil || got != want {
				t.Errorf("GRD-AC3 %s: %v\n%s\nwas\n%s", words, err, got, want)
			}
		}
	})
}

// TestTheOwnerSeesEverythingAgain looks at the pages: what is in the database
// must also be shown.
func TestTheOwnerSeesEverythingAgain(t *testing.T) { // GRD-AC3, GRD-R4
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	owner, zoe := as(t, r, s, "admin"), as(t, r, s, "Zoë O'Brien")
	for _, tc := range []struct {
		who  *visitor
		path string
		want []string
	}{
		{owner, "/admin/forms", []string{"Contact", "Bewerbungen – Café „Zoë“ 🚀 O'Brien & <b>Söhne</b>", `Nobody has "written" here`, "From the first version", "Orders and returns, Orders and returns"}},
		{owner, "/admin/users", []string{"admin", "jonas", "Zoë O'Brien", "by-command"}},
		{owner, "/admin/rules", []string{"rude.person@example.com", "spam.example.net", "198.51.100.7", "203.0.113.64/28", "cheap widgets",
			"friend@example.org", "always welcome", "partner.example.org", "2001:db8::1", "2001:db8:aaaa::/48", "unused.example.org"}},
		{owner, "/admin/waitlists", []string{`Früher Zugang – "Launch" & more 🎈`, "Plain", "Nobody signed up"}},
		{owner, "/admin/tokens", []string{"everything", "reads", "careers alone", "expired", "Assistant", "app.example.com"}},
		{zoe, "/admin/tokens", []string{"Zoës “two” forms", `Zoës "Helfer" 🤖`}},
		{owner, "/admin/waitlists/" + old.ID["launch"], []string{"ana@example.com", "ben@example.com", "full-mailbox@example.com", "cleo@example.com", "dora@example.com", "emil@example.com"}},
		{owner, "/admin/quarantine?sel=" + old.ID["held 29 days"], []string{"Newer Spam", "viagra"}},
	} {
		words := must(t, tc.who.get(tc.path), http.StatusOK).words
		for _, want := range tc.want {
			if !strings.Contains(words, want) {
				t.Errorf("GRD-AC3 %s does not show %q: %.1500s", tc.path, want, words)
			}
		}
	}
	for _, gone := range []string{"taken back", "Disconnected"} {
		if words := must(t, owner.get("/admin/tokens"), http.StatusOK).words; strings.Contains(words, gone) {
			t.Errorf("GRD-R4 /admin/tokens shows %q, which was ended before the upgrade", gone)
		}
	}
	_, counts := menu(must(t, owner.get("/admin/account"), http.StatusOK))
	if counts["Quarantine"] != "8" {
		t.Errorf("GRD-AC3 the menu counts %q held messages, want 8: nine, and one held too long", counts["Quarantine"])
	}
}
