package handler

// The page of a deletion that the agent of whoever runs the hosted service asked for (service_delete.html).
// What it says is made in internal/hosted.

// DeletionData is that page: the question, or else how it stands.
type DeletionData struct {
	AssetVer string
	Tab      string // the title of the tab, without the product

	Ask *DeletionAsk // nil: the page says how it stands

	Icon, Title, Words string
	Back               string // where its button leads, "" for none
}

// DeletionAsk is the question, which a person answers.
type DeletionAsk struct {
	ID, Title, Button string // the button that deletes
	Facts             []Fact
	Days              int // of notice that the terms promise the owners of an organization, 0 for an account
	Until             string
	Read              string // the mark of the reason that stands here, which a yes sends back
	Changed           string // said where a yes was to another reason
	PasswordWrong     string
	TooMany           string
}

// Fact is one line of what goes: what it is, and what there is of it, one thing to a line.
type Fact struct{ Key, Value string }
