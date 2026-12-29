// Command twenty is the Twenty of the browser tests: internal/twenty/twentytest over HTTP, on this
// computer alone. support/build.ts builds it, and support/twenty.ts starts one for each test that
// wants one and says what the test can have it do. It is in no program.
//
// It says its address and a key that holds, on one line. What a test wants comes as lines of JSON on
// its input, and each is answered with a line. It ends when its input does.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// nobody stands for the test, which twentytest wants: what would fail that ends this program, and
// with it whatever the spec waits for.
type nobody struct{ testing.TB }

func (nobody) Helper()                           {}
func (nobody) Cleanup(func())                    {}
func (nobody) Errorf(format string, args ...any) { log.Fatalf(format, args...) }
func (nobody) Fatalf(format string, args ...any) { log.Fatalf(format, args...) }
func (nobody) Fatal(args ...any)                 { log.Fatal(args...) }

// told is one thing that a test wants. support/twenty.ts says what each is.
type told struct{ Do, Key, Name, Label string }

func main() {
	log.SetFlags(0)
	log.SetPrefix("the Twenty of the tests: ")
	tw := twentytest.New(nobody{})
	here, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(http.Serve(here, tw.Handler())) }()
	says(map[string]string{"at": "http://" + here.Addr().String(), "key": tw.Key})
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		var one told
		if err := json.Unmarshal(in.Bytes(), &one); err != nil {
			log.Fatal(err)
		}
		says(does(tw, one))
	}
}

func does(tw *twentytest.Twenty, one told) any {
	switch one.Do {
	case "newKey":
		return tw.KeyWithout()
	case "addsKey":
		tw.AddKey(one.Key)
	case "endsKey":
		tw.EndKey(one.Key)
	case "addsField":
		tw.AddField(twentytest.Field{Name: one.Name, Label: one.Label, Type: "TEXT"})
	case "removesField":
		tw.RemoveField(one.Name)
	case "people":
		people := []string{}
		for _, who := range tw.Live(twentytest.People) {
			people = append(people, strings.TrimSpace(who.Text("name.firstName")+" "+who.Text("name.lastName"))+" <"+who.Text("emails.primaryEmail")+">")
		}
		return people
	default:
		log.Fatalf("nothing is called %q", one.Do)
	}
	return nil
}

func says(what any) {
	text, err := json.Marshal(what)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(text))
}
