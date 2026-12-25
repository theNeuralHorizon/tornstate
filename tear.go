package tornstate

import "fmt"

// tears counts through every combination of what arrived of each write.
type tears struct {
	choices [][]int // for each write, the byte counts that may have landed
	pick    []int   // the current choice for each write
}

// newTears tears every write at every byte if that stays within limit
// combinations. Otherwise it tears each write only at the halfway point and
// reports false.
func newTears(writes []pendingWrite, limit int) (*tears, bool) {
	t := &tears{pick: make([]int, len(writes))}
	total := 1
	for _, w := range writes {
		all := []int{lost}
		for n := range len(w.data) + 1 {
			if total*(len(all)+1) > limit {
				return halfTears(writes), false
			}
			all = append(all, n)
		}
		t.choices = append(t.choices, all)
		total *= len(all)
	}
	return t, true
}

func halfTears(writes []pendingWrite) *tears {
	t := &tears{pick: make([]int, len(writes))}
	for _, w := range writes {
		t.choices = append(t.choices, []int{lost, len(w.data) / 2, len(w.data)})
	}
	return t
}

func (t *tears) landed() []int {
	out := make([]int, len(t.pick))
	for i, p := range t.pick {
		out[i] = t.choices[i][p]
	}
	return out
}

func (t *tears) advance() bool {
	for i := range t.pick {
		if t.pick[i]+1 < len(t.choices[i]) {
			t.pick[i]++
			return true
		}
		t.pick[i] = 0
	}
	return false
}

func describeWrite(w pendingWrite, landed int) string {
	switch landed {
	case lost:
		return "lost"
	case len(w.data):
		return "kept"
	default:
		return fmt.Sprintf("torn after %d of %d bytes", landed, len(w.data))
	}
}
