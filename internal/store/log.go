package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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

// ErrNoLogEntry means that the log has no such entry.
var ErrNoLogEntry = errors.New("there is no such entry in the log")

// LogEntry is an entry of the log with the names that belong to it now.
type LogEntry struct {
	Sequence int64
	At       time.Time
	Action   string
	// Before and After are JSON objects, or nil.
	Before, After []byte
	// Actor is nil if it was the portal itself. The others are nil if the entry is not about such a thing.
	Actor, Person, InPlaceOf  *PersonName
	ApplicationID, RoleID     *string
	ApplicationName, RoleName Texts
	// Position and Hash are the place in the chain. Nil means that the entry is not in it, which must not happen.
	Position *int64
	Hash     []byte
}

// LogSearch says which entries of the log somebody wants to see. The zero value of each part means all.
type LogSearch struct {
	// Text has words that all have to be in the names of the people, the application or the role.
	Text string
	// Kind is the first part of the action.
	Kind string
	// Since is the first moment, Until the first one that is too late.
	Since, Until *time.Time
	// Before is the entry after which the next page begins.
	Before *int64
}

// LogEntries returns a page of the log, newest first.
func (s *Store) LogEntries(ctx context.Context, search LogSearch, most int32) (entries []LogEntry, more bool, err error) {
	entries, err = s.logEntries(ctx, generated.LogEntriesParams{
		Words: append([]string{}, strings.Fields(search.Text)...), Kind: search.Kind, Since: search.Since, Until: search.Until,
		Before: search.Before, Most: most + 1,
	})
	if len(entries) > int(most) {
		entries, more = entries[:most], true
	}
	return entries, more, err
}

// LogEntry returns one entry. The error is ErrNoLogEntry if there is none.
func (s *Store) LogEntry(ctx context.Context, sequence int64) (LogEntry, error) {
	entries, err := s.logEntries(ctx, generated.LogEntriesParams{Words: []string{}, Only: &sequence, Most: 1})
	if err == nil && len(entries) == 0 {
		err = ErrNoLogEntry
	}
	if err != nil {
		return LogEntry{}, err
	}
	return entries[0], nil
}

func (s *Store) logEntries(ctx context.Context, params generated.LogEntriesParams) ([]LogEntry, error) {
	rows, err := s.queries.LogEntries(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("read the log: %w", err)
	}
	entries := make([]LogEntry, len(rows))
	for i, row := range rows {
		entries[i] = LogEntry{
			Sequence: row.Sequence, At: row.At, Action: row.Action, Before: row.Before, After: row.After,
			Actor: personName(row.ActorID, row.ActorName, row.ActorUsername), Person: personName(row.PersonID, row.PersonName, row.PersonUsername),
			InPlaceOf:     personName(row.InPlaceOfID, row.InPlaceOfName, row.InPlaceOfUsername),
			ApplicationID: row.ApplicationID, ApplicationName: row.ApplicationName, RoleID: row.RoleID, RoleName: row.RoleName,
			Position: row.Position, Hash: row.Hash,
		}
	}
	return entries, nil
}

// PeopleNames returns the names of those people among the IDs who exist.
func (s *Store) PeopleNames(ctx context.Context, ids []string) ([]PersonName, error) {
	rows, err := s.queries.PeopleNames(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read names of people: %w", err)
	}
	names := make([]PersonName, len(rows))
	for i, row := range rows {
		names[i] = PersonName(row)
	}
	return names, nil
}
