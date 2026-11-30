package auth

import (
	"sync"
	"time"
)

// Limiter slows guessing: after Max failures for one key (a profile on a
// device, or an email), that key is locked for Lock. A success clears it.
// It's kept in memory: a restart forgets it, which only helps a guesser who
// can also restart the server.
type Limiter struct {
	Max  int
	Lock time.Duration
	Now  func() time.Time // nil: time.Now

	mu   sync.Mutex
	keys map[string]*limit
}

type limit struct {
	fails int
	until time.Time
}

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Locked reports whether key is locked, and until when.
func (l *Limiter) Locked(key string) (bool, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.keys[key]
	if e == nil || !l.now().Before(e.until) {
		return false, time.Time{}
	}
	return true, e.until
}

// Fail records a failure for key and reports whether that locked it.
func (l *Limiter) Fail(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.keys == nil {
		l.keys = map[string]*limit{}
	}
	e := l.keys[key]
	if e == nil {
		e = &limit{}
		l.keys[key] = e
	}
	if !e.until.IsZero() && !l.now().Before(e.until) {
		e.fails, e.until = 0, time.Time{} // the last lock ran out: start again
	}
	e.fails++
	if e.fails >= l.Max {
		e.until = l.now().Add(l.Lock)
		return true
	}
	return false
}

// Clear forgets key's failures.
func (l *Limiter) Clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.keys, key)
}
