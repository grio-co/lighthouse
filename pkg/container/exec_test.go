package container

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dockerClientSDK "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// execOn runs a command on an engine where it prints output and exits with the
// given code. It returns how often the command was started.
func execOn(t *testing.T, exitCode int) (skip bool, starts int, err error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/app/exec"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"ex"}`))
		case strings.HasSuffix(r.URL.Path, "/exec/ex/start"):
			starts++
			_, _ = io.Copy(io.Discard, r.Body) // or closing resets the connection
			conn, _, err := w.(http.Hijacker).Hijack()
			if !assert.NoError(t, err) {
				return
			}
			_, _ = conn.Write([]byte("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\nthe output\r\n"))
			_ = conn.Close()
		case strings.HasSuffix(r.URL.Path, "/exec/ex/json"):
			_, _ = fmt.Fprintf(w, `{"ID":"ex","ExitCode":%d}`, exitCode)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	api, err := dockerClientSDK.New(
		dockerClientSDK.WithAPIVersion("1.51"),
		dockerClientSDK.WithHost("tcp://"+server.Listener.Addr().String()))
	require.NoError(t, err)
	skip, err = dockerClient{api: api}.ExecuteCommand("app", "hook", 1)
	return skip, starts, err
}

func TestExecuteCommand(t *testing.T) {
	skip, starts, err := execOn(t, 0)
	assert.NoError(t, err)
	assert.False(t, skip)
	assert.Equal(t, 1, starts, "the engine refuses to start an exec twice")

	skip, _, err = execOn(t, 75)
	assert.NoError(t, err)
	assert.True(t, skip)

	_, _, err = execOn(t, 1)
	assert.ErrorContains(t, err, "the output")
}
