package container

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/network"
	dockerClientSDK "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProbeContainer(t *testing.T) {
	service, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer service.Close()
	_, port, _ := net.SplitHostPort(service.Addr().String())

	networks := map[string]*network.EndpointSettings{}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(types.ContainerJSON{
			ContainerJSONBase: &types.ContainerJSONBase{ID: "app"},
			NetworkSettings:   &types.NetworkSettings{Networks: networks},
		})
	}))
	defer daemon.Close()
	api, err := dockerClientSDK.NewClientWithOpts(
		dockerClientSDK.WithHost("tcp://"+daemon.Listener.Addr().String()),
		dockerClientSDK.WithHTTPClient(daemon.Client()))
	require.NoError(t, err)
	client := dockerClient{api: api}

	assert.ErrorContains(t, client.ProbeContainer("app", "tcp://:"+port), "no address of its own")

	networks["front"] = &network.EndpointSettings{IPAddress: "127.0.0.1"}
	assert.NoError(t, client.ProbeContainer("app", "tcp://:"+port))
	assert.NoError(t, client.ProbeContainer("app", "tcp://127.0.0.1:"+port))
	assert.Error(t, client.ProbeContainer("app", "tcp://:1"))
	assert.Error(t, client.ProbeContainer("app", "http:///health"), "neither host nor port")
	assert.Error(t, client.ProbeContainer("app", ":80"))
}
