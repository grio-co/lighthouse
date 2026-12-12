package probe

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
)

// DefaultTimeout is how long a target has to become healthy after an update.
const DefaultTimeout = time.Minute

const (
	defaultSettle   = 10 * time.Second
	defaultInterval = 2 * time.Second
)

// failedUnitsScript prints the failed systemd units, and nothing on a system
// without systemd. That it runs at all shows that the system still responds.
const failedUnitsScript = "if command -v systemctl >/dev/null 2>&1; then " +
	"systemctl list-units --state=failed --plain --no-legend --no-pager 2>/dev/null; fi; true"

// Health judges a whole system, such as a guest or a host, by comparing it to
// how it was before the update.
type Health struct {
	// Runner reaches inside the system.
	Runner execx.Runner
	// Probes must all pass.
	Probes []*Probe
	// Timeout is how long the system has to become healthy. Zero means
	// DefaultTimeout.
	Timeout time.Duration
	// Settle is how long it must then stay healthy, which catches a service
	// that starts and crashes. Zero means ten seconds.
	Settle time.Duration
	// Interval is the pause between checks. Zero means two seconds.
	Interval time.Duration

	failedBefore map[string]bool
}

// Before records the state before an update. It fails if the system doesn't
// respond or a probe fails already: an update can't be judged then, and would
// be blamed for a problem that was there before.
func (h *Health) Before(ctx context.Context) error {
	units, err := h.failedUnits(ctx)
	if err != nil {
		return err
	}
	h.failedBefore = map[string]bool{}
	for _, u := range units {
		h.failedBefore[u] = true
	}
	return h.probe(ctx)
}

// After waits for the system to be healthy and stay so. The error says what is
// wrong with it.
func (h *Health) After(ctx context.Context) error {
	timeout, settle, interval := h.Timeout, h.Settle, h.Interval
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if settle <= 0 {
		settle = defaultSettle
	}
	if interval <= 0 {
		interval = defaultInterval
	}

	deadline := time.Now().Add(timeout)
	var healthySince time.Time
	for {
		err := h.check(ctx)
		now := time.Now()
		switch {
		case err != nil && now.After(deadline):
			return err
		case err != nil:
			healthySince = time.Time{}
		case healthySince.IsZero():
			healthySince = now
		case now.Sub(healthySince) >= settle:
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (h *Health) check(ctx context.Context) error {
	units, err := h.failedUnits(ctx)
	if err != nil {
		return err
	}
	var broken []string
	for _, u := range units {
		if !h.failedBefore[u] {
			broken = append(broken, u)
		}
	}
	if len(broken) > 0 {
		sort.Strings(broken)
		return fmt.Errorf("failed since the update: %s", strings.Join(broken, ", "))
	}
	return h.probe(ctx)
}

func (h *Health) probe(ctx context.Context) error {
	for _, p := range h.Probes {
		if err := p.Once(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (h *Health) failedUnits(ctx context.Context) ([]string, error) {
	out, err := execx.Output(ctx, h.Runner, "sh", "-c", failedUnitsScript)
	if err != nil {
		return nil, fmt.Errorf("not responding: %w", err)
	}
	var units []string
	for _, line := range strings.Split(out, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 {
			units = append(units, fields[0])
		}
	}
	return units, nil
}
