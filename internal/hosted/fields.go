package hosted

// How a cookie of the service keeps its fields: each with its length before it, so that
// nothing a field holds can be read as where one ends.

import (
	"strconv"
	"strings"
)

func joinFields(fields []string) string {
	var out strings.Builder
	for _, field := range fields {
		out.WriteString(strconv.Itoa(len(field)) + ":" + field)
	}
	return out.String()
}

// splitFields is what joinFields was given, and not ok for any text that it did not write.
func splitFields(text string) (fields []string, ok bool) {
	for text != "" {
		length, rest, found := strings.Cut(text, ":")
		n, err := strconv.Atoi(length)
		if !found || err != nil || n < 0 || n > len(rest) {
			return nil, false
		}
		fields, text = append(fields, rest[:n]), rest[n:]
	}
	return fields, true
}
