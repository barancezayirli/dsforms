package support

// InPairs are as few cells of a table as it takes for any two kinds that come together to meet.
// kinds says of a cell which kind it is of on each side, and what else is to be among the few. The
// one with the most that is new comes first.
func InPairs[T any](all []T, kinds func(T) (sides, more []string)) (few []T) {
	brings := make([][]string, len(all))
	for n, one := range all {
		sides, more := kinds(one)
		for i, a := range sides {
			for _, b := range sides[i+1:] {
				more = append(more, a+" / "+b)
			}
		}
		brings[n] = more
	}
	met := map[string]bool{}
	for {
		best, most := 0, 0
		for n := range all {
			fresh := 0
			for _, what := range brings[n] {
				if !met[what] {
					fresh++
				}
			}
			if fresh > most {
				best, most = n, fresh
			}
		}
		if most == 0 {
			return few
		}
		few = append(few, all[best])
		for _, what := range brings[best] {
			met[what] = true
		}
	}
}
