package store

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// SQLite takes 32,766 values for a statement and no more, and a list has no such end: the ids
// that a page sends, the ones an agent names, the forms a token may see. A long one is answered
// as a short one is.

// manyMore is a list with 40,000 ids beside these, none of them there. One of them reads as two
// that are there, where ids are put together without a care.
func manyMore(ids ...string) []string {
	ids = append([]string{`s2","h2`, `s2','h2`, "%", ""}, ids...)
	for i := range 40_000 {
		ids = append(ids, fmt.Sprintf("absent%06d", i))
	}
	return ids
}

// byIDs is every method that takes a list of ids.
var byIDs = map[string]func(w *world, ids []string) (any, error){
	"AddressRules":      func(w *world, ids []string) (any, error) { return w.AddressRules(append([]string{"f1"}, ids...)) },
	"DeleteSubmissions": func(w *world, ids []string) (any, error) { return w.DeleteSubmissions("f1", ids) },
	"DeleteHeld":        func(w *world, ids []string) (any, error) { return w.DeleteHeld(ids, access.AllForms()) },
	"LinksAtWork":       func(w *world, ids []string) (any, error) { return w.Store.LinksAtWork(ids, noon) },
	"TagsOf": func(w *world, ids []string) (any, error) {
		_, err := w.DB().Exec("INSERT INTO tags (submission_id, form_id, key, name, tagged_at) VALUES ('s1', 'f1', 'zz-tag', 'ZZ-tag', '2027-01-02 03:04:05')")
		if err != nil {
			return nil, err
		}
		return w.Store.TagsOf(ids)
	},
	"ReleaseHeld": func(w *world, ids []string) (any, error) {
		out, err := w.ReleaseHeld(ids, roomy())
		in := []string{fmt.Sprint(out.Took)}
		for _, one := range out.In {
			in = append(in, one.ID)
		}
		return in, err
	},
}

// noIDs are the methods that take a list of something else, and why it binds none of it.
var noIDs = map[string]string{
	"CreateAPIToken":    "what a token may, and its forms, are kept as one text",
	"CreateOAuthClient": "the addresses of an app are kept as one text",
	"FormsTellingAny":   "it reads every form, and compares",
}

func TestAListOfIDsHasNoEnd(t *testing.T) { // ORG-AC30, GRD-AC23
	t.Parallel()
	ty := reflect.TypeFor[*Store]()
	for i := range ty.NumMethod() {
		m := ty.Method(i)
		for n := range m.Type.NumIn() {
			if _, tested := byIDs[m.Name]; m.Type.In(n) == reflect.TypeFor[[]string]() && !tested && noIDs[m.Name] == "" {
				t.Errorf("%s takes a list and is not tested with a long one", m.Name)
			}
		}
	}
	for name, does := range byIDs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			few, many := aWorld(t), aWorld(t)
			there := []string{"s0", "s1", "h0", "h1"}
			want, err := does(few, there)
			if err != nil {
				t.Fatal(err)
			}
			got, err := does(many, manyMore(there...))
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("with 40,000 more that are not there it says %v, %v; want %v", got, err, want)
			}
			const left = "SELECT group_concat(id || ':' || is_held, ' ') FROM (SELECT id, is_held FROM submissions ORDER BY id)"
			if got, want := value(t, many.Store, left), value(t, few.Store, left); got != want {
				t.Errorf("then there are %q, want %q", got, want)
			}
		})
	}
}

// TestAsManyFormsAsThereAreMayBeSeen: whatever is read for some forms, and what clears for them.
func TestAsManyFormsAsThereAreMayBeSeen(t *testing.T) { // GRD-AC23, ORG-AC30
	t.Parallel()
	w := aWorld(t) // the reads share it: they change nothing
	many := access.OnlyForms(manyMore("f1"))
	few := reads(access.OnlyForms([]string{"f1"}))
	for name, reads := range reads(many) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			answer, err := few[name](w)
			if err != nil {
				t.Fatal(err)
			}
			answers, err := reads(w)
			if got, want := fmt.Sprintf("%+v", answers), fmt.Sprintf("%+v", answer); err != nil || got != want {
				t.Errorf("for a form and 40,000 that are not there it says %.300s, %v; want %.300s", got, err, want)
			}
		})
	}
	t.Run("what clears", func(t *testing.T) {
		t.Parallel()
		w := aWorld(t)
		if n, err := w.DeleteHeld([]string{"h0"}, many); n != 1 || err != nil {
			t.Errorf("DeleteHeld for as many forms deleted %d, %v; want 1", n, err)
		}
		if n, err := w.ClearHeld(HeldFilter{Forms: many}, 2); n != 2 || err != nil {
			t.Errorf("ClearHeld for as many forms deleted %d, %v; want 2", n, err)
		}
	})
}
