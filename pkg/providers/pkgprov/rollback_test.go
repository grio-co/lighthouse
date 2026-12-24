package pkgprov

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
	"github.com/grio-co/lighthouse/v2/pkg/pkgmgr"
	"github.com/grio-co/lighthouse/v2/pkg/proxmox"
	"github.com/grio-co/lighthouse/v2/pkg/update"
)

const pendingOpenSSL = "Inst openssl [1.0] (1.1 Debian [amd64])\n"

func TestGuestUpdateIsRolledBackOnceOnly(t *testing.T) {
	upgrades, rollbacks, candidate := 0, 0, "1.1"
	node := execx.Func(func(_ context.Context, name string, args ...string) (execx.Result, error) {
		line := name + " " + strings.Join(args, " ")
		switch {
		case strings.HasSuffix(line, "/lxc --output-format json"):
			return execx.Result{Stdout: `[{"vmid":101,"name":"web","status":"running"}]`}, nil
		case strings.Contains(line, "/snapshot"):
			return execx.Result{Stdout: `[{"name":"current"}]`}, nil
		case strings.Contains(line, "command -v apt-get"):
			return execx.Result{Stdout: "apt\n"}, nil
		case strings.Contains(line, "reboot-required"):
			return execx.Result{Stdout: "yes\n"}, nil
		case strings.Contains(line, "apt-get -s"):
			return execx.Result{Stdout: "Inst openssl [1.0] (" + candidate + " Debian [amd64])\n"}, nil
		case strings.Contains(line, "apt-get -y"):
			upgrades++
			return execx.Result{Code: 100, Stderr: "dpkg returned an error"}, nil
		case strings.HasPrefix(line, "pct rollback"):
			rollbacks++
		}
		return execx.Result{}, nil
	})
	client := &proxmox.Client{Run: node, Node: "pve1"}
	guests, err := NewGuests(client, Options{})
	if err != nil {
		t.Fatal(err)
	}
	engine := &update.Engine{Providers: []update.Provider{guests}, Apply: true}

	// A failed upgrade doesn't wait for health before rolling back, but the
	// check after the rollback takes its ten seconds.
	first := engine.Run(context.Background()).Results[0]
	assert.Equal(t, update.RolledBack, first.Outcome, first.Detail)
	assert.Equal(t, 1, upgrades)
	assert.Equal(t, 1, rollbacks)
	assert.NotEqual(t, pkgmgr.Yes, first.Reboot, "the rollback restarted the guest")

	second := engine.Run(context.Background()).Results[0]
	assert.Equal(t, update.Outdated, second.Outcome)
	assert.Contains(t, second.Detail, "rolled back before")
	assert.Equal(t, 1, upgrades, "the same update must not be tried again")

	candidate = "1.2"
	if !testing.Short() {
		engine.Run(context.Background())
		assert.Equal(t, 2, upgrades, "a newer update must be tried")
	}
}

func TestHostReportsDamageWithoutRollingBack(t *testing.T) {
	failed := ""
	var calls []string
	host, err := NewHost(execx.Func(func(_ context.Context, name string, args ...string) (execx.Result, error) {
		line := name + " " + strings.Join(args, " ")
		calls = append(calls, line)
		switch {
		case strings.Contains(line, "command -v apt-get"):
			return execx.Result{Stdout: "apt\n"}, nil
		case strings.Contains(line, "systemctl"):
			return execx.Result{Stdout: failed}, nil
		case strings.Contains(line, "apt-get -s"):
			return execx.Result{Stdout: pendingOpenSSL}, nil
		case strings.Contains(line, "apt-get -y"):
			failed = "pveproxy.service loaded failed failed PVE API Proxy Server\n"
		}
		return execx.Result{}, nil
	}), "pve1", Options{})
	if err != nil {
		t.Fatal(err)
	}
	host.ProbeTimeout, host.settle, host.interval = 20*time.Millisecond, 5*time.Millisecond, time.Millisecond

	res := host.Apply(context.Background(), hostTarget())

	assert.Equal(t, update.Failed, res.Outcome)
	assert.Contains(t, res.Detail, "pveproxy.service")
	assert.Contains(t, res.Detail, "not rolled back")
	assert.NotContains(t, strings.Join(calls, "\n"), "pct ")
}
