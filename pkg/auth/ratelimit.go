package auth

import (
	"sync"
	"time"
)

// RateLimiter keeps a sliding window of recent requests per key.
type RateLimiter struct {
	mu        sync.Mutex
	hits      map[string][]time.Time
	max       int
	win       time.Duration
	nextSweep time.Time
}

func NewRateLimiter(max int, window time.Duration) *RateLimiter {
	return &RateLimiter{hits: map[string][]time.Time{}, max: max, win: window}
}

// Allow returns true if key is under the limit; otherwise false.
func (l *RateLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.win)
	if !now.Before(l.nextSweep) {
		for key, hits := range l.hits {
			if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
				delete(l.hits, key)
			}
		}
		l.nextSweep = now.Add(l.win)
	}
	times := l.hits[key]
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.hits[key] = kept
		return false
	}
	kept = append(kept, now)
	l.hits[key] = kept
	return true
}
