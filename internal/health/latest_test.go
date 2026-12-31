package health

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// hanging is a service that never answers.
type hanging struct{ asked *atomic.Int32 }

func (h hanging) Check(ctx context.Context) error {
	h.asked.Add(1)
	<-ctx.Done()
	return ctx.Err()
}

func TestAllWhoWaitGetTheSameRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked atomic.Int32
		const patience = 10 * time.Second
		latest := NewLatest(Checker{Database: database{}, Engine: hanging{&asked}, Mail: hanging{&asked}, Now: time.Now}, patience, patience)

		// The first one gives up. Those who come later must neither wait for a run of their own, nor get nothing.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		begin := time.Now()
		if _, _, err := latest.Results(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(begin) != time.Second {
			t.Errorf("gave up after %s: %v", time.Since(begin), err)
		}
		var waiting sync.WaitGroup
		for range 20 {
			waiting.Go(func() {
				results, at, err := latest.Results(t.Context())
				if err != nil || len(results) == 0 || !at.Equal(begin) || time.Since(begin) != patience {
					t.Errorf("after %s: %d results from %s, %v", time.Since(begin), len(results), at, err)
				}
			})
		}
		waiting.Wait()
		// The age counts from the end.
		time.Sleep(patience - time.Second)
		if _, at, _ := latest.Results(t.Context()); !at.Equal(begin) || asked.Load() != 2 {
			t.Errorf("a new run after %s, asked %d times", at.Sub(begin), asked.Load())
		}
		time.Sleep(time.Second)
		if _, at, _ := latest.Results(t.Context()); at.Equal(begin) || asked.Load() != 4 {
			t.Errorf("no new run, asked %d times", asked.Load())
		}
	})
}
