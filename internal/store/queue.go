package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Queue says how the jobs get on.
type Queue struct {
	// Open is the number of jobs that are not done yet.
	Open int64
	// Failing is how many of them have failed five times or more, for more than ten minutes.
	Failing int64
	// GivenUp is how many will not be tried again. The queue forgets them after a week.
	GivenUp int64
	// LogCheck is nil if there has been none for a day.
	LogCheck *LogCheck
}

// LogCheck is the last check of the whole log.
type LogCheck struct {
	At time.Time
	// Broken says that the log was changed.
	Broken bool
}

// Queue returns how the jobs get on.
func (s *Store) Queue(ctx context.Context) (Queue, error) {
	jobs, err := s.queries.OpenJobs(ctx)
	if err != nil {
		return Queue{}, fmt.Errorf("count the jobs: %w", err)
	}
	queue := Queue{Open: jobs.Open, Failing: jobs.Failing, GivenUp: jobs.GivenUp}
	last, err := s.queries.LastLogCheck(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return Queue{}, fmt.Errorf("read the last check of the log: %w", err)
	default:
		queue.LogCheck = &LogCheck{At: last.At, Broken: last.Broken}
	}
	return queue, nil
}
