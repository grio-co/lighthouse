package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
	"github.com/grio-co/lighthouse/v2/pkg/probe"
)

// snapshotPrefix marks the snapshots Lighthouse makes. Proxmox wants a letter
// first, and then only letters, digits, - and _.
const snapshotPrefix = "lighthouse-"

// Gate runs an update inside a guest so that it can be undone: it takes a
// snapshot first, checks the guest afterwards, and rolls back if the update
// failed or broke something.
type Gate struct {
	Client *Client
	// NoSnapshot updates without a snapshot. A bad update is then reported,
	// but can't be undone.
	NoSnapshot bool
	// Probes are the checks configured per guest, by name, VMID or ct:VMID.
	Probes probe.Set
	// ProbeTimeout is how long a guest has to become healthy. Zero means
	// probe.DefaultTimeout.
	ProbeTimeout time.Duration
	// Timeout bounds taking, restoring and deleting a snapshot. Zero means
	// execx.DefaultApplyTimeout: on some storage these copy a lot of data.
	Timeout time.Duration

	// settle and interval are shortened in tests.
	settle, interval time.Duration
	now              func() time.Time
}

// ErrNotStarted means that the guest was not touched.
var ErrNotStarted = errors.New("not updated")

// ErrRolledBack means that the update was undone and the guest is back in the
// state it had before.
var ErrRolledBack = errors.New("rolled back")

// Run updates one guest. After a nil error the update is in place and works.
// The note is for the report, and may be set with any outcome.
func (g *Gate) Run(ctx context.Context, vmid int, name string, upgrade func(context.Context) error) (note string, err error) {
	id := strconv.Itoa(vmid)
	health := &probe.Health{
		Runner:   execx.Guest{Base: g.Client.Run, VMID: vmid},
		Probes:   g.Probes.For(name, id, "ct:"+id),
		Timeout:  g.ProbeTimeout,
		Settle:   g.settle,
		Interval: g.interval,
	}
	// A snapshot that is still here belongs to an update that never finished,
	// so the guest may be half updated. Which state is right is not ours to
	// guess, and a new snapshot would bury the only good one.
	existing, err := g.Client.snapshots(ctx, vmid)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotStarted, err)
	}
	for _, s := range existing {
		if strings.HasPrefix(s, snapshotPrefix) {
			return "", fmt.Errorf("%w: snapshot %s was left by an update that did not finish; "+
				"roll back to it or delete it first", ErrNotStarted, s)
		}
	}

	if err := health.Before(ctx); err != nil {
		return "", fmt.Errorf("%w, as it was unhealthy already: %w", ErrNotStarted, err)
	}

	if g.NoSnapshot {
		if err := upgrade(ctx); err != nil {
			return "", fmt.Errorf("%w; there is no snapshot to roll back to", err)
		}
		if err := health.After(ctx); err != nil {
			return "", fmt.Errorf("unhealthy after the update: %w; there is no snapshot to roll back to", err)
		}
		return "", nil
	}

	now := time.Now
	if g.now != nil {
		now = g.now
	}
	snapshot := snapshotPrefix + now().UTC().Format("20060102-150405")
	if err := g.pct(ctx, "snapshot", id, snapshot, "--description", "Before an update by Lighthouse"); err != nil {
		return "", fmt.Errorf("%w, as no snapshot could be taken: %w", ErrNotStarted, err)
	}

	cause := upgrade(ctx)
	if cause == nil {
		if err := health.After(ctx); err != nil {
			cause = fmt.Errorf("unhealthy after the update: %w", err)
		}
	}

	// From here on a cancelled run must still finish: stopping now would leave
	// the guest broken, or the snapshot behind.
	ctx = context.WithoutCancel(ctx)

	if cause != nil {
		if err := g.rollback(ctx, id, snapshot); err != nil {
			return "", fmt.Errorf("%w; ROLLING BACK FAILED, snapshot %s is kept: %w", cause, snapshot, err)
		}
		if err := health.After(ctx); err != nil {
			return "", fmt.Errorf("%w; %w, but still unhealthy: %w; snapshot %s is kept", cause, ErrRolledBack, err, snapshot)
		}
		return g.discard(ctx, id, snapshot), fmt.Errorf("%w; %w", cause, ErrRolledBack)
	}
	return g.discard(ctx, id, snapshot), nil
}

// rollback restores a snapshot and starts the guest again. Proxmox stops a
// running container to roll it back, and leaves it stopped.
func (g *Gate) rollback(ctx context.Context, id, snapshot string) error {
	if err := g.pct(ctx, "rollback", id, snapshot); err != nil {
		return err
	}
	status, err := execx.Output(ctx, g.Client.Run, "pct", "status", id)
	if err == nil && strings.Contains(status, "running") {
		return nil
	}
	return g.pct(ctx, "start", id)
}

// discard deletes a snapshot that is no longer needed.
func (g *Gate) discard(ctx context.Context, id, snapshot string) (note string) {
	if err := g.pct(ctx, "delsnapshot", id, snapshot); err != nil {
		return fmt.Sprintf("snapshot %s could not be deleted, which blocks the next update: %v", snapshot, err)
	}
	return ""
}

func (g *Gate) pct(ctx context.Context, args ...string) error {
	timeout := g.Timeout
	if timeout <= 0 {
		timeout = execx.DefaultApplyTimeout
	}
	_, err := execx.Output(execx.WithTimeout(ctx, timeout), g.Client.Run, "pct", args...)
	return err
}

// snapshots lists the names of a guest's snapshots.
func (c *Client) snapshots(ctx context.Context, vmid int) ([]string, error) {
	out, err := execx.Output(ctx, c.Run, "pvesh", "get",
		fmt.Sprintf("/nodes/%s/lxc/%d/snapshot", c.Node, vmid), "--output-format", "json")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, fmt.Errorf("proxmox: decoding snapshots of %d: %w", vmid, err)
	}
	names := make([]string, 0, len(raw))
	for _, s := range raw {
		names = append(names, s.Name)
	}
	return names, nil
}
