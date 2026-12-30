package takeout_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// TestTheFileKeepsAColumnForThePersonsAddress: where strangers have sent more names than a sheet has
// columns, the field of the kind Email that is their address has one, as a field called "email" has (T50 of
// phase 5). A field of another kind stands with the rest.
func TestTheFileKeepsAColumnForThePersonsAddress(t *testing.T) { // TAG-AC17, PAY-AC34, E20
	t.Parallel()
	o := newOffice(t)
	made := map[string]string{}
	for n := range 210 {
		made[fmt.Sprintf("a%03d", n)] = "x"
	}
	for form, kind := range map[string]fields.Kind{"kind": fields.Email, "text": fields.Text} {
		o.form(o.own, form, "Form "+form)
		for _, id := range []string{"1", "2"} {
			o.accepts(o.own, form, form+id, time.Hour, made)
			o.holds(o.own, form, form+"h"+id, time.Hour, made, store.NoLimit())
		}
		ada := map[string]string{"Work email": "ada@work.example"}
		o.accepts(o.own, form, form+"-ada", time.Minute, ada)
		o.holds(o.own, form, form+"-held", time.Minute, ada, store.NoLimit())
		o.must(o.own.SaveFields(form, fields.Rules{List: []fields.Field{{Name: "Work email", Kind: kind}}}, "_honeypot"))
	}
	f := o.takes()
	for id, in := range map[string]sheet{"kind-ada": f.messages("kind"), "kind-held": f.held("kind")} {
		if got := in.field(in.row("id", id), "Work email"); got != "ada@work.example" {
			t.Errorf("TAG-AC17 %s has %q in the column of the address", in.name, got)
		}
	}
	other := f.messages("text")
	if got := other.header[len(other.header)-1]; got != "Other fields" {
		t.Errorf("a sheet of more names than columns ends in %q, so this shows nothing", got)
	}
}
