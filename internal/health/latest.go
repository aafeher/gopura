package health

import (
	"context"
	"sync"
	"time"
)

// Latest keeps the results of the checks for a moment, and lets all who ask meanwhile wait for the same run. So nobody can
// make the portal bother the other services all the time.
type Latest struct {
	checker       Checker
	age, patience time.Duration

	mutex sync.Mutex
	last  *run
}

type run struct {
	begin time.Time
	// The rest may be read as soon as this is closed.
	done    chan struct{}
	end     time.Time
	results []Result
}

// NewLatest returns results that are never older than this age, counted from the end of the checks. They end after the
// patience.
func NewLatest(checker Checker, age, patience time.Duration) *Latest {
	return &Latest{checker: checker, age: age, patience: patience}
}

// Results returns the results and when the checks began. Its only error is that of the context.
func (l *Latest) Results(ctx context.Context) ([]Result, time.Time, error) {
	r := l.run(ctx)
	select {
	case <-r.done:
		return r.results, r.begin, nil
	case <-ctx.Done():
		return nil, time.Time{}, ctx.Err()
	}
}

// run returns the last run, or a new one if that is too old.
func (l *Latest) run(ctx context.Context) *run {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if l.last != nil && !l.old(l.last) {
		return l.last
	}
	r := &run{begin: l.checker.Now(), done: make(chan struct{})}
	l.last = r
	// It goes on if the caller gives up: others may wait for it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.patience)
	go func() {
		defer cancel()
		r.results = l.checker.Run(ctx)
		r.end = l.checker.Now()
		close(r.done)
	}()
	return r
}

func (l *Latest) old(r *run) bool {
	select {
	case <-r.done:
		return l.checker.Now().Sub(r.end) >= l.age
	default:
		return false
	}
}
