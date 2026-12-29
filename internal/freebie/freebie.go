// Package freebie has the rules for what a form can give to whoever fills it in: a file or a link
// (T41 of phase 4). It reads and writes nothing.
package freebie

// Most is how many bytes the file may have: 10 MB.
const Most = 10 << 20

// Name is the name that a file is kept and downloaded under, made of the one that it was sent with:
// the last part of its path, without what can't be seen, and short enough for every computer.
func Name(sent string) string { panic("todo") }

// Program says whether a file is a program or a script, by the name it was sent with or by its
// first bytes.
func Program(sent string, first []byte) bool { panic("todo") }

// Link says whether this can be given as a link: a full http or https address without a password.
func Link(typed string) bool { panic("todo") }

// Size is how a page says how large a file is, as in "1.8 MB".
func Size(bytes int64) string { panic("todo") }

// Over is Size for a file that is too large. It is rounded up, so that it never says "10 MB".
func Over(bytes int64) string { panic("todo") }
