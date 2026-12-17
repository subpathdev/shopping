package shopping

import (
	"context"
	"time"
)

// ArchiveRetention is how long cleared items are kept after clear_bought, as a
// buffer against a mistaken clear (ADR-0029). Then they are deleted for good.
const ArchiveRetention = 30 * 24 * time.Hour

// Archive is the storage of cleared items, defined by Retention.
type Archive interface {
	// DeleteArchivedBefore deletes the archived items, of every household,
	// that were archived before t, and returns how many.
	DeleteArchivedBefore(ctx context.Context, t time.Time) (int, error)
}

// Retention deletes archived items that are older than ArchiveRetention. Open
// and bought items are never touched.
type Retention interface {
	// Purge deletes what is due and returns how many items it deleted.
	Purge(ctx context.Context) (int, error)
}

type retention struct {
	archive Archive
	clock   Clock
}

// NewRetention returns the retention job on archive.
func NewRetention(archive Archive, clock Clock) Retention {
	return &retention{archive: archive, clock: clock}
}

func (r *retention) Purge(ctx context.Context) (int, error) {
	return r.archive.DeleteArchivedBefore(ctx, stamp(r.clock.Now()).Add(-ArchiveRetention))
}
