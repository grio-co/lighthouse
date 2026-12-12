package probe

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
)

// systemWith returns a system whose failed units are given by a function.
func systemWith(units func() string) execx.Runner {
	return execx.Func(func(context.Context, string, ...string) (execx.Result, error) {
		return execx.Result{Stdout: units()}, nil
	})
}

func TestHealthWaitsForRecovery(t *testing.T) {
	failures := 5
	h := &Health{Timeout: time.Second, Settle: 5 * time.Millisecond, Interval: time.Millisecond}
	h.Runner = systemWith(func() string { return "" })
	require.NoError(t, h.Before(context.Background()))

	h.Runner = systemWith(func() string {
		if failures > 0 {
			failures--
			return "app.service loaded failed failed App\n"
		}
		return ""
	})
	assert.NoError(t, h.After(context.Background()))
	assert.Zero(t, failures)
}

func TestHealthCatchesLateCrash(t *testing.T) {
	// Healthy at first, and down for good after a few checks.
	checks := 0
	h := &Health{Timeout: 50 * time.Millisecond, Settle: 30 * time.Millisecond, Interval: time.Millisecond}
	h.Runner = systemWith(func() string {
		if checks++; checks > 5 {
			return "app.service loaded failed failed App\n"
		}
		return ""
	})
	require.NoError(t, h.Before(context.Background()))
	assert.ErrorContains(t, h.After(context.Background()), "app.service")
}
