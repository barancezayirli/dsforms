package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What a form gives to whoever fills it in, and who got it (T41 of phase 4).

// Freebie is what a form gives: a file, or a link where Link is not "".
type Freebie struct {
	ID            string // stays when it is replaced; one that is given after a removed one has another
	FormID        string
	Link          string
	Name          string // of the file as it is downloaded, or what the page calls the link
	Size          int64  // of the file
	Subject, Text string // of its email
	Since         time.Time
	// LinkWaits is a link that LinkBy, an agent, set, and that nobody is given until a person has
	// turned it on. Visitors read LinkName for it then, and LinkAt is when it was set. SaveFreebie
	// leaves all four as they are.
	LinkWaits, LinkName, LinkBy string
	LinkAt                      time.Time
	// file is the number of the file that was read with the rest: the bytes are those of it, or
	// none.
	file string
}

// Empty says that nothing is given: there is but a link that waits.
func (f Freebie) Empty() bool { return f.Link == "" && f.file == "" }

// Gives says whether the key of a gift still gives this, the freebie that the form has now: not
// one that came after a removed one, and no program, which nobody is given.
func (f Freebie) Gives(g Gift) bool {
	return f.ID == g.FreebieID && (f.Link != "" || !freebie.Program(f.Name, nil))
}

// LinksAtWork is which of the messages of ids have a key that still gives their visitor the
// freebie: what is asked before a message is deleted says so.
func (s *Store) LinksAtWork(ids []string, now time.Time) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	asked, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("links at work: %w", err)
	}
	links := map[string]bool{}
	if err := s.linksAtWork(now, func(message string) { links[message] = true },
		"WITH mine(id) AS (SELECT value FROM json_each(?))", string(asked)); err != nil {
		return nil, fmt.Errorf("links at work: %w", err)
	}
	return links, nil
}

// HeldLinksAtWork says whether a held message has such a key. It reads what the held ones got,
// and nobody else's.
func (s *Store) HeldLinksAtWork(now time.Time) (is bool, err error) {
	if err := s.linksAtWork(now, func(string) { is = true },
		"WITH mine(id) AS (SELECT id FROM submissions WHERE is_held = ?)", stateHeld); err != nil {
		return false, fmt.Errorf("links of held messages: %w", err)
	}
	return is, nil
}

// linksAtWork tells at of each message of mine that has a key which is not over and still gives
// its freebie. mine is the clause that names their ids, with one value: it reads no message. The
// CROSS JOINs have mine read first, and each gift by its id, so that it costs what mine does.
func (s *Store) linksAtWork(now time.Time, at func(message string), mine string, of any) error {
	moment := dbconn.Timestamp(now)
	type one struct {
		gift Gift
		now  Freebie
	}
	return dbconn.Each(s.conn(), func(row dbconn.RowScanner) (o one, err error) {
		return o, row.Scan(&o.gift.SubmissionID, &o.gift.FreebieID, &o.now.ID, (*text)(&o.now.Name), (*text)(&o.now.Link))
	}, func(o one) error {
		if o.now.Gives(o.gift) {
			at(o.gift.SubmissionID)
		}
		return nil
	}, mine+" SELECT g.submission_id, g.freebie_id, f.id, f.name, coalesce(f.link, '') "+
		"FROM mine CROSS JOIN gifts g ON g.submission_id = mine.id CROSS JOIN freebies f ON f.form_id = g.form_id "+
		"WHERE g.until > ? OR EXISTS (SELECT 1 FROM gift_keys k WHERE k.submission_id = g.submission_id AND k.until > ?)",
		of, moment, moment)
}

// Gift is who got a freebie, one for each message that was let in.
type Gift struct {
	SubmissionID string
	FormID       string
	FreebieID    string // of the one that was given, which may be removed since
	Name, Email  string // of the visitor, "" where the message has none
	Key          string // 128 bits by chance, which open the page with it
	OnPage       bool   // the visitor was led to that page
	Until        time.Time
}

