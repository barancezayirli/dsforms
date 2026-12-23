package service

import "errors"

// What is wrong with the name of an organization.
var (
	ErrNoName       = errors.New("the name is empty")
	ErrLongName     = errors.New("the name has more than 60 letters")
	ErrNameIsALink  = errors.New("the name can be read as a web address")
	ErrNameIsHidden = errors.New("the name has a line break or a sign that nobody sees")
)

// ReadName is the name of an organization as it is kept: without the blanks at its ends.
// Everything that takes one asks it, as our emails carry the name.
func ReadName(string) (string, error) { panic("todo") }
