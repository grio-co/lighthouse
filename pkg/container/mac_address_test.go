package container

import (
	"encoding/json"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	dockerClientSDK "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"

	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPrimaryNetwork(t *testing.T) {
	endpoints := func(names ...string) map[string]*network.EndpointSettings {
		m := map[string]*network.EndpointSettings{}
		for _, name := range names {
			m[name] = &network.EndpointSettings{}
		}
		return m
	}

	for _, tc := range []struct {
		name      string
		mode      container.NetworkMode
		endpoints map[string]*network.EndpointSettings
		want      string
		owned     bool
	}{
		{"user-defined, with a second network", "appnet", endpoints("other", "appnet"), "appnet", true},
		{"default is the bridge network", "default", endpoints("bridge", "other"), "bridge", true},
		{"left its original network", "default", endpoints("other"), "other", false},
		{"shares another container's network", "container:abc", endpoints(), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, owned := primaryNetwork(tc.mode, tc.endpoints)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.owned, owned)
		})
	}
}

// TestMacAddressSurvivesUpdate recreates a container on an engine that, like the
// real ones, reports a configured address only below API 1.52, and accepts one
// per network only from API 1.44.
func TestMacAddressSurvivesUpdate(t *testing.T) {
	const assigned, configured = "02:42:ac:11:00:02", "02:11:22:33:44:55"

	for _, tc := range []struct {
		name, apiVersion, configMAC, endpointMAC string
		wantConfigMAC, wantEndpointMAC           string
	}{
		{"assigned, old API", "1.43", "", assigned, "", ""},
		{"assigned", "1.44", "", assigned, "", ""},
		{"assigned, newest API", "1.57", "", assigned, "", ""},
		{"configured, old API", "1.43", configured, configured, configured, ""},
		{"configured", "1.44", configured, configured, "", configured},
		{"configured, newest API", "1.57", configured, configured, "", configured},
		{"assigned on a second network", "1.57", configured, assigned, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var created struct {
				MacAddress       string
				Image            string
				HostConfig       struct{ RestartPolicy struct{ Name string } }
				NetworkingConfig struct {
					EndpointsConfig map[string]struct{ MacAddress string }
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				version, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v"), "/")
				switch path {
				case "containers/old/json":
					config := map[string]string{}
					if tc.configMAC != "" && version != "1.57" {
						config["MacAddress"] = tc.configMAC
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"Id": "old", "Config": config})
				case "containers/create":
					assert.Equal(t, tc.apiVersion, version)
					assert.Equal(t, "app", r.URL.Query().Get("name"))
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&created))
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"Id":"new"}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			api, err := dockerClientSDK.New(
				dockerClientSDK.WithAPIVersion(tc.apiVersion),
				dockerClientSDK.WithHost("tcp://"+server.Listener.Addr().String()))
			require.NoError(t, err)

			var mac network.HardwareAddr
			require.NoError(t, mac.UnmarshalText([]byte(tc.endpointMAC)))
			c := NewContainer(&container.InspectResponse{
				ID: "old", Name: "/app", State: &container.State{},
				HostConfig: &container.HostConfig{
					NetworkMode:   "appnet",
					RestartPolicy: container.RestartPolicy{Name: "always"},
				},
				Config: &container.Config{Image: "img"},
				NetworkSettings: &container.NetworkSettings{
					Networks: map[string]*network.EndpointSettings{"appnet": {MacAddress: mac}},
				},
			}, &image.InspectResponse{Config: &dockerspec.DockerOCIImageConfig{}})

			id, err := dockerClient{api: api}.StartContainer(c)

			require.NoError(t, err)
			assert.EqualValues(t, "new", id)
			assert.Equal(t, tc.wantConfigMAC, created.MacAddress)
			assert.Equal(t, tc.wantEndpointMAC, created.NetworkingConfig.EndpointsConfig["appnet"].MacAddress)
			assert.Equal(t, "img:latest", created.Image)
			assert.Equal(t, "always", created.HostConfig.RestartPolicy.Name)
		})
	}
}
