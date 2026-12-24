package pkgprov

import (
	"context"
	"strings"
	"time"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
	"github.com/grio-co/lighthouse/v2/pkg/pkgmgr"
	"github.com/grio-co/lighthouse/v2/pkg/probe"
	"github.com/grio-co/lighthouse/v2/pkg/update"
)

// Host keeps the machine itself current -- in practice the Proxmox node.
//
// This provider is deliberately the most conservative one in the tree, because
// the blast radius is the entire fleet. A hypervisor running 46 guests is not
// a cattle host: an upgrade that goes wrong takes everything with it, and a
// reboot takes everything down whether it goes wrong or not.
//
// So: it applies package upgrades when asked, and it never reboots. A pending
// reboot is reported loudly and left for a human to schedule. Proxmox's own
// kernel packages are called out by name, because installing one changes
// nothing at all until the node is restarted, and an operator reading
// "upgraded, up to date" would reasonably believe otherwise.
type Host struct {
	core
	runner execx.Runner
	// Node is the PVE node name when this host is one, for the report.
	Node string
	// Label overrides the target name. Empty derives one from the runner.
	Label string
	// Probes are checks to run after an upgrade, by host name.
	Probes probe.Set
	// ProbeTimeout is how long the host has to become healthy afterwards.
	ProbeTimeout time.Duration

	// settle and interval are shortened in tests.
	settle, interval time.Duration
}

// NewHost builds the host package provider. The runner decides which machine
// "the host" is: execx.Local for the machine Lighthouse runs on, execx.SSH for
// a Proxmox node it is merely pointed at.
func NewHost(runner execx.Runner, node string, opts Options) (*Host, error) {
	forced, err := opts.backend()
	if err != nil {
		return nil, err
	}
	h := &Host{runner: runner, Node: node}
	h.core = core{opts: opts, forced: forced, runnerA: func(update.Target) execx.Runner {
		return h.runner
	}}
	return h, nil
}

func (h *Host) Name() string { return "host-packages" }

func (h *Host) Describe() string {
	return "Distribution packages on the host itself (Proxmox node). Never reboots."
}

// Serial is true because dpkg and rpm take a machine-wide lock. Two concurrent
// upgrades of one host do not go faster; the second waits on the lock or dies.
func (h *Host) Serial() bool { return true }

// Discover returns the single host target.
func (h *Host) Discover(_ context.Context) ([]update.Target, error) {
	name := h.Label
	if name == "" {
		name = h.Node
	}
	if name == "" {
		name = execx.Where(h.runner)
	}
	return []update.Target{{
		ID:       "host:" + name,
		Name:     name,
		Runtime:  "host",
		Location: execx.Where(h.runner),
		Labels:   map[string]string{"node": h.Node},
	}}, nil
}

func (h *Host) Check(ctx context.Context, t update.Target) update.Result {
	return h.annotate(h.core.check(ctx, t))
}

// Apply upgrades the host and checks it afterwards. Nothing is undone when that
// check fails: a host has no snapshot to return to, and downgrading packages
// unattended can break it further. It is reported, and left to a human.
func (h *Host) Apply(ctx context.Context, t update.Target) update.Result {
	health := &probe.Health{
		Runner:   h.runner,
		Probes:   h.Probes.For(t.Name, t.ID),
		Timeout:  h.ProbeTimeout,
		Settle:   h.settle,
		Interval: h.interval,
	}
	if err := health.Before(ctx); err != nil {
		return update.Result{Target: t, Outcome: update.Failed, Err: err,
			Detail: "not updated, as it was unhealthy already: " + err.Error()}
	}
	res := h.core.apply(ctx, t)
	if res.Outcome != update.Updated {
		return h.annotate(res)
	}
	if err := health.After(ctx); err != nil {
		res.Outcome, res.Err = update.Failed, err
		res.Detail += "; UNHEALTHY after the update, and hosts are not rolled back: " + err.Error()
	}
	return h.annotate(res)
}

// annotate adds the hypervisor-specific warnings that make the difference
// between a report an operator can act on and one that quietly misleads.
func (h *Host) annotate(r update.Result) update.Result {
	if kernels := kernelPackages(r.Packages); len(kernels) > 0 {
		r.Detail += "; includes kernel (" + strings.Join(kernels, ", ") +
			") -- no effect until the node is rebooted"
		// A kernel upgrade always implies a reboot, whether or not the distro
		// wrote its marker file yet. Leaving this Unknown would let a run that
		// just installed a new kernel report nothing about restarting.
		if r.Outcome != update.Outdated && r.Reboot == pkgmgr.Unknown {
			r.Reboot = pkgmgr.Yes
		}
	}
	if r.Reboot == pkgmgr.Yes {
		r.Detail += "; REBOOT REQUIRED -- not performed, schedule it " +
			"(guests must be migrated or stopped first)"
	}
	return r
}

// kernelPackages picks kernel packages out of a pending set. The Proxmox
// names are what matter here: pve-kernel-* on older releases, proxmox-kernel-*
// since 8.x, plus the stock Debian names for a non-PVE host.
func kernelPackages(pkgs []string) []string {
	var out []string
	for _, p := range pkgs {
		lower := strings.ToLower(p)
		switch {
		case strings.HasPrefix(lower, "proxmox-kernel-"),
			strings.HasPrefix(lower, "pve-kernel-"),
			strings.HasPrefix(lower, "linux-image-"),
			lower == "linux" || lower == "kernel" || lower == "kernel-core":
			out = append(out, p)
		}
	}
	return out
}