// GiftFor is how long a key works.
const GiftFor = 30 * 24 * time.Hour

// StepFreebie is the kind of the run that is the email of a freebie. It is of no step of the list.
const StepFreebie StepKind = "freebie"

// Of a file that is not kept.
var (
	ErrNoFile       = errors.New("no file was sent")
	ErrFileEmpty    = errors.New("the file is empty")
	ErrFileTooLarge = errors.New("the file is too large")
)

// filePiece is how much of a file one row holds, so that no more of it is in memory.
const filePiece = 256 << 10

const freebieColumns = "form_id, id, link, name, size, file, subject, body, since, link_waits, link_name, link_by, link_at"

func scanFreebie(row dbconn.RowScanner) (f Freebie, err error) {
	err = row.Scan(&f.FormID, &f.ID, (*text)(&f.Link), (*text)(&f.Name), &f.Size, (*text)(&f.file), (*text)(&f.Subject), (*text)(&f.Text), (*when)(&f.Since),
		(*text)(&f.LinkWaits), (*text)(&f.LinkName), (*text)(&f.LinkBy), (*when)(&f.LinkAt))
	return f, err
}

// Freebie is what a form gives. Returns ErrNotFound if it gives nothing, or there is no such form.
func (s *Store) Freebie(form string) (Freebie, error) {
	f, err := scanFreebie(s.conn().QueryRow("SELECT "+freebieColumns+" FROM freebies WHERE form_id = ?", form))
	if err != nil {
		return Freebie{}, fmt.Errorf("the freebie of %s: %w", form, err)
	}
	return f, nil
}

// SaveFreebie has the form FormID give what f says, in one write: a link, or the file that is read
// to its end first. While it is read nobody waits. A nil file keeps the one there is, and is
// ErrNoFile where there is none. ID and Size are not taken from f. After an error everything is as
// it was. Returns ErrNotFound if there is no such form.
func (s *Store) SaveFreebie(f Freebie, file io.Reader) error {
	var put *os.File
	if f.Link != "" {
		file = nil
	}
	if a, aside := file.(*Aside); aside {
		put, f.Size = a.file, a.Size
	} else if file != nil {
		folder, err := s.folder()
		if err != nil {
			return fmt.Errorf("save freebie: %w", err)
		}
		if put, f.Size, err = putAside(folder, file); err != nil {
			return fmt.Errorf("read the file of a freebie: %w", err)
		}
		defer drop(put)
	}
	return s.write("save freebie", func(tx *sql.Tx) error {
		var there bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM forms WHERE id = ?)", f.FormID).Scan(&there); err != nil {
			return err
		}
		if !there {
			return ErrNotFound
		}
		was, err := scanFreebie(tx.QueryRow("SELECT "+freebieColumns+" FROM freebies WHERE form_id = ?", f.FormID))
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if f.Link == "" && put == nil {
			if was.Empty() || was.Link != "" {
				return ErrNoFile
			}
			_, err := tx.Exec("UPDATE freebies SET subject = ?, body = ? WHERE form_id = ?", f.Subject, f.Text, f.FormID)
			return err
		}
		if f.Link != "" {
			f.Size = 0
		}
		// The number of a file is its own, so that who reads the one before never gets a
		// piece of this one.
		number := ""
		if put != nil {
			if number, err = randomKey(); err != nil {
				return err
			}
		}
		var id string
		if err := tx.QueryRow("INSERT INTO freebies (form_id, id, link, name, size, file, subject, body, since) "+
			"VALUES (?, "+newRunID+", ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (form_id) DO UPDATE SET link = excluded.link, "+
			"name = excluded.name, size = excluded.size, file = excluded.file, subject = excluded.subject, "+
			"body = excluded.body, since = excluded.since RETURNING id",
			f.FormID, f.Link, f.Name, f.Size, number, f.Subject, f.Text, stamp(f.Since)).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM freebie_files WHERE freebie_id = ?", id); err != nil {
			return err
		}
		if put == nil {
			return nil
		}
		piece := make([]byte, filePiece)
		for n := 1; ; n++ {
			read, err := io.ReadFull(put, piece)
			if read > 0 {
				if _, err := tx.Exec("INSERT INTO freebie_files (freebie_id, file, piece, bytes) VALUES (?, ?, ?, ?)",
					id, number, n, piece[:read]); err != nil {
					return err
				}
			}
			switch {
			case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
				return nil
			case err != nil:
				return err
			}
		}
	})
}

