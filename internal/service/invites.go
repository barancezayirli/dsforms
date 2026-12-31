package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
)

// Invite is one that waits for its answer.
type Invite struct {
	ID           string
	Organization string
	Email        string
	Role         Role
	By           string // an account's id
	SentAt       time.Time
	Until        time.Time
}

const inviteColumns = "id, organization_id, email, role, invited_by, sent_at, until"

func scanInvite(sc dbconn.RowScanner) (i Invite, err error) {
	err = sc.Scan(&i.ID, &i.Organization, &i.Email, &i.Role, &i.By, &i.SentAt, &i.Until)
	return i, err
}

// CreateInvite invites an email address and gives the secret part of the link, of which only
// the hash is kept. ID and SentAt are made here. Who sends it has to be a member who may, at
// that moment: an owner, or an admin for any role but owner. It ends an earlier one to the
// same address. A plan has so many people, and an invite that waits is one of them: one more
// is refused with a *plan.FullError, which the one that takes an earlier one's place is not.
func (m *Main) CreateInvite(i Invite) (raw string, made Invite, err error) {
	if i.Until.IsZero() {
		return "", Invite{}, errors.New("create invite: it has no end")
	}
	if i.Email, err = readEmail(i.Email); err != nil {
		return "", Invite{}, fmt.Errorf("create invite: %w", err)
	}
	raw, hash, err := access.NewLink()
	if err != nil {
		return "", Invite{}, fmt.Errorf("create invite: %w", err)
	}
	i.ID, i.SentAt, i.Until = uuid.New().String(), m.now(), i.Until.UTC().Truncate(time.Second)
	err = m.write(func(tx *sql.Tx) error {
		var replaces bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM invites WHERE organization_id = ? AND email = ? AND until > ?)",
			i.Organization, i.Email, dbconn.Timestamp(i.SentAt)).Scan(&replaces); err != nil {
			return err
		}
		// Who may, and whether the address is a member's, the database judges as it writes.
		// That is said before anything of the plan's numbers.
		if _, err := tx.Exec("INSERT INTO invites ("+inviteColumns+", link_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?) "+
			"ON CONFLICT (organization_id, email) DO UPDATE SET id = excluded.id, email = excluded.email, role = excluded.role, "+
			"invited_by = excluded.invited_by, sent_at = excluded.sent_at, until = excluded.until, link_hash = excluded.link_hash",
			i.ID, i.Organization, i.Email, i.Role, i.By, dbconn.Timestamp(i.SentAt), dbconn.Timestamp(i.Until), hash); err != nil {
			return err
		}
		if replaces {
			return nil
		}
		return m.roomForAPerson(tx, i.Organization, i.ID)
	})
	if err != nil {
		return "", Invite{}, failed("create invite", err)
	}
	return raw, i, nil
}

// Invites is those of an organization that still wait, the oldest first.
func (m *Main) Invites(organization string) ([]Invite, error) {
	out, err := dbconn.All(m.db, scanInvite, "SELECT "+inviteColumns+" FROM invites WHERE organization_id = ? AND until > ? ORDER BY sent_at, id",
		organization, dbconn.Timestamp(m.now()))
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", err)
	}
	return out, nil
}

// LookAtInvite gives an invite that still waits, and doesn't use it up.
func (m *Main) LookAtInvite(raw string) (Invite, error) {
	i, err := scanInvite(m.db.QueryRow("SELECT "+inviteColumns+" FROM invites WHERE link_hash = ? AND until > ?",
		access.LinkHash(raw), dbconn.Timestamp(m.now())))
	if err != nil {
		return Invite{}, fmt.Errorf("look at invite: %w", err)
	}
	return i, nil
}

