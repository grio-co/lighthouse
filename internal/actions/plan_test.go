package actions_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/internal/actions"
	. "github.com/grio-co/lighthouse/v2/internal/actions/mocks"
	"github.com/grio-co/lighthouse/v2/pkg/container"
	"github.com/grio-co/lighthouse/v2/pkg/types"
)

// planFor returns what the plan says about each container, and fails if
// anything was changed.
func planFor(t *testing.T, data *TestData, params types.UpdateParams) map[string]actions.PlannedAction {
	t.Helper()
	plan, err := actions.Plan(CreateMockClient(data, false, false), params)
	require.NoError(t, err)
	assert.Zero(t, data.SetAsideCount+data.DiscardedCount+data.RolledBackCount+data.RecoverCount+data.TriedToRemoveImageCount)
	byName := map[string]actions.PlannedAction{}
	for _, p := range plan {
		byName[p.Name] = p
	}
	require.Len(t, byName, len(data.Containers))
	return byName
}

func TestPlan(t *testing.T) {
	info := CreateMockImageInfo("fake:latest")
	mock := func(name string, links ...string) types.Container {
		return CreateMockContainerWithLinks(name, "/"+name, "fake:latest", time.Now(), links, info)
	}
	watched := mock("watched")
	watched.ContainerInfo().Config.Labels = map[string]string{"lighthouse.monitor-only": "true"}

	plan := planFor(t, &TestData{
		Containers: []types.Container{mock("db"), mock("web", "/db:db"), mock("same"), watched, mock("pinned"), mock("private")},
		Staleness:  map[string]bool{"/web": false, "/same": false},
		LookErrors: map[string]error{
			"/pinned":  errors.New("pinned image"),
			"/private": fmt.Errorf("%w: no", container.ErrNeedsDownload),
		},
	}, types.UpdateParams{HealthGated: true})

	assert.Equal(t, actions.ActionUpdate, plan["db"].Action)
	assert.Contains(t, plan["db"].Detail, "rolls back")
	assert.Equal(t, actions.ActionRestart, plan["web"].Action)
	assert.Equal(t, "linked to db, which is updated", plan["web"].Detail)
	assert.Equal(t, actions.ActionNone, plan["same"].Action)
	assert.Equal(t, actions.ActionNotify, plan["watched"].Action)
	assert.Equal(t, actions.ActionSkip, plan["pinned"].Action)
	assert.Equal(t, actions.ActionUnknown, plan["private"].Action)
}

func TestPlanReportsFailingProbe(t *testing.T) {
	plan := planFor(t, probedData("probe-down", errors.New("connection refused")), types.UpdateParams{})
	assert.Equal(t, actions.ActionSkip, plan["probe-down"].Action)
	assert.Contains(t, plan["probe-down"].Detail, "connection refused")
}

// Outside the update window nothing is updated, not even a container whose
// label would otherwise allow it.
func TestHeldUpdatesAreOnlyReported(t *testing.T) {
	data := probedData("held")
	data.Containers[0].ContainerInfo().Config.Labels["lighthouse.monitor-only"] = "false"
	data.NewestImage = "sha256:new"
	report, err := actions.Update(CreateMockClient(data, false, false),
		types.UpdateParams{Held: true, LabelPrecedence: true, Cleanup: true})
	require.NoError(t, err)
	assert.Len(t, report.Stale(), 1)
	assert.Empty(t, report.Updated())
	assert.Zero(t, data.SetAsideCount+data.TriedToRemoveImageCount)
}
