package container

import (
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/stretchr/testify/assert"
)

func TestKeepConfiguredMacAddress(t *testing.T) {
	const assigned, configured = "02:42:ac:11:00:02", "02:11:22:33:44:55"

	for _, tc := range []struct {
		name, apiVersion, configMAC, endpointMAC, want string
	}{
		{"assigned, old API", "1.43", "", assigned, ""},
		{"assigned, new API", "1.44", "", assigned, ""},
		{"configured, new API", "1.44", configured, configured, configured},
		// Below 1.44 an endpoint MAC is refused; Config.MacAddress carries it.
		{"configured, old API", "1.43", configured, configured, ""},
		{"assigned on a second network", "1.44", configured, assigned, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ep := &network.EndpointSettings{MacAddress: tc.endpointMAC}
			//lint:ignore SA1019 See keepConfiguredMacAddress.
			config := &container.Config{MacAddress: tc.configMAC}

			keepConfiguredMacAddress(map[string]*network.EndpointSettings{"net": ep}, config, tc.apiVersion)

			assert.Equal(t, tc.want, ep.MacAddress)
		})
	}
}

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
