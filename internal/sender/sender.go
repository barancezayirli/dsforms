// Package sender has the rules for a submission's fields, whose names a stranger
// chose: which one says who wrote, which one is the text, and how a list cuts
// them short. The pages, the daily list and the emails all ask here. It imports
// nothing from internal/.
package sender

// Field is a field of a submission, as it was filled in.
type Field struct{ Key, Value string }

// Name is who wrote, whole.
func Name(data map[string]string) string { panic("todo") }

// Label is Name in a list.
func Label(data map[string]string) string { panic("todo") }

// Split separates the text from the other fields, which come in one order.
func Split(data map[string]string) (fields []Field, text string) { panic("todo") }

// Preview is the start of what someone wrote, in a list.
func Preview(data map[string]string) string { panic("todo") }

// Cut is the start of a text, for a list. It never splits what a reader sees as
// one character, and blanks between words count as one.
func Cut(s string, limit int) string { panic("todo") }