// PutAside is what a file is called while it is read, beside the database. A start removes one that
// a killed program left.
const PutAside = sqlfile.PutAside

// folder is the folder of the database, "" for one in memory.
func (s *Store) folder() (string, error) {
	var file string
	if err := s.conn().QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&file); err != nil {
		return "", fmt.Errorf("where the database is: %w", err)
	}
	if file == "" {
		return "", nil
	}
	return filepath.Dir(file), nil
}

// putAside reads a file to its end into one beside the database, where there is room for what
// the database takes: the temporary folder can be small or in memory. It gives it from its
// start, and how long it is. drop takes it away; what a program that was killed left there is
// swept at the next start (backup.SweepStagedUploads).
func putAside(folder string, file io.Reader) (put *os.File, size int64, err error) {
	put, err = os.CreateTemp(folder, PutAside)
	if err != nil {
		return nil, 0, err
	}
	// Taken away here unless it is given on, also where reading is a bug. Not by the name of
	// the result, which a return with an error has already emptied.
	made, kept := put, false
	defer func() {
		if !kept {
			drop(made)
		}
	}()
	size, err = io.Copy(put, io.LimitReader(file, freebie.Most+1))
	switch {
	case err != nil:
	case size == 0:
		err = ErrFileEmpty
	case size > freebie.Most:
		err = ErrFileTooLarge
	default:
		_, err = put.Seek(0, io.SeekStart)
	}
	if err != nil {
		return nil, 0, err
	}
	kept = true
	return put, size, nil
}

// Aside is a file that was put aside for SaveFreebie, so that what was sent with it can be read
// first. Close takes it away.
type Aside struct {
	file *os.File
	Size int64
}

func (a *Aside) Read(p []byte) (int, error) { return a.file.Read(p) }

// Close removes the file.
func (a *Aside) Close() { drop(a.file) }

// PutAsideFreebie reads a file of a freebie to its end into one beside the database of s. It is
// ErrFileEmpty or ErrFileTooLarge as SaveFreebie has them. It is no method: it asks nothing of
// what is stored.
func PutAsideFreebie(s *Store, file io.Reader) (*Aside, error) {
	folder, err := s.folder()
	if err != nil {
		return nil, err
	}
	put, size, err := putAside(folder, file)
	if err != nil {
		return nil, err
	}
	return &Aside{file: put, Size: size}, nil
}

// drop closes and removes a file that was put aside.
func drop(put *os.File) {
	if err := errors.Join(put.Close(), os.Remove(put.Name())); err != nil {
		log.Printf("a file of a freebie that was put aside: %v", err)
	}
}

// RemoveFreebie has a form give nothing. Who got it stays. Returns ErrNotFound if it gives nothing.
func (s *Store) RemoveFreebie(form string) error {
	n, err := dbconn.Changed(s.conn().Exec("DELETE FROM freebies WHERE form_id = ?", form))
	if err == nil && n == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("remove a freebie: %w", err) // the form of it is what the address has
	}
	return nil
}

// FreebieFile writes the file of f into into, piece by piece. Between two of them it holds up
// nobody, so that the file can be replaced or removed meanwhile, and then the rest is an error.
func (s *Store) FreebieFile(f Freebie, into io.Writer) error {
	return copyFile(s.conn(), f, into)
}

