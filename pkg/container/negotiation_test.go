package container_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/internal/flags"
	"github.com/grio-co/lighthouse/v2/pkg/container"
	"github.com/grio-co/lighthouse/v2/pkg/types"
)

// requestedAPIVersion starts up the way the root command does (defaults, then
// flags, then EnvConfig, then NewClient) against a daemon that speaks
// daemonVersion, and returns the API version the container list was requested
// with. Testing NewClient alone would miss a default exported by EnvConfig,
// which is how negotiation was silently disabled before.
func requestedAPIVersion(t *testing.T, daemonVersion string, args ...string) string {
	t.Helper()

	var requested string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", daemonVersion)
		w.Header().Set("Content-Type", "application/json")
		if version, ok := strings.CutSuffix(r.URL.Path, "/containers/json"); ok {
			requested = strings.TrimPrefix(version, "/v")
			_, _ = w.Write([]byte("[]"))
		}
	}))
	t.Cleanup(daemon.Close)

	// Setenv first so the original values are restored afterwards.
	for _, key := range []string{"DOCKER_HOST", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH", "DOCKER_API_VERSION"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}

	cmd := new(cobra.Command)
	flags.SetDefaults()
	flags.RegisterDockerFlags(cmd)
	host := "tcp://" + daemon.Listener.Addr().String()
	require.NoError(t, cmd.ParseFlags(append([]string{"--host", host}, args...)))
	require.NoError(t, flags.EnvConfig(cmd))

	_, err := container.NewClient(container.ClientOptions{}).
		ListContainers(func(types.FilterableContainer) bool { return true })
	require.NoError(t, err)
	return requested
}

func TestClientNegotiatesAPIVersionByDefault(t *testing.T) {
	// Docker 24 speaks at most 1.43, so the client has to step down.
	assert.Equal(t, "1.43", requestedAPIVersion(t, "1.43"))
	// Docker 29.0 to 29.2 reject anything below 1.44, so it must not step
	// down further than the daemon needs.
	assert.Equal(t, "1.44", requestedAPIVersion(t, "1.44"))
}

func TestClientHonoursPinnedAPIVersion(t *testing.T) {
	assert.Equal(t, "1.41", requestedAPIVersion(t, "1.44", "--api-version", "1.41"))
}
