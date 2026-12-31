package store

import (
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What a data file is made of. testdata/schema-new.txt is a new file, and the others are
// those of testdata/upgrade after their first start, as SQLite's own command told them:
//
//	sqlite3 data.db "SELECT type||' '||name||' ON '||tbl_name||char(10)||
//	  coalesce(sql,'(made by SQLite)')||char(10) FROM sqlite_master ORDER BY type, name"
//
// A version that changes the tables on purpose writes them again in this way, and the
// difference shows what every install gains.

var objectHead = regexp.MustCompile(`(?m)^(?:table|index|trigger|view) \S+ ON \S+$`)

// objects are the statements of a schema, each by what it makes.
func objects(schema string) map[string]string {
	out := map[string]string{}
	at := objectHead.FindAllStringIndex(schema, -1)
	for i, head := range at {
		end := len(schema)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		out[schema[head[0]:head[1]]] = strings.TrimSpace(schema[head[1]:end])
	}
	return out
}

// toldSchema is one of the schemas in testdata.
func toldSchema(t *testing.T, name string) map[string]string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return objects(string(text))
}

// schemaOf is the schema of the file at path, asked past the store.
func schemaOf(t *testing.T, path string) map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT type, name, tbl_name, coalesce(sql, '(made by SQLite)') FROM sqlite_master")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var kind, name, table, statement string
		if err := rows.Scan(&kind, &name, &table, &statement); err != nil {
			t.Fatal(err)
		}
		out[fmt.Sprintf("%s %s ON %s", kind, name, table)] = strings.TrimSpace(statement)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// schemaDiffers names each table, index and trigger that one of two schemas lacks, or
// that is made by another statement.
func schemaDiffers(got, want map[string]string) (all []string) {
	for name, statement := range want {
		if now, there := got[name]; !there {
			all = append(all, name+" is missing")
		} else if now != statement {
			all = append(all, fmt.Sprintf("%s is made by\n%s\nwant\n%s", name, now, statement))
		}
	}
	for name := range got {
		if _, there := want[name]; !there {
			all = append(all, name+" is new")
		}
	}
	slices.Sort(all)
	return all
}

func TestTheComparisonOfTwoSchemasSeesEachDifference(t *testing.T) { // ORG-AC29
	t.Parallel()
	was := objects("table a ON a\nCREATE TABLE a (\n    -- why\n    n TEXT\n)\n\nindex i ON a\nCREATE INDEX i ON a(n)\n")
	if len(was) != 2 || was["table a ON a"] != "CREATE TABLE a (\n    -- why\n    n TEXT\n)" {
		t.Fatalf("a schema is read as %q", was)
	}
	for what, tc := range map[string]struct {
		now  string
		want []string
	}{
		"nothing":         {"index i ON a\nCREATE INDEX i ON a(n)\n\ntable a ON a\nCREATE TABLE a (\n    -- why\n    n TEXT\n)", nil},
		"an index less":   {"table a ON a\nCREATE TABLE a (\n    -- why\n    n TEXT\n)", []string{"index i ON a is missing"}},
		"a table more":    {"index i ON a\nCREATE INDEX i ON a(n)\ntable a ON a\nCREATE TABLE a (\n    -- why\n    n TEXT\n)\ntable b ON b\nCREATE TABLE b (n)", []string{"table b ON b is new"}},
		"another default": {"index i ON a\nCREATE INDEX i ON a(n)\ntable a ON a\nCREATE TABLE a (\n    -- why\n    n TEXT DEFAULT ''\n)", []string{"table a ON a is made by"}},
	} {
		got := schemaDiffers(objects(tc.now), was)
		if len(got) != len(tc.want) || len(got) > 0 && !strings.HasPrefix(got[0], tc.want[0]) {
			t.Errorf("of %s it says %q, want %q", what, got, tc.want)
		}
	}
}

