package setup

// The sentences of the rules that are said in more than one place, or are long. The exported ones
// are said by a page of the admin too. Those that no drawing has are marked "not drawn".
const (
	StepsFull      = "This form has 10 actions, and can have no more. Remove one to add another." // not drawn
	PageTwice      = "Already in the list. A form shows one page."                                // not drawn
	twentyTwice    = "Already in the list. A form saves people in Twenty once."                   // not drawn
	noAddressTyped = "Type the address."                                                          // not drawn
	noEmailTyped   = "Type an email address."                                                     // not drawn
	noPageTyped    = "Type the address of your page."                                             // not drawn
	noSuchKind     = "There is no action of this kind."                                           // not drawn; no page sends one

	NoHTTPS       = "Start the address with https://"                                              // drawn
	NotWebAddress = "This is not a web address. It starts with https:// and names a server."       // not drawn
	InsideAddress = "This address is inside a private network, so it can't be used."               // not drawn
	NotAPage      = "Type a full address that starts with https://, or a path that starts with /." // not drawn

	ChooseWaitlist = "Choose a waitlist."
	WaitlistIsGone = "This waitlist is gone" // of an action to one that was deleted
	WaitlistGone   = WaitlistIsGone + ". Choose another"

	chosenTwice   = "%s is chosen twice. Only Name and Note can take two fields." // not drawn
	noNameOrEmail = "Choose a field for Name or Email."                           // not drawn
	notOffered    = "Choose a place from the list."                               // not drawn

	notALink = "That isn't a full web address. Start it with https:// or http://."
	tooLong  = "That is too long."

	noTagTyped = `Type a tag, or choose "Every message".`
)
