// This program is for the browser tests (e2e/email.spec.ts): it reads letters as
// JSON and writes the styled version of each, as the mailer would send it. It
// stands below testdata, so it is not part of the app or of `go build ./...`.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/barancezayirli/formward/internal/letter"
)

func main() {
	var letters []letter.Letter
	in := json.NewDecoder(os.Stdin)
	in.DisallowUnknownFields()
	if err := in.Decode(&letters); err != nil {
		log.Fatal(err)
	}
	pages := []string{}
	for _, l := range letters {
		_, html, err := letter.Render(l)
		if err != nil {
			log.Fatal(err)
		}
		pages = append(pages, html)
	}
	if err := json.NewEncoder(os.Stdout).Encode(pages); err != nil {
		log.Fatal(err)
	}
}