func copyFile(q dbconn.ExecQuerier, f Freebie, into io.Writer) error {
	// By the number that was read with the name and the size: one that was replaced since has its
	// pieces no more, and is not given under them.
	var err error
	var written int64
	for n := 1; err == nil && written < f.Size; n++ {
		var piece []byte
		if err = q.QueryRow("SELECT bytes FROM freebie_files WHERE freebie_id = ? AND file = ? AND piece = ?",
			f.ID, f.file, n).Scan(&piece); err == nil {
			written += int64(len(piece))
			// By io.Copy: a method of this name is read as a turn to write (turn_test.go).
			_, err = io.Copy(into, bytes.NewReader(piece))
		} else if errors.Is(err, ErrNotFound) {
			err = errors.New("a piece of it is gone")
		}
	}
	if err == nil && written != f.Size {
		err = fmt.Errorf("%d bytes of %d are there", written, f.Size)
	}
	if err != nil {
		return fmt.Errorf("the file of a freebie: %w", err)
	}
	return nil
}

const giftColumns = "submission_id, form_id, freebie_id, name, email, key, on_page, until"

func scanGift(row dbconn.RowScanner) (g Gift, err error) {
	err = row.Scan(&g.SubmissionID, &g.FormID, &g.FreebieID, (*text)(&g.Name), (*text)(&g.Email), (*text)(&g.Key), &g.OnPage, (*when)(&g.Until))
	return g, err
}

// GiftOfSent is what the first try of a filled-in form got, which was sent again with its key
// (tookBefore). Returns ErrNotFound if that got nothing.
func GiftOfSent(s *Store, form, sentKey string, data map[string]string, now time.Time) (Gift, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Gift{}, fmt.Errorf("a gift of %s: %w", form, err)
	}
	// An id and no message. The "+" has SQLite look through the messages of that time, as
	// tookBefore does, and not through all of the form.
	var id string
	var row int64
	err = s.conn().QueryRow("SELECT id, rowid FROM submissions WHERE created_at >= ? AND +form_id = ? AND sent_key = ? AND data = ? "+
		"ORDER BY created_at, rowid LIMIT 1", dbconn.Timestamp(now.Add(-triedAgainWithin)), form, sentKey, string(raw)).Scan(&id, &row)
	if err != nil {
		return Gift{}, fmt.Errorf("a gift of %s: %w", form, err)
	}
	return s.GiftOf(id)
}

// Folder is where the database of s lies, and what is put aside for it.
func Folder(s *Store) (string, error) { return s.folder() }

// Gift is who got a freebie of a form with this key, that of the page or of an email, whether it
// still works or not. Until is that of the key. Returns ErrNotFound if nobody of that form has it.
func (s *Store) Gift(form, key string) (Gift, error) {
	g, err := scanGift(s.conn().QueryRow("SELECT "+giftColumns+" FROM gifts WHERE key = ? AND form_id = ? "+
		"UNION ALL SELECT g.submission_id, g.form_id, g.freebie_id, g.name, g.email, k.key, g.on_page, k.until "+
		"FROM gift_keys k JOIN gifts g ON g.submission_id = k.submission_id WHERE k.key = ? AND g.form_id = ?",
		key, form, key, form))
	if err != nil {
		return Gift{}, fmt.Errorf("a gift of %s: %w", form, err)
	}
	return g, nil
}

// GiftOf is what one message got. Returns ErrNotFound if it got nothing.
func (s *Store) GiftOf(submission string) (Gift, error) {
	g, err := scanGift(s.conn().QueryRow("SELECT "+giftColumns+" FROM gifts WHERE submission_id = ?", submission))
	if err != nil {
		return Gift{}, fmt.Errorf("the gift of a message: %w", err)
	}
	return g, nil
}

// soundWork refuses a database, attached to ours as theirs, with a freebie or a tag that this
// version would not have written.
func soundWork(ours *sql.DB) error {
	if err := soundFreebies(ours); err != nil {
		return err
	}
	return soundTags(ours)
}

