package handler

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestNamesWithoutEndAreNotAllKept: visitors pick the names of fields. What is counted of them
// stays small, and every field still stands in its row.
func TestNamesWithoutEndAreNotAllKept(t *testing.T) { // PAY-AC34
	t.Parallel()
	var c Columns
	records := make([]map[string]string, namesCounted) // the last one has the others forgotten
	for i := range records {
		records[i] = map[string]string{"email": "a@b.example", fmt.Sprintf("field-%06d", i): fmt.Sprint("value-", i)}
		c.Add(records[i])
		if len(c.has) > namesCounted+1 {
			t.Fatalf("%d names are kept", len(c.has))
		}
	}
	header := c.Header(nil)
	if len(header) != columnsForFields+1 || !slices.Contains(header, "email") || header[columnsForFields] != otherFields {
		t.Fatalf("the header has %d columns", len(header))
	}
	for _, i := range []int{0, len(records) - 1} {
		if row := strings.Join(c.Row(nil, records[i]), "\n"); !strings.Contains(row, fmt.Sprint("value-", i)) {
			t.Errorf("the value of record %d is lost: %.200q", i, row)
		}
	}
	// Long names are forgotten by their bytes too.
	var long Columns
	for i := range 2000 {
		long.Add(map[string]string{fmt.Sprint(strings.Repeat("n", 10000), i): "x"})
		if long.bytes > 2*(columnsForFields+1)*10010+bytesOfNames {
			t.Fatalf("%d bytes of names are kept", long.bytes)
		}
	}
}
