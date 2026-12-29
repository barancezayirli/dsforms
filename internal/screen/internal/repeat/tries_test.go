package repeat

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// What the store did with a try. One that it refused, since nothing could be stored, is never told of.
const (
	stored  = "stored"
	again   = "again"
	refused = "refused"
)

// orders calls do with every order in which tries of one filled-in form can begin and be told what became
// of them. The store keeps one at most, and says again only of one that is told after the kept one began.
func orders(tries int, do func(became []string, order []int)) {
	became := make([]string, tries)
	var order []int // each try is there twice: as it begins, and as it is told
	var goesOn func(kept int)
	goesOn = func(kept int) {
		if len(order) == 2*tries {
			do(became, order)
			return
		}
		for one := range tries {
			switch n := count(order, one); {
			case n == 2, n == 0 && one > 0 && count(order, one-1) == 0: // they begin in the order of their numbers
				continue
			case n == 1 && became[one] == again && count(order, kept) == 0:
				continue
			}
			order = append(order, one)
			goesOn(kept)
			order = order[:len(order)-1]
		}
	}
	var each func(n, kept int)
	each = func(n, kept int) {
		if n == tries {
			if kept >= 0 || !slices.Contains(became, again) {
				goesOn(kept)
			}
			return
		}
		for _, what := range []string{stored, again, refused} {
			if what == stored && kept >= 0 {
				continue
			}
			became[n] = what
			if what == stored {
				each(n+1, n)
			} else {
				each(n+1, kept)
			}
		}
	}
	each(0, -1)
}

func count(order []int, one int) (n int) {
	for _, is := range order {
		if is == one {
			n++
		}
	}
	return n
}

// counted is how many messages of a pair the check has counted, from 0 to 2, by how many more it lets in.
func counted(tr *Tracker) int {
	for n := range 2 {
		if tr.Seen("form-a", "1.1.1.1") {
			return 2 - n
		}
	}
	return 0
}

func TestAStoredMessageIsCountedOnceInWhateverOrderItsTriesEnd(t *testing.T) { // ACT-AC30, E50, J1
	t.Parallel()
	for _, before := range []int{0, 1} { // messages of the same sender, each stored
		for _, tries := range []int{2, 3} {
			t.Run(fmt.Sprintf("%d tries after %d messages", tries, before), func(t *testing.T) {
				t.Parallel()
				all := 0
				var wrong []string
				orders(tries, func(became []string, order []int) {
					all++
					tr := NewTracker(100)
					for range before {
						tr.Seen("form-a", "1.1.1.1")
					}
					type answer struct{ repeated, counted bool }
					said := map[int]answer{}
					var steps []string
					told, late, bad := false, false, ""
					for _, one := range order {
						is, begun := said[one]
						if !begun {
							is.repeated, is.counted = tr.SeenTry("form-a", "1.1.1.1", "try")
							said[one] = is
							steps = append(steps, fmt.Sprintf("%d begins", one+1))
							late = late || told && became[one] == refused
							if became[one] == stored && is.repeated {
								bad = ", and is taken for a repeat"
							}
							continue
						}
						steps = append(steps, fmt.Sprintf("%d is %s", one+1, became[one]))
						if became[one] != refused {
							tr.Taken("form-a", "1.1.1.1", "try", became[one] == again, is.repeated, is.counted)
						}
						told = told || became[one] == stored
					}
					// Of one that is refused after the message is there nobody tells, so it may still count.
					least, most := before+1, before+1
					if late {
						most++
					}
					if !slices.Contains(became, stored) {
						least, most = before, before+1
					}
					if n := counted(tr); n < least || n > most || bad != "" {
						wrong = append(wrong, fmt.Sprintf("%s: counted %d times, want %d%s", strings.Join(steps, ", "), n-before, least-before, bad))
					}
				})
				if all < 10 {
					t.Fatalf("only %d orders: this tests nothing", all)
				}
				if len(wrong) > 0 {
					t.Errorf("ACT-AC30 J1 %d of %d orders are wrong, first\n%s", len(wrong), all, strings.Join(wrong[:min(4, len(wrong))], "\n"))
				}
			})
		}
	}
}

// keeps is how many things are in the lists and maps of a value, and in those within them.
func keeps(v reflect.Value) (n int) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			n = keeps(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			n += keeps(v.Field(i))
		}
	case reflect.Slice:
		n = v.Len()
		for i := range v.Len() {
			n += keeps(v.Index(i))
		}
	case reflect.Map:
		n = v.Len()
		for each := v.MapRange(); each.Next(); {
			n += keeps(each.Value())
		}
	}
	return n
}

// TestManyTriesOfOneSenderAreNotKept: of each form and address two at most, whatever becomes of them.
func TestManyTriesOfOneSenderAreNotKept(t *testing.T) { // ACT-AC30, J2
	t.Parallel()
	for _, became := range []string{refused, stored, again} {
		t.Run("each is "+became, func(t *testing.T) {
			t.Parallel()
			tr := NewTracker(100)
			sends := func(from, to int) int {
				for n := from; n < to; n++ {
					try := fmt.Sprint("try ", n)
					repeated, counted := tr.SeenTry("form-a", "1.1.1.1", try)
					if became != refused {
						tr.Taken("form-a", "1.1.1.1", try, became == again, repeated, counted)
					}
				}
				return keeps(reflect.ValueOf(tr))
			}
			few := sends(0, 10)
			if few == 0 {
				t.Fatal("nothing is kept of ten: this tests nothing")
			}
			if many := sends(10, 10_000); many > few {
				t.Errorf("ACT-AC30 J2 after 10,000 tries of one sender %d things are kept, want no more than the %d after ten", many, few)
			}
		})
	}
}
