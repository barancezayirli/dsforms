package sender

import (
	"fmt"
	"strconv"
)

// MoreFields says how many fields of a submission a notice leaves out, in an
// email and in a chat alike.
func MoreFields(n int) string {
	s := "s"
	if n == 1 {
		s = ""
	}
	return fmt.Sprintf("And %s more field%s.", Count(n), s)
}

// Count writes a count for a person, on a page, in a notice and in an email:
// with a comma between the thousands, "4,812".
func Count(n int) string {
	s := strconv.Itoa(n)
	sign := 0
	if n < 0 {
		sign = 1
	}
	for at := len(s) - 3; at > sign; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}

// Counted is n with the word for what there is of it: one where there is one, and many
// after a Count otherwise.
func Counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return Count(n) + " " + many
}
