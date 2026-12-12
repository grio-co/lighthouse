package actions_test

import (
	dockerContainer "github.com/moby/moby/api/types/container"

	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/internal/actions"
	. "github.com/grio-co/lighthouse/v2/internal/actions/mocks"
	"github.com/grio-co/lighthouse/v2/pkg/types"
)

func probedData(name string, results ...error) *TestData {
	c := CreateMockContainer(name, name, "fake-image:latest", time.Now())
	c.ContainerInfo().Config.Labels["lighthouse.probe"] = "tcp://:80"
	c.ContainerInfo().State = &dockerContainer.State{Running: true}
	return &TestData{
		Containers:   []types.Container{c},
		Health:       types.HealthState{Running: true},
		ProbeResults: results,
	}
}

// runProbed runs without HealthGated: the label alone asks for the check.
func runProbed(t *testing.T, data *TestData) types.Report {
	t.Helper()
	t.Cleanup(actions.ShortenProbes())
	report, err := actions.Update(CreateMockClient(data, false, false),
		types.UpdateParams{HealthTimeout: 50 * time.Millisecond})
	require.NoError(t, err)
	return report
}

func TestProbePassesAfterUpdate(t *testing.T) {
	refused := errors.New("connection refused")
	data := probedData("probe-ok", nil, refused, refused, nil)
	report := runProbed(t, data)
	assert.Len(t, report.Updated(), 1)
	assert.Equal(t, 1, data.DiscardedCount)
	assert.Zero(t, data.RolledBackCount)
}

func TestProbeFailsAfterUpdate(t *testing.T) {
	data := probedData("probe-broken", nil, errors.New("connection refused"))
	report := runProbed(t, data)
	require.Len(t, report.Failed(), 1)
	assert.Contains(t, report.Failed()[0].Error(), "connection refused")
	assert.Equal(t, 1, data.RolledBackCount)
	assert.Zero(t, data.DiscardedCount)
}

func TestProbeStopsPassing(t *testing.T) {
	data := probedData("probe-crash", nil, nil, nil, errors.New("connection refused"))
	runProbed(t, data)
	assert.Equal(t, 1, data.RolledBackCount)
}

func TestProbeFailsBeforeUpdate(t *testing.T) {
	data := probedData("probe-unreachable", errors.New("no route to host"))
	report := runProbed(t, data)
	require.Len(t, report.Skipped(), 1)
	assert.Contains(t, report.Skipped()[0].Error(), "no route to host")
	assert.Zero(t, data.SetAsideCount, "the container must not be stopped")
}

func TestProbeNeedsHealthyContainer(t *testing.T) {
	data := probedData("probe-unhealthy")
	data.Health.Status = types.HealthUnhealthy
	runProbed(t, data)
	assert.Equal(t, 1, data.RolledBackCount)
}

func TestStoppedContainerIsNotRolledBack(t *testing.T) {
	data := probedData("probe-stopped", errors.New("connection refused"))
	data.Containers[0].ContainerInfo().State.Running = false
	data.Health = types.HealthState{}
	report := runProbed(t, data)
	assert.Len(t, report.Updated(), 1)
	assert.Zero(t, data.RolledBackCount)
}
