package app

import (
	"errors"
	"fmt"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

// ErrNotRestorable: Restore refuses a generation that is not one of the
// destination's backups, or a destination install did not place.
var ErrNotRestorable = errors.New("not restorable")

// Restore writes one backup generation of dest (a name Backups returns)
// back over dest through core, which takes the machine lock, backs up
// the current file when it differs, and leaves the install state alone:
// dest then reads DRIFTED until the next install, or an adopt makes it
// source. It reports whether dest changed. It holds the repo lock
// shared, as install does, and recomputes status (staged edits
// survive).
func (s *Session) Restore(dest, generation string) (bool, error) {
	var changed bool
	err := s.withLock(flock.AcquireShared, func() error {
		if _, _, err := s.managed(dest); err != nil {
			return err
		}
		var err error
		changed, err = core.Restore(s.repo, s.home, dest, generation)
		switch {
		case errors.Is(err, core.ErrNotPlaced), errors.Is(err, core.ErrNoGeneration):
			return fmt.Errorf("%w: %w", err, ErrNotRestorable)
		case err != nil:
			return err
		}
		return s.recompute()
	})
	return changed, err
}