// soundFreebies refuses a database, attached to ours as theirs, with a freebie that this version
// could not have saved: a file that is not whole or is too large, or a link that can't be given.
// What a file is called is not asked: what counts as a program grows, and is judged when a file
// is given out. No file is held in memory for it: SQLite tells a blob's length without it.
func soundFreebies(ours *sql.DB) error {
	var wrong bool
	err := ours.QueryRow(`SELECT EXISTS (SELECT 1 FROM theirs.freebie_files WHERE typeof(bytes) <> 'blob' OR length(bytes) > ?)
		OR EXISTS (SELECT 1 FROM theirs.freebies f LEFT JOIN
				(SELECT freebie_id, file, count(*) AS rows, count(DISTINCT piece) AS numbers, min(piece) AS first,
					max(piece) AS last, sum(length(bytes)) AS total FROM theirs.freebie_files GROUP BY freebie_id, file) p
				ON p.freebie_id = f.id AND p.file = f.file
			WHERE coalesce(f.link, '') = ''
				AND NOT (coalesce(f.link_waits, '') <> '' AND coalesce(f.file, '') = '' AND coalesce(f.size, 0) = 0) AND (typeof(f.size) <> 'integer' OR f.size NOT BETWEEN 1 AND ?
				OR p.total IS NOT f.size OR p.first <> 1 OR p.last <> p.rows OR p.numbers <> p.rows))`,
		filePiece, freebie.Most).Scan(&wrong)
	if err != nil {
		return fmt.Errorf("the files of its freebies: %w", err)
	}
	if wrong {
		return fmt.Errorf("%w: in the file of a freebie", sqlfile.ErrWrongValue)
	}
	err = dbconn.Each(ours, func(row dbconn.RowScanner) (link string, err error) { return link, row.Scan(&link) },
		func(link string) error {
			if !freebie.Link(link) {
				return fmt.Errorf("%w: in the link of a freebie", sqlfile.ErrWrongValue)
			}
			return nil
		}, "SELECT link FROM theirs.freebies WHERE link <> '' UNION ALL SELECT link_waits FROM theirs.freebies WHERE link_waits <> ''")
	if err != nil {
		return fmt.Errorf("the links of its freebies: %w", err)
	}
	return nil
}

// WithoutFreebie is an Allowance of a plan that has no freebie: what is let in by it gets none,
// and where its form gives one, a run says that the plan has none.
func (a Allowance) WithoutFreebie() Allowance {
	a.noFreebie = true
	return a
}

// give notes, in the write that lets a message in, that it gets what its form gives, if that
// gives anything, and writes the run of its email where it has an address. A message gets it once.
// By an Allowance without the freebie it gets nothing but a run that was left out for the plan,
// and it gets nothing later either.
func give(tx *sql.Tx, a Allowance, formID, submissionID, data string, onPage bool) error {
	var freebieID string
	var chosen bool
	err := tx.QueryRow( // One with a link that waits and nothing else gives nothing yet.
		"SELECT g.id, f.chosen_fields FROM freebies g JOIN forms f ON f.id = g.form_id "+
			"WHERE g.form_id = ? AND (g.link <> '' OR g.file <> '')", formID).Scan(&freebieID, &chosen)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("what its form gives: %w", err)
	}
	// A message with a run has had its answer: what the plan did not have is not sent later.
	var had bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM runs WHERE submission_id = ? AND step_id = ?)", submissionID, StepFreebie).Scan(&had); err != nil || had {
		return err
	}
	if a.noFreebie {
		return noteFreebieRun(tx, formID, submissionID, RunIsOut, WhyPlan, "", dbconn.Timestamp(orNow(a.now)))
	}
	var typed map[string]string
	if err := json.Unmarshal([]byte(data), &typed); err != nil {
		// It is let in all the same, as one with nothing to read.
		typed = nil
	}
	// Only a form that takes chosen fields has a list to read, on this connection, and what
	// can't be read is never "no address".
	rules := fields.Rules{Any: true}
	if chosen {
		if rules, _, err = accepting(tx, formID); err != nil {
			return fmt.Errorf("whose address it has: %w", err)
		}
	}
	key, err := randomKey()
	if err != nil {
		return err
	}
	email := rules.Writer(typed).Email()
	n, err := dbconn.Changed(tx.Exec("INSERT INTO gifts ("+giftColumns+", person) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (submission_id) DO NOTHING",
		submissionID, formID, freebieID, sender.NameTyped(typed), email, key, onPage, dbconn.Timestamp(orNow(a.now).Add(GiftFor)), sender.Mailbox(email)))
	if err != nil {
		return fmt.Errorf("write its gift: %w", err)
	}
	if n == 0 || sender.Blank(email) {
		return nil
	}
	return noteFreebieRun(tx, formID, submissionID, RunWaits, "", "", "")
}

