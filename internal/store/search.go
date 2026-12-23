package store

import (
	"fmt"
	"log"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// Full-text search over submission payloads.
//
// FTS5 is an external-content index over submissions.data, kept in sync by
// triggers rather than by application code — anything that writes a submission
// (the submit handler, a restore, a backup import) gets indexed without having
// to remember to. modernc.org/sqlite ships FTS5 under CGO_ENABLED=0, so this
// costs no build-tag gymnastics and no cgo.
const searchSchema = `
CREATE VIRTUAL TABLE IF NOT EXISTS submissions_fts USING fts5(
    data,
    content='submissions',
    content_rowid='rowid'
);

CREATE TRIGGER IF NOT EXISTS submissions_fts_ai AFTER INSERT ON submissions BEGIN
    INSERT INTO submissions_fts(rowid, data) VALUES (new.rowid, new.data);
END;

CREATE TRIGGER IF NOT EXISTS submissions_fts_ad AFTER DELETE ON submissions BEGIN
    INSERT INTO submissions_fts(submissions_fts, rowid, data) VALUES ('delete', old.rowid, old.data);
END;

CREATE TRIGGER IF NOT EXISTS submissions_fts_au AFTER UPDATE ON submissions BEGIN
    INSERT INTO submissions_fts(submissions_fts, rowid, data) VALUES ('delete', old.rowid, old.data);
    INSERT INTO submissions_fts(rowid, data) VALUES (new.rowid, new.data);
END;
`

// SearchResult is one hit, with the form it belongs to.
type SearchResult struct {
	Submission
	FormName string
}

// syncSearchIndex builds the index when it is out of step with the table.
//
// Needed because the triggers only cover rows written after they exist: a
// database upgraded from before this feature has submissions and an empty
// index, and a restored backup arrives with whatever index that file carried.
// Comparing counts keeps this a no-op on every normal startup rather than an
// O(n) rebuild on each boot.
//
// The count comes from the submissions_fts_docsize shadow table, not from
// `SELECT COUNT(*) FROM submissions_fts`. On an external-content FTS5 table the
// latter counts the *content* table — submissions — so it reports the same
// number whether the index holds every document or none, and a staleness check
// built on it could never fire. docsize holds one row per actually-indexed
// document and reads 0 on an empty index.
func syncSearchIndex(db dbconn.ExecQuerier) error {
	var rows int
	if err := db.QueryRow("SELECT COUNT(*) FROM submissions").Scan(&rows); err != nil {
		return fmt.Errorf("search index: count submissions: %w", err)
	}

	var indexed int
	if err := db.QueryRow("SELECT COUNT(*) FROM submissions_fts_docsize").Scan(&indexed); err != nil {
		// Log before rebuilding. The rebuild rewrites the very shadow tables the
		// failed read came from, so a genuine signal — a malformed image, an I/O
		// error — would otherwise be erased by the recovery and leave no trace
		// that anything was ever wrong.
		log.Printf("search index: docsize unreadable (%v); rebuilding", err)
		// The shadow table is an FTS5 implementation detail. If a future
		// version renames it, rebuild unconditionally rather than quietly
		// serving an empty index — a slower startup beats a search that
		// silently finds nothing.
		if _, rebuildErr := db.Exec("INSERT INTO submissions_fts(submissions_fts) VALUES ('rebuild')"); rebuildErr != nil {
			return fmt.Errorf("search index: rebuild after count failed (%v): %w", err, rebuildErr)
		}
		return nil
	}

	if rows == indexed {
		return nil
	}
	if _, err := db.Exec("INSERT INTO submissions_fts(submissions_fts) VALUES ('rebuild')"); err != nil {
		return fmt.Errorf("search index: rebuild: %w", err)
	}
	return nil
}

// SearchSubmissions returns accepted submissions matching a query, newest first.
// forms bounds the search. The FTS table carries no form_id, so the scope
// reaches it through the join back to submissions, which the query already has.
func (s *Store) SearchSubmissions(query string, forms access.FormScope, limit int) ([]SearchResult, error) {
	match := ftsQuery(query)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 25
	}

	scopeClause, scopeArgs := forms.Clause("s.form_id")
	args := append([]any{match}, scopeArgs...)
	args = append(args, limit)
	// The ids are picked first, so that only the rows that are shown are read
	// whole. Measured on 10,000 messages that all match, under -race: 0.3s so,
	// 6s when the matches are joined to their messages and then sorted.
	rows, err := s.conn().Query(`
		SELECT `+heldColumnsWithFormName("s")+`
		FROM submissions s
		JOIN forms f ON f.id = s.form_id
		WHERE s.rowid IN (
			SELECT s.rowid
			FROM submissions s
			WHERE s.rowid IN (SELECT rowid FROM submissions_fts WHERE submissions_fts MATCH ?)
				AND s.is_held = 0`+scopeClause+`
			ORDER BY s.created_at DESC, s.id
			LIMIT ?)
		ORDER BY s.created_at DESC, s.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("search submissions: %w", err)
	}
	defer rows.Close()

	var out []SearchResult
	for rows.Next() {
		sub, formName, err := scanHeldWithFormName(rows)
		if err != nil {
			return nil, fmt.Errorf("search submissions: %w", err)
		}
		res := SearchResult{Submission: sub, FormName: formName}
		out = append(out, res)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search submissions: %w", err)
	}
	return out, nil
}

// searchedParts is how many different parts of a query count.
const searchedParts = 50

// unindexed are the letters and digits that end a word in the search index:
// SQLite's tokenizer has them as marks.
var unindexed = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x19B0, Hi: 0x19C0, Stride: 1}, {Lo: 0x19C8, Hi: 0x19C9, Stride: 1}, {Lo: 0x1CF2, Hi: 0x1CF3, Stride: 1},
}}

// endsPart is true of what stands between two words in the search index.
func endsPart(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) || unicode.Is(unindexed, r)
}

// endsTyped is true of what stands between two typed words. The rest that ends
// a part is common inside an address, a name or a number, and stays.
func endsTyped(r rune) bool {
	return endsPart(r) && !strings.ContainsRune("@.-_'", r) && !unicode.Is(unindexed, r)
}

// ftsQuery turns arbitrary user input into a safe FTS5 MATCH expression.
//
// FTS5 has its own query syntax — bare AND/OR/NOT/NEAR are operators, and a
// stray quote, colon, caret or parenthesis is a syntax error that surfaces to
// the user as a 500 rather than as "no results". Someone searching for
// `O'Brien` or `budget?` is not writing a query language.
//
// Each typed word is therefore a quoted phrase, and the phrases are ANDed. A
// trailing prefix match is deliberately not added: `smith*` would surprise
// anyone searching for an exact address.
//
// SQLite looks up every part of a phrase, `ada`, `example` and `com` of one
// address, so parts are what is counted, whatever joins them. The query ends
// before the part that would be one different part too many. A part that was
// there before is looked up again too: a word typed again is left out, and
// after searchedParts repeats inside other words the next ones are, each ending
// its phrase there. So SQLite never looks up more than twice searchedParts, and
// a very long query costs little more than reading it.
func ftsQuery(input string) string {
	var phrases []string
	typed, parts, repeats := map[string]bool{}, map[string]bool{}, 0
	for _, word := range strings.FieldsFunc(input, endsTyped) {
		if typed[strings.ToLower(word)] {
			continue
		}
		typed[strings.ToLower(word)] = true
		start, end, read := 0, 0, 0 // word[start:end] is the phrase so far
		endPhrase := func() {
			if end > start {
				phrases = append(phrases, `"`+word[start:end]+`"`)
			}
			start = end
		}
		for _, part := range strings.FieldsFunc(word, endsPart) {
			at := read + strings.Index(word[read:], part)
			read = at + len(part)
			switch lower := strings.ToLower(part); {
			case !parts[lower] && len(parts) == searchedParts:
				endPhrase()
				return strings.Join(phrases, " AND ")
			case !parts[lower]:
				parts[lower] = true
			case repeats == searchedParts:
				endPhrase()
				continue
			default:
				repeats++
			}
			if start == end {
				start = at
			}
			end = read
		}
		endPhrase()
	}
	return strings.Join(phrases, " AND ")
}
