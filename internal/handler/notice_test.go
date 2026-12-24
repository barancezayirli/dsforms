package handler

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

// shownNotice is the notice with these words, from its kind on: `notice-info" …`. It is empty
// on a page that has none with them.
func shownNotice(page, words string) string {
	before, _, there := strings.Cut(page, words)
	if !there {
		return ""
	}
	_, notice, _ := strings.Cut(before[max(0, strings.LastIndex(before, `<div class="notice `)):], `<div class="notice `)
	return notice
}

// TestANoticeLooksAsWhatItSays: one that says something didn't work is shown as one, on every
// page with the menu and on the one that names the first organization, and one that says it
// worked never is.
func TestANoticeLooksAsWhatItSays(t *testing.T) { // ORG-AC11, ORG-AC8
	t.Parallel()
	const words = "Words of a notice."
	templates, pages := allTemplates(t), populatedPageData()
	for kind, want := range map[string]struct{ shown, role, icon string }{
		"error":       {"error", "alert", "warning"},
		"success":     {"info", "status", "check-circle"},
		refusedNotice: {"info", "status", "warning"},
		waitingNotice: {"info", "status", clockIcon},
	} {
		looks := func(page, shown string) {
			notice := shownNotice(shown, words)
			if !strings.HasPrefix(notice, "notice-"+want.shown+`"`) || !strings.Contains(notice, `role="`+want.role+`"`) || !strings.Contains(notice, `href="#ph-`+want.icon+`"`) {
				t.Errorf("a notice of the kind %q is shown on %s as %.200q, want %v", kind, page, notice, want)
			}
		}
		for _, page := range basePageNames {
			data := reflect.New(reflect.TypeOf(pages[page])).Elem()
			data.Set(reflect.ValueOf(pages[page]))
			data.FieldByName("Flash").Set(reflect.ValueOf(&FlashData{Type: kind, Message: words}))
			var out bytes.Buffer
			if err := templates[page].ExecuteTemplate(&out, "base", data.Interface()); err != nil {
				t.Fatalf("%s: %v", page, err)
			}
			looks(page, out.String())
		}
		naming := NameData{Notice: words}
		naming.NoticeKind, naming.NoticeIcon = ShownAs(kind)
		var out bytes.Buffer
		if err := templates["organization_name.html"].ExecuteTemplate(&out, "organization_name.html", naming); err != nil {
			t.Fatal(err)
		}
		looks("organization_name.html", out.String())
	}
}