// noteFreebieRun writes the run of the email of a message's freebie, after those of the steps of
// its form.
func noteFreebieRun(tx *sql.Tx, formID, submissionID string, state RunState, why Why, said, ended string) error {
	if _, err := tx.Exec("INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, said, ended_at) "+
		"SELECT "+newRunID+", ?, ?, ?, coalesce(max(place), 0) + 1, ?, ?, ?, ? FROM steps WHERE form_id = ?",
		submissionID, StepFreebie, StepFreebie, state, why, said, ended, formID); err != nil {
		return fmt.Errorf("write the run of its freebie: %w", err)
	}
	return nil
}

// ErrLinkChanged says that the link that waits, or its email, is another by now than was shown.
var ErrLinkChanged = errors.New("the link or its email was changed in the meantime")

// TurnOnLink is a person who has a form give the link that waits, as it was shown to them, in place
// of what it gives: ErrLinkChanged where another one waits by now, or its email has other words,
// which a person says yes to as well. turned is false where none
// waits any more, and nothing changes. The words of its email stay, and a file that was given
// before is gone. ErrNotFound says that the form gives nothing and has none that waits.
func (s *Store) TurnOnLink(shown Freebie) (turned bool, err error) {
	err = s.write("turn link on", func(tx *sql.Tx) error {
		now, err := scanFreebie(tx.QueryRow("SELECT "+freebieColumns+" FROM freebies WHERE form_id = ?", shown.FormID))
		if err != nil || now.LinkWaits == "" {
			return err
		}
		if now.LinkWaits != shown.LinkWaits || now.LinkName != shown.LinkName || now.Subject != shown.Subject || now.Text != shown.Text {
			return ErrLinkChanged
		}
		if _, err := tx.Exec("UPDATE freebies SET link = link_waits, name = link_name, "+
			"size = 0, file = '', since = ?, link_waits = '', link_name = '', link_by = '', link_at = '' WHERE form_id = ?",
			dbconn.Timestamp(time.Now()), shown.FormID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM freebie_files WHERE freebie_id = ?", now.ID); err != nil {
			return err
		}
		turned = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("turn on the link of %s: %w", shown.FormID, err)
	}
	return turned, nil
}

// DropLink is a person who says no to the link that waits. What the form gives stays; where it
// gives nothing yet, nothing is left. ErrNotFound says that none waits.
func (s *Store) DropLink(form string) error {
	err := s.write("drop link", func(tx *sql.Tx) error {
		now, err := scanFreebie(tx.QueryRow("SELECT "+freebieColumns+" FROM freebies WHERE form_id = ?", form))
		if err != nil {
			return err
		}
		if now.LinkWaits == "" {
			return ErrNotFound
		}
		drop := "UPDATE freebies SET link_waits = '', link_name = '', link_by = '', link_at = '' WHERE form_id = ?"
		if now.Empty() {
			drop = "DELETE FROM freebies WHERE form_id = ?"
		}
		_, err = tx.Exec(drop, form)
		return err
	})
	if err != nil {
		return fmt.Errorf("drop the link of %s: %w", form, err)
	}
	return nil
}
