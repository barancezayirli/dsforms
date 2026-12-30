package sheet

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
)

// A file has a column for each of columnsForFields fields at most. What a record has beyond them
// stands in one last column, otherFields, a line "name: value" for each.
const (
	columnsForFields = 200
	otherFields      = "Other fields"
	// setIn sets in every line of a field there but its first, so that no value can look
	// like another field.
	setIn = "    "
)

var lineBreak = regexp.MustCompile("\r\n|[\n\v\f\r\u0085\u2028\u2029]")

const (
	// As many names are counted, and so many bytes of them, before those that would get no
	// column anyway are forgotten: visitors pick the names.
	namesCounted, bytesOfNames = 5000, 4 << 20
)

// Columns are the columns of a file of records whose fields somebody else named: one for
// every field that any of them has, in the order of their names. Of more than
// columnsForFields the usual names keep a column, then other spellings of them
// (sender.Nearness), then those that most records have, and the last column is otherFields.
// Every record is given to Add, then Header, then each to Row.
type Columns struct {
	// Sparing forgets names that are too many to hold, and counts only since then those that
	// come again: a column can go to another field than it should. It is for the file with
	// everything of an organization alone, which is made beside everybody's requests and of
	// records that are not in memory. A download counts every name.
	Sparing bool
	// Theirs says that a field of this name has the address of whoever wrote, which keeps a
	// column as the usual names do (fields.Rules.Theirs). nil is none.
	Theirs    func(name string) bool
	has       map[string]int // how many records have each field
	bytes     int            // of the names in has
	most      int            // bytes before the next forgetting
	forgot    bool
	names     []string
	column    map[string]bool
	hasOthers bool
}

// Add counts the fields of a record.
func (c *Columns) Add(data map[string]string) {
	if c.has == nil {
		c.has, c.most = map[string]int{}, bytesOfNames
	}
	for name := range data {
		if c.has[name] == 0 {
			c.bytes += len(name)
		}
		c.has[name]++
	}
	if c.Sparing && (len(c.has) > namesCounted || c.bytes > c.most) {
		c.forget()
	}
}

// first is the names that get a column, in the order of their names.
func (c *Columns) first() []string {
	keys := slices.Sorted(maps.Keys(c.has))
	if len(keys) > columnsForFields {
		// The usual names, then other spellings of them, then those that most have, and of as
		// many the first by their names.
		slices.SortStableFunc(keys, func(x, y string) int {
			return cmp.Or(c.nearness(x)-c.nearness(y), c.has[y]-c.has[x])
		})
		keys = keys[:columnsForFields]
		slices.Sort(keys)
	}
	return keys
}

// nearness is sender.Nearness, and the field of the address is as another spelling of a usual
// name at least.
func (c *Columns) nearness(name string) int {
	if c.Theirs != nil && c.Theirs(name) {
		return min(sender.Nearness(name), 1)
	}
	return sender.Nearness(name)
}

// forget keeps the names that would get a column now. Nothing is lost by it: what has no
// column stands in the last one.
func (c *Columns) forget() {
	kept := make(map[string]int, columnsForFields)
	c.bytes = 0
	for _, name := range c.first() {
		kept[name] = c.has[name]
		c.bytes += len(name)
	}
	c.forgot = c.forgot || len(kept) < len(c.has)
	c.has, c.most = kept, max(bytesOfNames, 2*c.bytes)
}

// Header is the first line of the file: fixed, then the columns of the fields.
func (c *Columns) Header(fixed []string) []string {
	c.names = c.first()
	c.hasOthers = c.forgot || len(c.has) > len(c.names)
	c.column = make(map[string]bool, len(c.names))
	for _, name := range c.names {
		c.column[name] = true
	}
	header := append(slices.Clone(fixed), c.names...)
	if c.hasOthers {
		header = append(header, otherFields)
	}
	return header
}

// Row is the line of one record: fixed, then its fields.
func (c *Columns) Row(fixed []string, data map[string]string) []string {
	row := fixed
	for _, k := range c.names {
		row = append(row, data[k])
	}
	if c.hasOthers {
		var rest []string
		for _, name := range slices.Sorted(maps.Keys(data)) {
			if !c.column[name] {
				rest = append(rest, lineBreak.ReplaceAllString(name+": "+data[name], "${0}"+setIn))
			}
		}
		row = append(row, strings.Join(rest, "\n"))
	}
	return row
}
