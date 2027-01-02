package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/aafeher/gopura/internal/store/generated"
)

// ErrNoDeputy means that the person does not exist, or cannot decide for others because they have not signed in yet or have left.
var ErrNoDeputy = errors.New("no such deputy")

// Deputy decides in the place of somebody from the first until the last day.
type Deputy struct {
	PersonName
	// Active says whether the deputy is still here. Otherwise they decide nothing.
	Active            bool
	FirstDay, LastDay time.Time
}

// DeputyOf returns the deputy whom somebody has chosen, or nil if there is none or the last day is over.
func (s *Store) DeputyOf(ctx context.Context, personID string, today time.Time) (*Deputy, error) {
	row, err := s.queries.DeputyOf(ctx, generated.DeputyOfParams{PersonID: personID, Today: today})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // Having none is no mistake.
	}
	if err != nil {
		return nil, fmt.Errorf("read a deputy: %w", err)
	}
	return &Deputy{
		PersonName: PersonName{ID: row.DeputyID, DisplayName: row.DisplayName, Username: row.Username}, Active: row.Status == StatusActive,
		FirstDay: row.ValidFrom, LastDay: row.ValidUntil,
	}, nil
}

// SetDeputy gives a person a deputy, in the place of an earlier one. The error is ErrNoDeputy.
func (s *Store) SetDeputy(ctx context.Context, personID, deputyID string, firstDay, lastDay, today, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		// So two changes at the same moment come one after the other, also if one of the two people is leaving. The order is always
		// the same, because two people can choose each other.
		for _, id := range slices.Sorted(slices.Values([]string{personID, deputyID})) {
			person, err := queries.LockPerson(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && person.Status != StatusActive {
				return ErrNoDeputy
			}
			if err != nil {
				return err
			}
		}
		if err := endDeputies(ctx, queries, generated.EndDeputiesParams{PersonID: personID, Now: now}, &personID, today); err != nil {
			return err
		}
		if err := queries.AddDeputy(ctx, generated.AddDeputyParams{
			PersonID: personID, DeputyID: deputyID, ValidFrom: firstDay, ValidUntil: lastDay, Now: now,
		}); err != nil {
			return err
		}
		return addEvent(ctx, queries, event{
			at: now, actorID: &personID, action: "person.deputy_chosen", objectType: "person", objectID: personID,
			after: deputyEntry(deputyID, firstDay, lastDay),
		})
	})
	if err != nil {
		return fmt.Errorf("choose a deputy: %w", err)
	}
	return nil
}

// EndDeputy ends what SetDeputy has begun. Without a deputy nothing happens.
func (s *Store) EndDeputy(ctx context.Context, personID string, today, now time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if _, err := queries.LockPerson(ctx, personID); err != nil {
			return err
		}
		return endDeputies(ctx, queries, generated.EndDeputiesParams{PersonID: personID, Now: now}, &personID, today)
	})
	if err != nil {
		return fmt.Errorf("end a deputy: %w", err)
	}
	return nil
}

// endDeputies ends and logs what has not been over before today. The actor is nil if it is the portal itself.
func endDeputies(ctx context.Context, queries *generated.Queries, which generated.EndDeputiesParams, actorID *string, today time.Time) error {
	ended, err := queries.EndDeputies(ctx, which)
	if err != nil {
		return err
	}
	for _, one := range ended {
		if one.ValidUntil.Before(today) {
			continue // It was over by itself, and nobody has ended it.
		}
		if err := addEvent(ctx, queries, event{
			at: which.Now, actorID: actorID, action: "person.deputy_ended", objectType: "person", objectID: one.PersonID,
			before: deputyEntry(one.DeputyID, one.ValidFrom, one.ValidUntil),
		}); err != nil {
			return err
		}
	}
	return nil
}

func deputyEntry(deputyID string, firstDay, lastDay time.Time) map[string]any {
	return map[string]any{
		"deputy_id": deputyID, "valid_from": firstDay.Format(time.DateOnly), "valid_until": lastDay.Format(time.DateOnly),
	}
}

// addDeputies tells requests who takes the place of whom today.
func addDeputies(ctx context.Context, queries *generated.Queries, today time.Time, requests []AccessRequest) error {
	deputies, err := deputiesOn(ctx, queries, today)
	for i := range requests {
		requests[i].Deputies = deputies
	}
	return err
}

func deputiesOn(ctx context.Context, queries *generated.Queries, today time.Time) (map[string]string, error) {
	rows, err := queries.DeputiesOn(ctx, today)
	if err != nil {
		return nil, fmt.Errorf("list the deputies: %w", err)
	}
	deputies := make(map[string]string, len(rows))
	for _, row := range rows {
		deputies[row.PersonID] = row.DeputyID
	}
	return deputies, nil
}

const mostColleagues = 10

// Colleagues returns the first people who could be a deputy of somebody and whose names contain every word of the search.
func (s *Store) Colleagues(ctx context.Context, personID, search string) ([]PersonName, error) {
	rows, err := s.queries.Colleagues(ctx, generated.ColleaguesParams{PersonID: personID, Words: strings.Fields(search), Most: mostColleagues})
	if err != nil {
		return nil, fmt.Errorf("search colleagues: %w", err)
	}
	people := make([]PersonName, len(rows))
	for i, row := range rows {
		people[i] = PersonName{ID: row.ID, DisplayName: row.DisplayName, Username: row.Username}
	}
	return people, nil
}
