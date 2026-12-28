package hosted

import (
	"html/template"
	"maps"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/handler"
)

// What the tests from outside of this package take from those inside.

var allFrames struct {
	once sync.Once
	all  map[string]*template.Template
}

// Frames are all pages of the hosted service, each in the frame that it has.
func Frames(t *testing.T) map[string]*template.Template {
	allFrames.once.Do(func() {
		all := templates(t)
		for _, page := range handler.Pages {
			if !page.Bare {
				all[page.File] = framed(page.File)
			}
		}
		allFrames.all = all
	})
	return maps.Clone(allFrames.all)
}

// Reads is what one reads in the middle of a page, in one line.
func Reads(page string) string { return readable(mainOf.FindString(page)) }
