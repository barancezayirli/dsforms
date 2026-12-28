package astcheck

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	templateNote   = regexp.MustCompile(`(?s)\{\{-?\s*/\*.*?\*/\s*-?\}\}|<!--.*?-->|<(?:script|style)\b.*?</(?:script|style)>`)
	templateAction = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	quotedInAction = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"|`[^`]*`")
	readAttribute  = regexp.MustCompile(`\b(?:title|aria-label|placeholder|alt|data-confirm[a-z-]*)="([^"]*)"`)
	anyTag         = regexp.MustCompile(`(?s)<[^>]*>`)
	// WithoutWords is a name for the program: a field, a class, an address.
	WithoutWords = regexp.MustCompile(`^[a-z0-9_./#{}%:-]*$`)
)

// InTemplate are the texts of a template: what stands between its tags, what its attributes say,
// and the words that it hands to a part. What only the program reads is none.
func InTemplate(source string) (all []string) {
	source = templateNote.ReplaceAllString(source, "")
	for _, action := range templateAction.FindAllString(source, -1) {
		for _, quoted := range quotedInAction.FindAllString(action, -1) {
			if text, err := strconv.Unquote(quoted); err == nil {
				all = append(all, text)
			}
		}
	}
	source = templateAction.ReplaceAllString(source, "")
	for _, attribute := range readAttribute.FindAllStringSubmatch(source, -1) {
		all = append(all, attribute[1])
	}
	all = append(all, anyTag.Split(source, -1)...)
	return slices.DeleteFunc(all, func(text string) bool { return WithoutWords.MatchString(strings.TrimSpace(text)) })
}