// TestAnInstallsFileIsMadeOfWhatItAlwaysWas: every table with every column, its type and
// its default, every index and every trigger. The file of 1.1.0 has tokens from before
// apps could have them, so it needs the most done.
func TestAnInstallsFileIsMadeOfWhatItAlwaysWas(t *testing.T) { // ORG-AC29
	t.Parallel()
	for name, tc := range map[string]struct{ file, told string }{
		"a new file":        {"", "schema-new.txt"},
		"the file of 1.3.0": {"v1.3.0.db", "schema-v1.3.0.txt"},
		"the file of 1.1.0": {"v1.1.0.db", "schema-v1.1.0.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "data.db")
			if tc.file != "" {
				content, err := os.ReadFile(filepath.Join("../../testdata/upgrade", tc.file))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, content, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want := toldSchema(t, tc.told)
			if len(want) < 50 {
				t.Fatalf("%s tells of %d things, so this compares little: %q", tc.told, len(want), slices.Sorted(maps.Keys(want)))
			}
			for _, start := range []string{"first", "second"} {
				s, err := New(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				for _, one := range schemaDiffers(schemaOf(t, path), want) {
					t.Errorf("ORG-AC29 after the %s start %s", start, one)
				}
				if id := idOf(t, path); id != 0 {
					t.Errorf("ORG-AC29 after the %s start it has the number %d, want none: that is an organization's", start, id)
				}
			}
		})
	}
}

// columnsOf are the columns of every table in a file, each as "table.column", but for those
// that SQLite keeps for itself.
func columnsOf(t *testing.T, path string) (all []string) {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT t.name || '.' || c.name FROM sqlite_master t, pragma_table_info(t.name) c
		WHERE t.type = 'table' AND t.name NOT LIKE 'sqlite!_%' ESCAPE '!' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

// TestAnInstallGainsOnlyWhatTheDesignNames: what a limit, the steps of a form, leaving a
// waitlist and tags need.
func TestAnInstallGainsOnlyWhatTheDesignNames(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	content, err := os.ReadFile("../../testdata/upgrade/v1.3.0.db")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "data.db")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	before := columnsOf(t, path)
	s, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	after := columnsOf(t, path)
	gained := slices.DeleteFunc(slices.Clone(after), func(c string) bool { return slices.Contains(before, c) })
	want := []string{
		"connections.address", "connections.api_key", "connections.key_until", "connections.kind", "connections.lost_at", "connections.lost_why", "connections.since",
		"deliveries.waits_until",
		"form_fields.form_id", "form_fields.kind", "form_fields.name", "form_fields.place", "form_fields.required",
		"forms.came_in", "forms.chosen_fields", "forms.had_messages", "forms.made_at", "forms.made_by", "forms.ready_button", "forms.ready_colours", "forms.ready_thanks", "forms.ready_title", "forms.steps_made", "forms.trap",
		"freebie_files.bytes", "freebie_files.file", "freebie_files.freebie_id", "freebie_files.piece",
		"freebies.body", "freebies.file", "freebies.form_id", "freebies.id", "freebies.link", "freebies.link_at", "freebies.link_by", "freebies.link_name", "freebies.link_waits", "freebies.name", "freebies.since", "freebies.size", "freebies.subject",
		"gift_keys.key", "gift_keys.submission_id", "gift_keys.until", "gifts.email", "gifts.form_id", "gifts.freebie_id", "gifts.key", "gifts.name", "gifts.on_page", "gifts.person", "gifts.submission_id", "gifts.until",
		"runs.claimed_until", "runs.ended_at", "runs.for_tag", "runs.id", "runs.kind", "runs.not_before", "runs.place", "runs.said", "runs.state", "runs.step_id", "runs.submission_id", "runs.tries", "runs.why",
		"runs_taken_off.run_id", "runs_taken_off.waitlist_id", // design §2: whom the owner took off, so that no later try adds them
		"settings.name", "settings.value", // whether visitors see the name of the service (ACT-AC40)
		"steps.added_at", "steps.added_by", "steps.added_token", "steps.fields", "steps.form_id", "steps.id", "steps.is_on", "steps.kind", "steps.on_for_tag", "steps.only_tag", "steps.place", "steps.target", "steps.waits",
		"submissions.chat_notice", "submissions.chat_tries", "submissions.chat_until", "submissions.held_until", "submissions.send_tries", "submissions.sending_until", "submissions.sent_key",
		"submissions.unread_text", "submissions.waits_until",
		"tags.by_agent", "tags.form_id", "tags.key", "tags.name", "tags.submission_id", "tags.tagged_at",
		"tally.accepted", "tally.held", "tally.month",
		"waitlist_entries.confirm_owed", "waitlist_entries.leave_key", "waitlist_entries.left_at", "waitlist_entries.send_tries", "waitlist_entries.sending_until", "waitlist_entries.waits_until",
		"waitlist_left.left_at", "waitlist_left.person", "waitlist_left.waitlist_id",
		"waitlists.came_in",
	}
	if !slices.Equal(gained, want) || len(after) != len(before)+len(want) {
		t.Errorf("ORG-AC29 it gains %q, want %q, and loses nothing: it had %d columns and has %d", gained, want, len(before), len(after))
	}
}

// TestADatabaseThatIsOpenedAgainIsLeftAsItIs: a command opens the file that the server has open.
// Where it is of this version nothing is written, and no table, index or trigger is made anew,
// which would have every connection of the server read them all again.
func TestADatabaseThatIsOpenedAgainIsLeftAsItIs(t *testing.T) { // ORG-AC19, ORG-AC29, E3
	t.Parallel()
	type opening = func(string) (*Store, error)
	install, organization := map[string]opening{"New": New, "Open": Open}, map[string]opening{"OpenWork": OpenWork, "OpenWorkThere": OpenWorkThere}
	for name, tc := range map[string]struct {
		file  string
		first opening
		again map[string]opening
	}{
		"an install":                 {"", New, install},
		"an install that was 1.1.0":  {"v1.1.0.db", New, install},
		"an install that was 1.3.0":  {"v1.3.0.db", New, install},
		"an organization's database": {"", OpenWork, organization},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "data.db")
			if tc.file != "" {
				content, err := os.ReadFile(filepath.Join("../../testdata/upgrade", tc.file))
				if err == nil {
					err = os.WriteFile(path, content, 0o600)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			server, err := tc.first(path)
			if err != nil {
				t.Fatal(err)
			}
			defer server.Close()
			// One connection, which SQLite tells of what the others wrote.
			watch, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw"))
			if err != nil {
				t.Fatal(err)
			}
			defer watch.Close()
			watch.SetMaxOpenConns(1)
			is := func() (written, made int) {
				t.Helper()
				if err := watch.QueryRow("SELECT data_version, schema_version FROM pragma_data_version, pragma_schema_version").Scan(&written, &made); err != nil {
					t.Fatal(err)
				}
				return written, made
			}
			for by, again := range tc.again {
				written, made := is()
				s, err := again(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				if w, m := is(); w != written || m != made {
					t.Errorf("E3 opened again by %s, something was written: %v; its tables and rules were changed %d times, want neither", by, w != written, m-made)
				}
			}
			written, _ := is()
			if _, err := server.DB().Exec("CREATE TABLE zz_seen (n)"); err != nil {
				t.Fatal(err)
			}
			if w, _ := is(); w == written {
				t.Error("what the server writes isn't seen, so this tests nothing")
			}
		})
	}
}
