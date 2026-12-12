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
			config := &container.Config{MacAddress: tc.configMAC} //nolint:staticcheck // SA1019: see keepConfiguredMacAddress.

			keepConfiguredMacAddress(map[string]*network.EndpointSettings{"net": ep}, config, tc.apiVersion)

			assert.Equal(t, tc.want, ep.MacAddress)
			assert.Equal(t, tc.configMAC, config.MacAddress) //nolint:staticcheck // SA1019: see above.
		})
	}
}
