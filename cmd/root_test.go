package cmd

import (
	"testing"

	"github.com/grio-co/lighthouse/v2/internal/flags"
	"github.com/grio-co/lighthouse/v2/pkg/container"
	"github.com/grio-co/lighthouse/v2/pkg/filters"
	"github.com/grio-co/lighthouse/v2/pkg/notifications"
	"github.com/stretchr/testify/assert"
)

// Without a connection to Docker there is no report. That used to crash.
func TestCheckWithoutDocker(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	oldClient, oldNotifier := client, notifier
	t.Cleanup(func() { client, notifier = oldClient, oldNotifier })
	client = container.NewClient(container.ClientOptions{})
	flags.SetDefaults()
	cmd := NewRootCommand()
	flags.RegisterNotificationFlags(cmd)
	assert.NoError(t, cmd.ParseFlags(nil))
	notifier = notifications.NewNotifier(cmd)

	assert.Nil(t, runUpdatesWithNotifications(filters.NoFilter, "test"))
}
