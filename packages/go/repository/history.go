package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// HistoryCursor is the keyset position after the last call of a page: calls are listed
// newest first by (created_at, id), so a page never repeats or skips a call even while
// new calls are created.
type HistoryCursor struct {
	CreatedAt time.Time
	ID        string
}

// ListCalls returns at most limit of owner's calls, newest first, starting after the
// cursor (nil for the first page). It reads one repeatable-read checkpoint and never
// returns another owner's call. more reports whether a further page exists.
func (r *Repository) ListCalls(ctx context.Context, owner string, after *HistoryCursor, limit int) (calls []Call, more bool, err error) {
	if !uuidPattern.MatchString(owner) || limit < 1 || limit > 100 || (after != nil && (!uuidPattern.MatchString(after.ID) || after.CreatedAt.IsZero())) {
		return nil, false, ErrInvalid
	}
	db, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, false, safe(err)
	}
	defer rollback(db)
	var rows pgx.Rows
	if after == nil {
		rows, err = db.Query(ctx, `SELECT id::text FROM calls WHERE owner_id=$1 ORDER BY created_at DESC, id DESC LIMIT $2`, owner, limit+1)
	} else {
		rows, err = db.Query(ctx, `SELECT id::text FROM calls WHERE owner_id=$1 AND (created_at, id) < ($2::timestamptz, $3::uuid) ORDER BY created_at DESC, id DESC LIMIT $4`, owner, after.CreatedAt, after.ID, limit+1)
	}
	if err != nil {
		return nil, false, safe(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, false, safe(err)
	}
	if len(ids) > limit {
		ids, more = ids[:limit], true
	}
	calls = make([]Call, 0, len(ids))
	for _, id := range ids {
		t := &Tx{ctx: ctx, db: db, owner: owner, id: id, active: true}
		c, err := t.loadCall()
		t.active = false
		if err != nil {
			return nil, false, err
		}
		calls = append(calls, c)
	}
	return calls, more, safe(db.Commit(ctx))
}