// TakeBackInvite ends one of an organization's, and says whether there was one. by is the
// account that asks: an owner, or an admin for what no owner sent (ErrOwnersInvite). For
// anybody else it is ErrMayNotInvite.
func (m *Main) TakeBackInvite(organization, id, by string) (taken bool, err error) {
	err = m.write(func(tx *sql.Tx) error {
		role, err := roleIn(tx.QueryRow, organization, by)
		switch {
		case errors.Is(err, sql.ErrNoRows) || err == nil && role != Owner && role != Admin:
			return ErrMayNotInvite
		case err != nil:
			return err
		}
		var owners bool
		err = tx.QueryRow("SELECT "+ownersInvite+" FROM invites i WHERE i.organization_id = ? AND i.id = ?",
			dbconn.Timestamp(m.now()), organization, id).Scan(&owners)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		case owners && role != Owner:
			return ErrOwnersInvite
		}
		_, err = tx.Exec("DELETE FROM invites WHERE organization_id = ? AND id = ?", organization, id)
		taken = err == nil
		return err
	})
	if err != nil {
		return false, fmt.Errorf("take back invite: %w", err)
	}
	return taken, nil
}

// peopleOfEach is people of an organization o: the moment, and the id of an invite that is left out.
const peopleOfEach = "(SELECT COUNT(*) FROM members WHERE organization_id = o.id) + " +
	"(SELECT COUNT(*) FROM invites WHERE organization_id = o.id AND until > ? AND id <> ?)"

// people is how many an organization has as row reads it: its members, and the invites that
// wait, but for the one with the id of but.
func (m *Main) people(row func(string, ...any) *sql.Row, organization, but string) (n int, err error) {
	err = row("SELECT "+peopleOfEach+" FROM organizations o WHERE o.id = ?", dbconn.Timestamp(m.now()), but, organization).Scan(&n)
	return n, err
}

// roomForAPerson says whether the plan has one more person beside those there are, the
// invite with the id of not among them.
func (m *Main) roomForAPerson(tx *sql.Tx, organization, of string) error {
	may, err := m.inForce(tx.QueryRow, organization)
	if err != nil {
		return err
	}
	people, err := m.people(tx.QueryRow, organization, of)
	if err != nil {
		return err
	}
	if room := may.Room(plan.Users, plan.Usage{Users: people}); room.Full() {
		return &plan.FullError{Room: room}
	}
	return nil
}

// Join makes an account a member by an invite, which works once and for its address alone:
// ErrForSomebodyElse leaves it as it was. It is ErrNotVerified for an account that waits,
// and a *plan.FullError when the plan has no place any more, the invite's own being theirs:
// it goes on waiting then. For whoever is a member already it is ErrAlreadyMember, and the
// invite ends.
func (m *Main) Join(raw, userID string) (Membership, error) {
	return m.join("join", "i.link_hash = ?", access.LinkHash(raw), userID, ErrForSomebodyElse, ErrNotVerified)
}

// JoinInvited is Join for an invite that is asked for by its id: ErrNotFound for whoever it
// was not sent to, as for one that never was.
func (m *Main) JoinInvited(id, userID string) (Membership, error) {
	return m.join("join", "i.id = ?", id, userID, ErrNotFound, ErrNotFound)
}

// join makes userID a member by the invite that which and its value name, and ends it, in
// one write.
func (m *Main) join(doing, which, value, userID string, notTheirs, waiting error) (Membership, error) {
	joined := Membership{UserID: userID, Since: m.now()}
	already := false
	err := m.write(func(tx *sql.Tx) error {
		var id string
		var theirs, waits bool
		if err := tx.QueryRow(
			"SELECT i.id, i.organization_id, i.role, u.username, u.username = i.email COLLATE NOCASE, u.waits FROM invites i, users u "+
				"WHERE "+which+" AND i.until > ? AND u.id = ?",
			value, dbconn.Timestamp(joined.Since), userID,
		).Scan(&id, &joined.Organization, &joined.Role, &joined.Email, &theirs, &waits); err != nil {
			return err
		}
		switch {
		case !theirs:
			return notTheirs
		case waits:
			return waiting
		}
		_, is, err := whoIs(tx, joined.Organization, userID)
		if err != nil {
			return err
		}
		if already = is != ""; !already {
			if err := m.addMember(tx, joined, id); err != nil {
				return err
			}
		}
		_, err = tx.Exec("DELETE FROM invites WHERE id = ?", id)
		return err
	})
	if err == nil && already {
		err = ErrAlreadyMember
	}
	if err != nil {
		return Membership{}, failed(doing, err)
	}
	return joined, nil
}

