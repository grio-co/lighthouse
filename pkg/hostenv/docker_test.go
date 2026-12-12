package hostenv

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
)

func TestDockerReachableNeedsAnExistingSocket(t *testing.T) {
	if fileExists("/var/run/docker.sock") || fileExists("/run/docker.sock") {
		t.Skip("this machine has a Docker socket")
	}
	none := execx.Func(func(context.Context, string, ...string) (execx.Result, error) {
		return execx.Result{Code: 1}, nil
	})
	reachable := func(host string) bool {
		t.Setenv("DOCKER_HOST", host)
		return dockerReachable(context.Background(), none)
	}

	assert.False(t, reachable("unix:///var/run/docker.sock"))
	assert.True(t, reachable("tcp://10.0.0.1:2376"))

	sock := filepath.Join(t.TempDir(), "docker.sock")
	require.NoError(t, os.WriteFile(sock, nil, 0o600))
	assert.True(t, reachable("unix://"+sock))
}
