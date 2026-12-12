package cmd

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/internal/flags"
	"github.com/grio-co/lighthouse/v2/pkg/notifications"
	"github.com/grio-co/lighthouse/v2/pkg/pkgmgr"
	"github.com/grio-co/lighthouse/v2/pkg/update"
)

// runAsAgent parses arguments the way the program does, and calls f with the
// agent command in place of running it.
func runAsAgent(t *testing.T, f func(cmd *cobra.Command), args ...string) {
	t.Helper()
	// EnvConfig sets these; have the test put them back.
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("DOCKER_API_VERSION", "")

	root := NewRootCommand()
	flags.SetDefaults()
	flags.RegisterDockerFlags(root)
	flags.RegisterSystemFlags(root)
	flags.RegisterNotificationFlags(root)
	agent := NewAgentCommand()
	agent.RunE = func(cmd *cobra.Command, _ []string) error {
		require.NoError(t, prepareSubcommand(cmd))
		f(cmd)
		return nil
	}
	root.AddCommand(agent)
	root.SetArgs(append([]string{"agent"}, args...))
	require.NoError(t, root.Execute())
}

func TestAgentHonoursDockerFlags(t *testing.T) {
	runAsAgent(t, func(cmd *cobra.Command) {
		p := newDockerProvider(cmd, nil).Params
		assert.True(t, p.MonitorOnly)
		assert.True(t, p.LabelPrecedence)
		assert.True(t, p.HealthGated)
		assert.Equal(t, 90*time.Second, p.HealthTimeout)
		assert.Equal(t, 45*time.Second, p.Timeout, "the stop timeout, not the agent's command timeout")
		assert.Equal(t, "tcp://10.0.0.1:2376", dockerHost())
	}, "--monitor-only", "--label-take-precedence", "--health-gated", "--health-timeout=90s",
		"--stop-timeout=45s", "--timeout=5m", "--host=tcp://10.0.0.1:2376")
}

func TestAgentHonoursMonitorOnlyFromEnvironment(t *testing.T) {
	t.Setenv("WATCHTOWER_MONITOR_ONLY", "true")
	runAsAgent(t, func(cmd *cobra.Command) {
		assert.True(t, newDockerProvider(cmd, nil).Params.MonitorOnly)
	}, "--host=tcp://10.0.0.1:2376") // Windows has no unix:// sockets, the default
}

func target(name string, outcome update.Outcome, detail string) update.Result {
	return update.Result{Target: update.Target{ID: name}, Outcome: outcome, Detail: detail}
}

func TestAgentNotifications(t *testing.T) {
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, string(body))
	}))
	defer server.Close()
	url := "generic+" + server.URL

	available := update.Report{Results: []update.Result{
		target("ct:1", update.Outdated, "apt: 2 pending"), target("ct:2", update.UpToDate, "")}}
	quiet := update.Report{Results: []update.Result{target("ct:2", update.UpToDate, "")}}
	broken := update.Report{
		Results: []update.Result{target("ct:3", update.Failed, "dpkg\nfailed")},
		Errors:  []error{errors.New("node unreachable")},
	}
	reboot := update.Report{Results: []update.Result{target("host:pve1", update.Updated, "upgraded")}}
	reboot.Results[0].Reboot = pkgmgr.Yes

	runAsAgent(t, func(cmd *cobra.Command) {
		n := newAgentNotifier(notifications.NewNotifier(cmd))
		n.Notify(quiet)
		n.Notify(available)
		n.Notify(available) // nothing new
		n.Notify(broken)
		n.Notify(broken) // still broken, which is worth repeating
		n.Notify(reboot)
		n.Close()
	}, "--notification-url", url)

	require.Len(t, sent, 4, strings.Join(sent, "\n---\n"))
	assert.Contains(t, sent[0], "ct:1: outdated: apt: 2 pending")
	assert.NotContains(t, sent[0], "ct:2")
	assert.Contains(t, sent[1], "ct:3: failed: dpkg failed")
	assert.Contains(t, sent[1], "node unreachable")
	assert.Contains(t, sent[3], "host:pve1: updated")
	assert.Contains(t, sent[3], "reboot required")
}

func TestAgentNotificationLevel(t *testing.T) {
	sent := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent++ }))
	defer server.Close()

	runAsAgent(t, func(cmd *cobra.Command) {
		n := newAgentNotifier(notifications.NewNotifier(cmd))
		n.Notify(update.Report{Results: []update.Result{target("ct:1", update.Outdated, "x")}})
		n.Notify(update.Report{Results: []update.Result{target("ct:1", update.Failed, "x")}})
		n.Close()
	}, "--notification-url", "generic+"+server.URL, "--notifications-level=error")

	assert.Equal(t, 1, sent)
}

func TestAgentWithoutNotificationsDoesNotHang(t *testing.T) {
	runAsAgent(t, func(cmd *cobra.Command) {
		n := newAgentNotifier(notifications.NewNotifier(cmd))
		n.Notify(update.Report{Errors: []error{errors.New("x")}})
		n.Close()
	})
}
