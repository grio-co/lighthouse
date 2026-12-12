package actions_test

import (
	dockerContainer "github.com/moby/moby/api/types/container"

	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/grio-co/lighthouse/v2/internal/actions"
	. "github.com/grio-co/lighthouse/v2/internal/actions/mocks"
	"github.com/grio-co/lighthouse/v2/pkg/filters"
	"github.com/grio-co/lighthouse/v2/pkg/types"
)

func TestRecoverInterruptedStaysOutOfTheWay(t *testing.T) {
	for name, tc := range map[string]struct {
		instances   int
		inContainer bool
		want        int
	}{
		"on a host":                           {0, false, 1},
		"on a host, with a container running": {1, false, 0},
		"in a container":                      {1, true, 1},
		"in one of two containers":            {2, true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			data := &TestData{}
			for range tc.instances {
				c := CreateMockContainer("lh", "/lighthouse", "lighthouse:latest", time.Now())
				c.ContainerInfo().Config.Labels["lighthouse"] = "true"
				c.ContainerInfo().State = &dockerContainer.State{Running: true}
				data.Containers = append(data.Containers, types.Container(c))
			}
			actions.RecoverInterrupted(CreateMockClient(data, false, false), filters.NoFilter, "", tc.inContainer)
			assert.Equal(t, tc.want, data.RecoverCount)
		})
	}
}
