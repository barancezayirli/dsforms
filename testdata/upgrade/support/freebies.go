package support

import (
	"fmt"
	"strings"
)

// AFreebie is what a copy of the data has of what a form gives (T41 of phase 4), and whether a
// restore takes that copy.
type AFreebie struct {
	What string
	// Do are the statements that make it so, in a copy that has a file and a link.
	Do    string
	Sound bool
}

const (
	aPiece     = 256 << 10 // the most that one piece of a file has
	wholeFile  = 10 << 20  // the most that a file has
	ofItsFile  = "(SELECT min(id) FROM freebies WHERE link = '')"
	ofItsLink  = "(SELECT min(id) FROM freebies WHERE link <> '')"
	inItsPlace = "INSERT INTO freebie_files (freebie_id, file, piece, bytes) VALUES (" + ofItsFile + ", (SELECT file FROM freebies WHERE id = " + ofItsFile + "), %d, zeroblob(%d));"
)

// Freebies are the ways in which a copy can be wrong about a file or a link, and the least and the
// most that is right.
func Freebies() (all []AFreebie) {
	file := func(sound bool, what string, size int, from int, pieces ...int) {
		do := fmt.Sprintf("DELETE FROM freebie_files WHERE freebie_id = %s; UPDATE freebies SET size = %d WHERE id = %[1]s;", ofItsFile, size)
		for i, bytes := range pieces {
			if bytes >= 0 { // or there is none of this number
				do += fmt.Sprintf(inItsPlace, from+i, bytes)
			}
		}
		all = append(all, AFreebie{"a file " + what, do, sound})
	}
	const none = -1
	most := make([]int, wholeFile/aPiece)
	for i := range most {
		most[i] = aPiece
	}
	file(true, "of 10 MB", wholeFile, 1, most...)
	file(true, "of one byte", 1, 1, 1)
	file(true, "of three pieces", 2*aPiece+7, 1, aPiece, aPiece, 7)

	file(false, "that is said to be a byte longer", 2*aPiece+8, 1, aPiece, aPiece, 7)
	file(false, "that is said to be a byte shorter", 2*aPiece+6, 1, aPiece, aPiece, 7)
	file(false, "that is said to be shorter than nothing", -5, 1, aPiece, aPiece, 7)
	file(false, "that is said to have no end", 1<<62, 1, aPiece, aPiece, 7)
	file(false, "that is said to be empty", 0, 1, aPiece)
	file(false, "that is empty", 0, 1)
	file(false, "that is one empty piece", 0, 1, 0)
	file(false, "of which nothing is there", 2*aPiece, 1)
	file(false, "without its first piece", 2*aPiece+7, 1, none, aPiece, 7)
	file(false, "without a piece in the middle", 2*aPiece+7, 1, aPiece, none, 7)
	file(false, "without its last piece", 2*aPiece+7, 1, aPiece, aPiece)
	file(false, "whose pieces begin at 2, and add up", aPiece+7, 2, aPiece, 7)
	file(false, "whose pieces begin at 0, and add up", aPiece+7, 0, aPiece, 7)
	file(false, "whose pieces have a gap, and add up", aPiece+7, 1, aPiece, none, 7)
	file(false, "with a piece of a byte too much", aPiece+1, 1, aPiece+1)
	file(false, "that is one piece", wholeFile, 1, wholeFile)
	file(false, "of a byte more than 10 MB", wholeFile+1, 1, append(most, 1)...)
	all = append(all, AFreebie{"a file whose pieces are of another", "UPDATE freebie_files SET file = file || '-zz' WHERE freebie_id = " + ofItsFile, false})
	// The list of programs grows, and a copy of before is still a sound one.
	all = append(all, AFreebie{"a file with the name of a program", "UPDATE freebies SET name = 'setup.exe' WHERE id = " + ofItsFile, true})

	for link, sound := range map[string]bool{
		"https://boxworks.example/guide?a=b#page": true, "http://boxworks.example:65535/": true,
		"javascript:alert(1)": false, "JavaScript://boxworks.example/%0aalert(1)": false, "data:text/html,zz": false, "file:///etc/hosts": false,
		"ftp://boxworks.example/guide": false, "boxworks.example/guide": false, "//boxworks.example/guide": false, "https:///guide": false, "zz": false, " ": false,
		"https://ada:secret@boxworks.example/": false, "https://boxworks.example/a b": false, "https://boxworks.example/a\r\nX: y": false,
		"https://boxworks.example/\u202egpj": false, "https://boxworks.example:65536/": false,
	} {
		// One that an agent set is given out once a person says yes, and nobody looks at it anew.
		all = append(all, AFreebie{fmt.Sprintf("the link %+q, which waits", link), "UPDATE freebies SET link_waits = '" + strings.ReplaceAll(link, "'", "''") + "', link_by = 'An agent' WHERE id = " + ofItsLink, sound})
		all = append(all, AFreebie{fmt.Sprintf("the link %+q", link), "UPDATE freebies SET link = '" + strings.ReplaceAll(link, "'", "''") + "' WHERE id = " + ofItsLink, sound})
	}
	return all
}

// Make makes a copy so, whatever its own rules say.
func (f AFreebie) Make(copied string) error {
	db, err := Open(copied)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA ignore_check_constraints = ON; BEGIN; " + f.Do + "; COMMIT"); err != nil {
		return fmt.Errorf("%s: %w", f.What, err)
	}
	return nil
}
