package tornstate

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Recover repairs the disk found after a crash. It must be safe to run again,
// because it can be interrupted by a crash of its own.
type Recover func(d *Disk) error

// ExploreRecovery is Explore for code with a recovery step. For each crash
// state it runs recovery, then crashes that recovery at every point and
// recovers again. The check sees the disk after recovery has finished.
//
// It models one crash during recovery, not an endless series of them.
// maxStates covers both levels together.
func ExploreRecovery(d *Disk, maxStates int, recoverDisk Recover, check Check) (Result, error) {
	if maxStates <= 0 {
		maxStates = DefaultMaxStates
	}
	var nested Result
	outer := 0
	res, err := Explore(d, maxStates, func(files Files, acked []string) error {
		outer++
		first := diskFrom(files)
		if err := recoverDisk(first); err != nil {
			return fmt.Errorf("recovery: %w", err)
		}
		if err := check(cloneFiles(first.files), slices.Clone(acked)); err != nil {
			return err
		}
		left := maxStates - outer - nested.States
		if left <= 0 {
			return fmt.Errorf("%w during recovery (limit %d)", ErrTooManyStates, maxStates)
		}
		in, err := Explore(first, left, func(files Files, _ []string) error {
			second := diskFrom(files)
			if err := recoverDisk(second); err != nil {
				return fmt.Errorf("second recovery: %w", err)
			}
			return check(cloneFiles(second.files), slices.Clone(acked))
		})
		nested.Points += in.Points
		nested.States += in.States
		if err != nil {
			return fmt.Errorf("during recovery, %w", err)
		}
		return nil
	})
	res.Points += nested.Points
	res.States += nested.States
	// Running out of budget is not a bug in the code under test.
	if errors.Is(err, ErrTooManyStates) {
		return res, fmt.Errorf("%w (limit %d, including recovery)", ErrTooManyStates, maxStates)
	}
	return res, err
}

// diskFrom returns a disk on which files are already durable.
func diskFrom(files Files) *Disk {
	return &Disk{base: cloneFiles(files), files: maps.Clone(files)}
}
