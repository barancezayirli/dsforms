// Command hostedfolder fills an empty folder with what the hosted service keeps, for the
// browser tests (fill/fill.go). It reads what to make as JSON and writes what it made as JSON.
// support/hosted.ts calls it, before the program starts on the folder. It is in no program.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/barancezayirli/formward/e2e/support/hostedfolder/fill"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "hostedfolder:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: hostedfolder <folder>, with what to make as JSON on the standard input")
	}
	var want fill.Asked
	in := json.NewDecoder(os.Stdin)
	in.DisallowUnknownFields()
	if err := in.Decode(&want); err != nil {
		return fmt.Errorf("what to make: %w", err)
	}
	made, err := fill.Folder(args[0], want)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(made)
}
