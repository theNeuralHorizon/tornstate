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
}

// Explore checks every modelled crash state and stops at the first failure.
// A maxStates of zero or less means DefaultMaxStates.
func Explore(d *Disk, maxStates int, check Check) (Result, error) {
	if maxStates <= 0 {
		maxStates = DefaultMaxStates
	}
	var res Result
	for k := 0; k <= len(d.ops); k++ {
		res.Points++
		last := "nothing"
		if k > 0 {
			last = d.ops[k-1].String()
		}
		if err := explorePoint(replay(d.base, d.ops[:k]), k, last, maxStates, &res, check); err != nil {
			return res, err
		}
	}
	return res, nil
}

func explorePoint(h history, k int, last string, limit int, res *Result, check Check) error {
	seen := map[string]bool{}
	fates := make([]fate, len(h.writes))
	for tried := 0; ; tried++ {
		if tried > limit {
			return fmt.Errorf("%w at op %d (%d unsynced writes)", ErrTooManyStates, k, len(h.writes))
		}
		contents := h.contents(fates)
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
				return &Failure{k, last, describe(fates, n, len(h.dirChanges)), files, err}
			}
		}
		if !advance(fates) {
			return nil
		}
	}
}

// fate is what a crash did to one unsynced write.
type fate int

const (
	lost fate = iota
	torn      // only the first half arrived
	kept
)

func advance(fates []fate) bool {
	for i := range fates {
		if fates[i] < kept {
			fates[i]++
			return true
		}
		fates[i] = lost
	}
	return false
}

func (h history) contents(fates []fate) map[int][]byte {
	out := maps.Clone(h.durable)
	for i, w := range h.writes {
		switch fates[i] {
		case torn:
			out[w.inode] = splice(out[w.inode], w.off, w.data[:len(w.data)/2])
		case kept:
			out[w.inode] = splice(out[w.inode], w.off, w.data)
		}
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

func describe(fates []fate, names, total int) string {
	words := make([]string, len(fates))
	for i, f := range fates {
		words[i] = [...]string{"lost", "torn", "kept"}[f]
	}
	return fmt.Sprintf("writes [%s], names %d/%d", strings.Join(words, " "), names, total)
}
