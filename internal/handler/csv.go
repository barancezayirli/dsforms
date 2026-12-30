package handler

import (
	"fmt"
	"net/http"

	"github.com/barancezayirli/formward/internal/sheet"
)

// sendCSV sends records as a download: the fixed columns of each, then one for
// every field that any of them has, as sheet.Columns says, theirs as its Theirs. line says what one
// record has in the fixed columns, and its fields. Each row is made as it is written, so that what is held does not grow with the columns
// times the records. A download that is cut short is said as sheet.Write says it.
func sendCSV[T any](w http.ResponseWriter, file string, fixed []string, records []T, theirs func(string) bool, line func(T) ([]string, map[string]string)) error {
	columns := sheet.Columns{Theirs: theirs}
	for _, record := range records {
		_, data := line(record)
		columns.Add(data)
	}
	header := columns.Header(fixed)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, file))
	return sheet.Write(w, header, len(records), func(yield func([]string) bool) {
		for _, record := range records {
			if !yield(columns.Row(line(record))) {
				return
			}
		}
	})
}
