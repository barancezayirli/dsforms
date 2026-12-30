package handler

// What the pages of an organization and of its people are given (internal/hosted makes
// it), and the pages of an invite. It is here for the same reason as auth_pages.go.

// MenuPlace is one line of the menu that changes between organizations: one the person is in,
// or one they are invited to.
type MenuPlace struct {
	Name, Href string
	Open       bool // the one whose page this is
	Invite     bool
}

// MoreBox is what the part "notice" of parts.html is given for what is not in a plan: a
// title, a sentence and whom to ask for more, with one button. Without a contact there is
// no button.
func MoreBox(icon, title, text, contact string) map[string]any {
	box := map[string]any{"Kind": "info", "Icon": icon, "Title": title, "Text": text}
	if contact != "" {
		box["Link"], box["LinkText"], box["Button"] = "mailto:"+contact, askUs, true
	}
	return box
}

// ShownAs is how a notice of a kind is shown: the part's kind, and its mark where that is
// another one than the kind gives. A page without the menu asks here what base.html asks
// of its notice, so that one that says something didn't work is shown as one on each.
func ShownAs(kind string) (shown, icon string) {
	f := FlashData{Type: kind}
	return f.Kind(), f.Icon()
}

// OrganizationData is organization.html: the settings of an organization, or what a member
// reads of it, and leaving.
type OrganizationData struct {
	PageData
	Name   string
	Typed  string // in the field
	You    string // "You are an admin."
	Edits  bool   // whoever looks may change the name
	Owners []string
	Role   string   // what a member may do, in words
	Alone  bool     // the only owner, who can't leave
	Ask    Question // before leaving
	Mistakes
	Error string

	Tabs       bool       // whoever looks has the tab "Data" beside this one
	OnlyOwners []string   // who can export everything, for one who is told and can't
	Export     *ExportBox // the tab "Data" is shown in place of the settings

	Deletes bool       // the tab "Data" leads to deleting the organization
	Delete  *DeleteBox // the question before deleting it lies over the page
}

// DeleteBox asks before an organization is deleted for good.
type DeleteBox struct {
	Root  string
	Name  string // of the organization, which is typed
	Title string
	Label string   // of the field for the name
	Goes  []string // what goes with it, one line each
	Rest  string   // what becomes of what is paid and left over, "" for nothing
	Paid  string   // why it can't be deleted yet, "" where it can
	Mistakes
}

// ExportBox is the file with everything of an organization.
type ExportBox struct {
	Making      string // what is said while one is made
	Failed      bool
	File, About string // of the one that is there, "" for none
}

// PersonRow is one member on members.html.
type PersonRow struct {
	ID, Email string
	You       bool
	Says      string // the role, where it can't be changed here
	Roles     []Option
	Joined    string
	Remove    bool
	Ask       Question // before removing
}

// Option is one choice of a select or of radio buttons.
type Option struct {
	Value, Label, Says string
	Picked             bool
}

// InviteRow is one invite that waits.
type InviteRow struct {
	ID, Email, Says string
	Forms           bool // whoever looks may send it again and take it back
}

// RoleFact is one line of "What each role can do".
type RoleFact struct{ Role, Can string }

// MembersData is members.html.
type MembersData struct {
	PageData
	Name    string // of the organization
	Box     map[string]any
	Full    bool // there is no place for another
	Rows    []PersonRow
	Waiting []InviteRow
	Facts   []RoleFact
	Alone   bool // nobody else is in it, and nobody is asked
	Failed  string
}

// InviteFormData is members_invite.html.
type InviteFormData struct {
	PageData
	Box   map[string]any
	Full  bool
	Email string
	Roles []Option
	Error string // over the form
	Mistakes
}

// NewOrganizationData is organization_new.html, a further one.
type NewOrganizationData struct {
	PageData
	Box   map[string]any // in place of the form
	Typed string
	Mistakes
}

// NameData is organization_name.html, the first organization of whoever is in none.
type NameData struct {
	AssetVer string
	Root     string
	Notice   string // what an action just did
	// NoticeKind and NoticeIcon are how it is shown, as ShownAs gave them.
	NoticeKind, NoticeIcon string
	Box                    map[string]any
	Typed                  string
	Invites                []WaitingInvite // that wait for whoever is here, to join instead
	// Agents are those that run the service, for its owner who is in no organization (AgentRows).
	Agents []grantRow
	Mistakes
}

// WaitingInvite is an invite as the page of who names their first organization has it.
type WaitingInvite struct{ Organization, By, Href string }

// InviteData is invite.html: an invite that somebody can act on.
type InviteData struct {
	AssetVer string
	Root     string
	// State is "join" for who is signed in with its address, "other" for who is signed in
	// with another, "sign-in" for an address that has an account, and "new" for one that
	// has none.
	State        string
	ID           string // of the invite that the forms of the page are about
	Notice       string // what is not as the page before had it
	Organization string
	Title        string
	Icon         string
	Words        []Piece // who invites to what, and what to do
	By           string  // who invites
	Email        string  // the invited address
	SignedInAs   string
	SignIn       string // where to sign in and come back
	Terms        []Piece
	Privacy      []Piece // as on the page to sign up
	Ticked       bool
	Mistakes
}
