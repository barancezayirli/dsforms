package pay

// EveryPage reads a list that is given page by page, to its end or to the first error. read is given where a
// page begins, "" for the first, and says in next where the one behind it does, "" after the last; take is
// given what each page holds.
func EveryPage[T any](read func(after string) (some []T, next string, err error), take func([]T)) error {
	for after := ""; ; {
		some, next, err := read(after)
		if err != nil {
			return err
		}
		take(some)
		if next == "" {
			return nil
		}
		after = next
	}
}