// addMember makes somebody a member by the invite with the id of, whose place is theirs.
func (m *Main) addMember(tx *sql.Tx, joined Membership, of string) error {
	if err := m.roomForAPerson(tx, joined.Organization, of); err != nil {
		return err
	}
	_, err := tx.Exec("INSERT INTO members (organization_id, user_id, role, since) VALUES (?, ?, ?, ?)",
		joined.Organization, joined.UserID, joined.Role, dbconn.Timestamp(joined.Since))
	return err
}

// verifiedEmail is the email of the account bound to it, once that is verified.
const verifiedEmail = "(SELECT username FROM users WHERE id = ? AND waits = 0)"

// InvitesTo is those that wait for somebody's verified email, the oldest first.
func (m *Main) InvitesTo(userID string) ([]Invite, error) {
	out, err := dbconn.All(m.db, scanInvite, "SELECT "+inviteColumns+" FROM invites WHERE email IN "+verifiedEmail+" AND until > ? ORDER BY sent_at, id",
		userID, dbconn.Timestamp(m.now()))
	if err != nil {
		return nil, fmt.Errorf("list the invites to somebody: %w", err)
	}
	return out, nil
}

// DeclineInvite ends an invite that was sent to somebody, who says no. It is ErrNotFound
// for whoever it was not sent to.
func (m *Main) DeclineInvite(id, userID string) error {
	res, err := m.db.Exec("DELETE FROM invites WHERE id = ? AND until > ? AND email IN "+verifiedEmail,
		id, dbconn.Timestamp(m.now()), userID)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("decline invite: %w", err)
	}
	return nil
}

// JoinAnew makes an account for the address an invite was sent to, verified as the link
// shows whose mailbox it is, and a member, in one write. An account that waits there makes
// room; one that is verified stays as it is: ErrEmailTaken. No place is a *plan.FullError.
func (m *Main) JoinAnew(raw, password, terms string, as ...Counted) (access.User, Membership, error) {
	fail := func(err error) (access.User, Membership, error) {
		return access.User{}, Membership{}, failed("join with a new account", err)
	}
	if sender.TrimBlank(terms) == "" {
		return fail(ErrNoTerms)
	}
	// The password is hashed before the write, which others wait for.
	invite, err := m.LookAtInvite(raw)
	if err != nil {
		return fail(err)
	}
	now := m.now()
	u, err := access.NewUser(invite.Email, password, now)
	if err != nil {
		return fail(err)
	}
	joined := Membership{UserID: u.ID, Since: now}
	var number string
	err = m.write(func(tx *sql.Tx) error {
		// As it is now: it can have been used or taken back meanwhile, or its time can have
		// ended while the password was hashed.
		var id string
		if err := tx.QueryRow("SELECT id, organization_id, email, role FROM invites WHERE link_hash = ? AND until > ?",
			access.LinkHash(raw), dbconn.Timestamp(m.now())).Scan(&id, &joined.Organization, &joined.Email, &joined.Role); err != nil {
			return err
		}
		if err := makesRoom(tx, joined.Email, ""); err != nil {
			return err
		}
		taken, err := emailTaken(tx, joined.Email)
		if err != nil {
			return err
		}
		if taken {
			return ErrEmailTaken
		}
		if err := acceptTerms(tx, u.ID, terms, now); err != nil {
			return err
		}
		if err := access.InsertUser(tx, u); err != nil {
			return err
		}
		if err := keepCounted(tx, u.ID, as); err != nil {
			return err
		}
		// The invite showed whose the address is, so the sign-up is over here.
		if number, err = signedUp(tx, u.ID); err != nil {
			return err
		}
		if err := m.addMember(tx, joined, id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM invites WHERE id = ?", id); err != nil {
			return err
		}
		u, err = access.UserIn(tx, u.ID)
		return err
	})
	if err != nil {
		return fail(err)
	}
	m.stepped(StepSignedUp, number, "")
	return u, joined, nil
}
