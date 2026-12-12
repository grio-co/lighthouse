package execx

import (
	"context"
	"time"
)

// DefaultApplyTimeout bounds a single install or upgrade command.
//
// It is fifteen times DefaultTimeout, and the asymmetry is the point. Checking
// is a handful of quick queries; applying downloads and unpacks the entire
// pending set, and on a neglected guest that is hundreds of packages. A
// 47-package Debian guest took six minutes end to end, so the two-minute bound
// that is generous for a check is not merely tight for an apply -- it is
// shorter than the normal case.
//
// Getting this wrong is worse than a slow run. Killing apt partway through
// leaves dpkg half-configured, which is a state a human has to go fix, and it
// happens at the exact moment the tool is doing the most damage-prone work. So
// the apply bound is set well past any plausible legitimate duration; it exists
// to catch a genuinely wedged command, not to pace a slow one.
const DefaultApplyTimeout = 30 * time.Minute

type timeoutKey struct{}

// WithTimeout returns a context that overrides the per-command timeout of any
// Runner used under it.
//
// The override travels on the context rather than on the Runner because the
// runners compose: a command inside an LXC guest on a remote node is
// Guest{Base: SSH{}}, and the timeout has to reach the Local at the bottom
// without Guest or SSH having to know it exists, or having to be rebuilt to
// change it.
//
// Note that this genuinely overrides rather than shortens. context.WithTimeout
// alone would not do: it keeps the earlier of the two deadlines, so a Runner
// built with a two-minute bound would clamp a caller asking for thirty minutes
// straight back down to two, which is the bug this fixes.
func WithTimeout(ctx context.Context, d time.Duration) context.Context {
	if d <= 0 {
		return ctx
	}
	return context.WithValue(ctx, timeoutKey{}, d)
}

// TimeoutFrom reports an override carried by the context, if any.
func TimeoutFrom(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(timeoutKey{}).(time.Duration)
	return d, ok && d > 0
}

// timeoutFor resolves the bound for one command: an explicit context override
// first, then the Runner's own setting, then the package default.
func timeoutFor(ctx context.Context, runnerTimeout time.Duration) time.Duration {
	if d, ok := TimeoutFrom(ctx); ok {
		return d
	}
	if runnerTimeout > 0 {
		return runnerTimeout
	}
	return DefaultTimeout
}
