package proxmox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
	"github.com/grio-co/lighthouse/v2/pkg/probe"
)

// fakeNode behaves like a Proxmox node with one guest, 101. The state of the
// guest is its version and its failed units, and a snapshot records both.
type fakeNode struct {
	running   bool
	version   string
	failed    []string
	snapshots map[string]fakeNode
	// refuse makes a pct subcommand fail.
	refuse map[string]string
	calls  []string
}

func newFakeNode() *fakeNode {
	return &fakeNode{running: true, version: "old", snapshots: map[string]fakeNode{}, refuse: map[string]string{}}
}

func (n *fakeNode) Run(ctx context.Context, name string, args ...string) (execx.Result, error) {
	// A real runner kills its command when the run is cancelled.
	if err := ctx.Err(); err != nil {
		return execx.Result{}, err
	}
	fail := func(msg string) (execx.Result, error) { return execx.Result{Code: 255, Stderr: msg}, nil }

	if name == "pvesh" {
		names := []string{`{"name":"current"}`}
		for s := range n.snapshots {
			names = append(names, fmt.Sprintf(`{"name":%q}`, s))
		}
		return execx.Result{Stdout: "[" + strings.Join(names, ",") + "]"}, nil
	}
	if name != "pct" || args[1] != "101" {
		return fail("unexpected command " + name + " " + strings.Join(args, " "))
	}
	n.calls = append(n.calls, args[0])
	if msg := n.refuse[args[0]]; msg != "" {
		return fail(msg)
	}

	switch args[0] {
	case "exec":
		if !n.running {
			return fail("container '101' not running!")
		}
		var out string
		for _, u := range n.failed {
			out += u + " loaded failed failed Some service\n"
		}
		return execx.Result{Stdout: out}, nil
	case "snapshot":
		n.snapshots[args[2]] = fakeNode{version: n.version, failed: n.failed}
	case "rollback":
		s, ok := n.snapshots[args[2]]
		if !ok {
			return fail("snapshot does not exist")
		}
		n.version, n.failed, n.running = s.version, s.failed, false
	case "delsnapshot":
		delete(n.snapshots, args[2])
	case "status":
		if n.running {
			return execx.Result{Stdout: "status: running\n"}, nil
		}
		return execx.Result{Stdout: "status: stopped\n"}, nil
	case "start":
		n.running = true
	}
	return execx.Result{}, nil
}

func (n *fakeNode) gate() *Gate {
	return &Gate{
		Client:       &Client{Run: n, Node: "pve1"},
		ProbeTimeout: 30 * time.Millisecond,
		settle:       5 * time.Millisecond,
		interval:     time.Millisecond,
	}
}

func TestGateKeepsGoodUpdate(t *testing.T) {
	n := newFakeNode()
	n.failed = []string{"broken-before.service"}

	note, err := n.gate().Run(context.Background(), 101, "web", func(context.Context) error {
		assert.Len(t, n.snapshots, 1, "the snapshot must exist before the update starts")
		n.version = "new"
		return nil
	})

	require.NoError(t, err)
	assert.Empty(t, note)
	assert.Equal(t, "new", n.version)
	assert.Empty(t, n.snapshots, "the snapshot must be removed")
}

func TestGateRollsBack(t *testing.T) {
	for name, upgrade := range map[string]func(*fakeNode) error{
		"a failed upgrade": func(n *fakeNode) error {
			n.version = "half"
			return errors.New("dpkg was interrupted")
		},
		"a service that stopped working": func(n *fakeNode) error {
			n.version, n.failed = "new", []string{"nginx.service"}
			return nil
		},
		"a guest that stopped": func(n *fakeNode) error {
			n.version, n.running = "new", false
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			n := newFakeNode()
			_, err := n.gate().Run(context.Background(), 101, "web", func(context.Context) error { return upgrade(n) })

			require.ErrorIs(t, err, ErrRolledBack)
			assert.Equal(t, "old", n.version)
			assert.True(t, n.running, "the guest must be started again")
			assert.Empty(t, n.failed)
			assert.Empty(t, n.snapshots)
		})
	}
}

