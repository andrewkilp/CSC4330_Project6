package repository

import (
	"context"
	"time"
)

// ExpireEnded erases at most limit (1..100) terminal calls (ended, failed or
// cancelled) whose last change was before cutoff, oldest first, and reports how
// many it erased (#38). Erasure is the same cascade as DeleteCall: the goal
// snapshots, transcript turns, responses, instructions, events and idempotency
// records go with the call. Drafts and live calls are never touched.
//
// The caller supplies cutoff from its own clock, so retention can be tested with a
// fake one. Rows another transaction holds (such as a concurrent DeleteCall) are
// skipped and picked up by a later sweep.
func (r *Repository) ExpireEnded(ctx context.Context, cutoff time.Time, limit int) (int, error) {
	if cutoff.IsZero() || limit < 1 || limit > 100 {
		return 0, ErrInvalid
	}
	cmd, err := r.pool.Exec(ctx, `DELETE FROM calls WHERE status IN ('ended','failed','cancelled') AND updated_at < $1 AND id IN (
		SELECT id FROM calls WHERE status IN ('ended','failed','cancelled') AND updated_at < $1
		ORDER BY updated_at, id LIMIT $2 FOR UPDATE SKIP LOCKED)`, cutoff, limit)
	if err != nil {
		return 0, safe(err)
	}
	return int(cmd.RowsAffected()), nil
}
