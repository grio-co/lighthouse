package dockerimg

import (
	"context"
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