func TestGateRollsBackOnFailedProbe(t *testing.T) {
	// A service that answers until the update, and again after the rollback.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()

	n := newFakeNode()
	g := n.gate()
	g.Probes, err = probe.ParseSet([]string{"web=tcp://" + address, "other=tcp://127.0.0.1:1"})
	require.NoError(t, err)

	_, err = g.Run(context.Background(), 101, "web", func(context.Context) error {
		n.version = "new"
		return listener.Close()
	})

	require.ErrorIs(t, err, ErrRolledBack)
	assert.ErrorContains(t, err, address)
	assert.Equal(t, "old", n.version)
	// Nothing listens after the rollback either, so the snapshot stays.
	assert.ErrorContains(t, err, "still unhealthy")
	assert.Len(t, n.snapshots, 1)
}

func TestGateFinishesRollbackWhenCancelled(t *testing.T) {
	n := newFakeNode()
	ctx, cancel := context.WithCancel(context.Background())

	_, err := n.gate().Run(ctx, 101, "web", func(ctx context.Context) error {
		n.version = "half"
		cancel()
		return ctx.Err()
	})

	require.ErrorIs(t, err, ErrRolledBack)
	assert.Equal(t, "old", n.version)
	assert.True(t, n.running)
	assert.Empty(t, n.snapshots)
}

func TestGateDoesNotStart(t *testing.T) {
	for name, setup := range map[string]func(*fakeNode, *Gate){
		"without a snapshot": func(n *fakeNode, _ *Gate) {
			n.refuse["snapshot"] = "snapshot feature is not available"
		},
		"after an unfinished update": func(n *fakeNode, _ *Gate) {
			n.snapshots["lighthouse-20260101-000000"] = fakeNode{}
		},
		"when the guest doesn't respond": func(n *fakeNode, _ *Gate) { n.running = false },
		"when a probe fails already": func(_ *fakeNode, g *Gate) {
			g.Probes, _ = probe.ParseSet([]string{"ct:101=tcp://127.0.0.1:1"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			n := newFakeNode()
			g := n.gate()
			setup(n, g)
			snapshots := len(n.snapshots)

			_, err := g.Run(context.Background(), 101, "web", func(context.Context) error {
				t.Error("the update must not run")
				return nil
			})

			require.ErrorIs(t, err, ErrNotStarted)
			assert.NotErrorIs(t, err, ErrRolledBack)
			assert.Len(t, n.snapshots, snapshots)
		})
	}
}

func TestGateKeepsSnapshotWhenRollbackFails(t *testing.T) {
	n := newFakeNode()
	n.refuse["rollback"] = "storage is offline"

	_, err := n.gate().Run(context.Background(), 101, "web", func(context.Context) error {
		return errors.New("boom")
	})

	require.ErrorContains(t, err, "ROLLING BACK FAILED")
	assert.NotErrorIs(t, err, ErrRolledBack)
	assert.Len(t, n.snapshots, 1)
}

func TestGateReportsSnapshotItCannotDelete(t *testing.T) {
	n := newFakeNode()
	n.refuse["delsnapshot"] = "storage is busy"

	note, err := n.gate().Run(context.Background(), 101, "web", func(context.Context) error { return nil })

	require.NoError(t, err)
	assert.Contains(t, note, "could not be deleted")
}

func TestGateWithoutSnapshots(t *testing.T) {
	n := newFakeNode()
	g := n.gate()
	g.NoSnapshot = true

	_, err := g.Run(context.Background(), 101, "web", func(context.Context) error {
		n.failed = []string{"nginx.service"}
		return nil
	})

	require.ErrorContains(t, err, "nginx.service")
	assert.NotErrorIs(t, err, ErrRolledBack)
	assert.NotContains(t, n.calls, "snapshot")
	assert.NotContains(t, n.calls, "rollback")
}
