package sender

import "fmt"

// MoreFields says how many fields of a submission a notice leaves out, in an
// email and in a chat alike.
func MoreFields(n int) string {
	s := "s"
	if n == 1 {
		s = ""
	}
	return fmt.Sprintf("And %d more field%s.", n, s)
}
