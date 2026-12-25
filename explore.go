package tornstate

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// DefaultMaxStates bounds the distinct states checked by Explore.
const DefaultMaxStates = 100_000

// Files is a disk as recovery would find it after a crash.
type Files map[string][]byte

// Check runs recovery on files and returns an error if an invariant is broken.
// acked holds every promise made before the crash, in order.
type Check func(files Files, acked []string) error

// Failure describes one crash state that broke the check.
type Failure struct {
	After int    // operations issued before the crash
	Last  string // the final operation issued
	State string // which pending changes survived
	Files Files
	Err   error
}

func (f *Failure) Error() string {
	return fmt.Sprintf("crash after op %d (%s), kept %s: %v", f.After, f.Last, f.State, f.Err)
}

// Unwrap returns the error from the check.
func (f *Failure) Unwrap() error { return f.Err }

// ErrTooManyStates means the search stopped early, so nothing was proven.
var ErrTooManyStates = errors.New("too many crash states")

// Result counts the work done by Explore.
type Result struct {
	Points int // crash points visited
	States int // states checked

	// HalfTearPoints counts crash points with too many unsynced bytes to tear
	// every write at every byte, so each was torn only at its halfway point.
	HalfTearPoints int
}

// Explore checks every modelled crash state and stops at the first failure.
// A maxStates of zero or less means DefaultMaxStates.
func Explore(d *Disk, maxStates int, check Check) (Result, error) {
	if maxStates <= 0 {
		maxStates = DefaultMaxStates
	}
	var res Result
	share := maxStates / (len(d.ops) + 1) // so byte tears cannot use up the limit early
	for k := 0; k <= len(d.ops); k++ {
		res.Points++
		last := "nothing"
		if k > 0 {
			last = d.ops[k-1].String()
		}
		if err := explorePoint(replay(d.base, d.ops[:k]), k, last, maxStates, share, &res, check); err != nil {
			return res, err
		}
	}
	return res, nil
}

func explorePoint(h history, k int, last string, limit, share int, res *Result, check Check) error {
	seen := map[string]bool{}
	tears, every := newTears(h.writes, share/(len(h.dirChanges)+1))
	if !every {
		res.HalfTearPoints++
	}
	for tried := 0; ; tried++ {
		if tried > limit {
			return fmt.Errorf("%w at op %d (%d unsynced writes)", ErrTooManyStates, k, len(h.writes))
		}
		contents := h.contents(tears.landed())
		for n := 0; n <= len(h.dirChanges); n++ {
			files := materialize(h.dirAfter(n), contents)
			key := fingerprint(files)
			if seen[key] {
				continue
			}
			seen[key] = true
			if res.States++; res.States > limit {
				return fmt.Errorf("%w at op %d (limit %d)", ErrTooManyStates, k, limit)
			}
			if err := check(cloneFiles(files), slices.Clone(h.acked)); err != nil {
				return &Failure{k, last, describe(h.writes, tears.landed(), n, len(h.dirChanges)), files, err}
			}
		}
		if !tears.advance() {
			return nil
		}
	}
}

func (h history) contents(landed []int) map[int][]byte {
	out := maps.Clone(h.durable)
	for i, w := range h.writes {
		out[w.inode] = w.apply(out[w.inode], landed[i])
	}
	return out
}

func materialize(dir map[string]int, contents map[int][]byte) Files {
	files := Files{}
	for name, id := range dir {
		files[name] = contents[id]
	}
	return files
}

func cloneFiles(files Files) Files {
	out := Files{}
	for name, data := range files {
		out[name] = slices.Clone(data)
	}
	return out
}

func fingerprint(files Files) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(&b, "%d:%s%d:%s", len(name), name, len(files[name]), files[name])
	}
	return b.String()
}

func describe(writes []pendingWrite, landed []int, names, total int) string {
	words := make([]string, len(writes))
	for i, w := range writes {
		words[i] = describeWrite(w, landed[i])
	}
	return fmt.Sprintf("writes [%s], names %d/%d", strings.Join(words, ", "), names, total)
}
