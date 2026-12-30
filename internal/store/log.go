package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/audit"
	"github.com/aafeher/gopura/internal/store/generated"
)

// So many entries of the log are in memory at once.
const linksAtOnce = 2000

// CheckLog follows the chain of the log from its beginning, and returns the end. Each checkpoint on the way has to be about the
// chain too, and checkpoint looks at it. See may look at every end on the way, or be nil. The error is audit.ErrBroken if the log
// was changed.
func (s *Store) CheckLog(ctx context.Context, checkpoint func(audit.Checkpoint) error, see func(audit.End) error) (audit.End, error) {
	var end audit.End
	// Everything as it is at one moment.
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		unlinked, err := queries.LogEntriesWithoutLink(ctx)
		if err != nil {
			return err
		}
		if unlinked > 0 {
			return fmt.Errorf("%w: %d entries are not in the chain", audit.ErrBroken, unlinked)
		}
		checkpoints, err := queries.Checkpoints(ctx, generated.CheckpointsParams{After: 0, Most: linksAtOnce})
		if err != nil {
			return err
		}
		for {
			links, err := queries.LogLinks(ctx, generated.LogLinksParams{After: end.Position, Most: linksAtOnce})
			if err != nil {
				return err
			}
			for _, link := range links {
				if end, err = end.Follow(audit.Link{
					Position: link.Position, PreviousHash: link.PreviousHash, Hash: link.Hash,
					Entry: audit.Entry{
						Sequence: link.Sequence, At: link.At, ActorID: link.ActorID, Action: link.Action, ObjectType: link.ObjectType,
						ObjectID: link.ObjectID, Before: link.Before, After: link.After, CreatedAt: link.CreatedAt,
					},
				}); err != nil {
					return err
				}
				if see != nil {
					if err := see(end); err != nil {
						return err
					}
				}
				if len(checkpoints) == 0 || checkpoints[0].Position != end.Position {
					continue
				}
				signed := audit.Checkpoint{
					End: audit.End{Position: checkpoints[0].Position, Hash: checkpoints[0].Hash},
					At:  checkpoints[0].At, KeyID: checkpoints[0].KeyID, Signature: checkpoints[0].Signature,
				}
				if err := errors.Join(signed.Matches(end), checkpoint(signed)); err != nil {
					return err
				}
				if checkpoints = checkpoints[1:]; len(checkpoints) == 0 {
					if checkpoints, err = queries.Checkpoints(ctx, generated.CheckpointsParams{After: end.Position, Most: linksAtOnce}); err != nil {
						return err
					}
				}
			}
			if len(links) < linksAtOnce {
				break
			}
		}
		if len(checkpoints) > 0 {
			return fmt.Errorf("%w: entries that were signed at position %d are missing", audit.ErrBroken, checkpoints[0].Position)
		}
		return nil
	})
	if err != nil {
		return audit.End{}, fmt.Errorf("check the log: %w", err)
	}
	return end, nil
}

// AddCheckpoint saves a checkpoint.
func (s *Store) AddCheckpoint(ctx context.Context, c audit.Checkpoint) error {
	if err := s.queries.AddCheckpoint(ctx, generated.AddCheckpointParams{
		Position: c.Position, Hash: c.Hash, At: c.At, KeyID: c.KeyID, Signature: c.Signature,
	}); err != nil {
		return fmt.Errorf("save a checkpoint of the log: %w", err)
	}
	return nil
}
