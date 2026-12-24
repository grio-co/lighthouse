package container

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	dockerClientSDK "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHookThatNeverEndsTimesOut(t *testing.T) {
	old := hookTimeoutUnit
	hookTimeoutUnit = 100 * time.Millisecond
	defer func() { hookTimeoutUnit = old }()

	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/containers/app/exec") {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"ex"}`))
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := w.(http.Hijacker).Hijack()
		if !assert.NoError(t, err) {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\nworking"))
		<-stop
	}))
	defer server.Close()
	defer close(stop)
	api, err := dockerClientSDK.New(
		dockerClientSDK.WithAPIVersion("1.51"),
		dockerClientSDK.WithHost("tcp://"+server.Listener.Addr().String()))
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		skip, err := dockerClient{api: api}.ExecuteCommand("app", "sleep infinity", 1)
		assert.True(t, skip)
		done <- err
	}()
	select {
	case err := <-done:
		assert.ErrorContains(t, err, "still running")
	case <-time.After(10 * time.Second):
		t.Fatal("the hook held up the update")
	}
}
