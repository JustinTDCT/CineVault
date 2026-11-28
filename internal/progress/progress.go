// Package progress carries a long job's progress through a context, so the
// scanner and matchers can say how far they've got without knowing who's
// watching.
package progress

import "context"

// Func receives progress: what's happening ("Matching on MusicBrainz"), and
// how many of how many are done. Total 0 means not known yet.
type Func func(step string, done, total int)

type key struct{}

// With returns a context whose Report calls f.
func With(ctx context.Context, f Func) context.Context {
	return context.WithValue(ctx, key{}, f)
}

// Report passes progress to the context's Func, if it has one.
func Report(ctx context.Context, step string, done, total int) {
	if f, ok := ctx.Value(key{}).(Func); ok && f != nil {
		f(step, done, total)
	}
}
