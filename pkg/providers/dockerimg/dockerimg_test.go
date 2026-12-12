package dockerimg

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/internal/actions/mocks"
	"github.com/grio-co/lighthouse/v2/pkg/types"
	"github.com/grio-co/lighthouse/v2/pkg/update"
)

func TestMonitorOnlyIsNotAFailure(t *testing.T) {
	data := &mocks.TestData{
		NewestImage: "sha256:newer",
		Containers: []types.Container{
			mocks.CreateMockContainer("web", "/web", "fake-image:latest", time.Now()),
		},
	}
	p := &Provider{
		Client: mocks.CreateMockClient(data, false, false),
		Params: types.UpdateParams{MonitorOnly: true},
	}

	results := p.ApplyAll(context.Background(), []update.Target{
		{ID: "docker:web", Name: "web", Labels: map[string]string{"container": "web"}},
	})

	require.Len(t, results, 1)
	assert.Equal(t, update.Outdated, results[0].Outcome, results[0].Detail)
	assert.Zero(t, data.SetAsideCount, "the container must not be touched")
}

func TestRollbackIsReportedAsSuch(t *testing.T) {
	data := &mocks.TestData{
		NewestImage: "sha256:newer",
		StartError:  errors.New("no such command"),
		Containers: []types.Container{
			mocks.CreateMockContainer("db", "/db", "fake-image:latest", time.Now()),
		},
	}
	p := &Provider{Client: mocks.CreateMockClient(data, false, false)}

	results := p.ApplyAll(context.Background(), []update.Target{
		{ID: "docker:db", Name: "db", Labels: map[string]string{"container": "db"}},
	})

	require.Len(t, results, 1)
	assert.Equal(t, update.RolledBack, results[0].Outcome, results[0].Detail)
	assert.Contains(t, results[0].Detail, "no such command")
	assert.Equal(t, 1, data.RolledBackCount)
}
