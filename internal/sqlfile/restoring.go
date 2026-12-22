package sqlfile

import "errors"

// ErrRestoring is what whoever writes is told while a restore is running.
var ErrRestoring = errors.New("A restore is running. Wait and try again.")

// While a restore has put another database under the data's name and has not
// finished, nobody may write into it: the restore may still take it away again.
// So a restore holds the database's folder, and a writer about to commit asks
// whether it is held. A lock on the folder adds no file, and the system takes it
// back from a program that is killed.
