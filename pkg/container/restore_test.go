package container

import (
	dc "github.com/moby/moby/api/types/container"
	dockerClientSDK "github.com/moby/moby/client"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// restoreWithFailures restores a running container on an engine that refuses to
// start it the given number of times.
func restoreWithFailures(t *testing.T, failures int) (starts int, err error) {
	t.Helper()
	timeout, interval := startAgainTimeout, startAgainInterval
	startAgainTimeout, startAgainInterval = 200*time.Millisecond, 10*time.Millisecond
	defer func() { startAgainTimeout, startAgainInterval = timeout, interval }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/start") {
			starts++
			if starts <= failures {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"bind: address already in use"}`))
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	api, err := dockerClientSDK.New(
		dockerClientSDK.WithAPIVersion("1.51"),
		dockerClientSDK.WithHost("tcp://"+server.Listener.Addr().String()),
		dockerClientSDK.WithHTTPClient(server.Client()))
	require.NoError(t, err)

	c := MockContainer(WithContainerState(dc.State{Running: true}))
	err = dockerClient{api: api}.RestoreContainer(c, "replacement")
	return starts, err
}

func TestRestoreContainerRetriesStart(t *testing.T) {
	starts, err := restoreWithFailures(t, 2)
	assert.NoError(t, err)
	assert.Equal(t, 3, starts)
}

func TestRestoreContainerReportsLastingFailure(t *testing.T) {
	starts, err := restoreWithFailures(t, 1000)
	assert.ErrorContains(t, err, "address already in use")
	assert.Greater(t, starts, 1)
}
