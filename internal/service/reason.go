package service

import "errors"

// Why a reason can't be told to the owners of an organization. Each is told as it is to whoever wrote the reason, and
// repeats nothing of it.
var (
	ErrReasonLink   = errors.New("the reason has a link, an address or a domain in it, and it goes into an email of ours")
	ErrReasonHidden = errors.New("the reason has signs in it that nobody sees")
	ErrReasonLong   = errors.New("the reason is too long")
)

// ReasonToTell is a reason as the owners of an organization are told it, without the blanks around it, or why they can't
// be: ErrNoReason or one of these. Every way to suspend asks it.
func ReasonToTell(typed string) (string, error) { panic("todo") }
