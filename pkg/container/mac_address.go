package container

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	sdkClient "github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"

	t "github.com/grio-co/lighthouse/v2/pkg/types"
)

// The Docker client has no field for a MAC address the user configured. It can
// only be read with an API version that still has one, and below API 1.44 it can
// only be set through the same field. So both are done without the client.
const (
	// endpointMacAPIVersion is the first one that accepts a MAC address per network.
	endpointMacAPIVersion = "1.44"
	// configMacAPIVersion is the last one that reports the configured address.
	configMacAPIVersion = "1.51"
)

// configuredMacAddress returns the MAC address the user gave the container, or
// nil if the engine assigned it.
func (client dockerClient) configuredMacAddress(ctx context.Context, c t.Container) (network.HardwareAddr, error) {
	hasAddress := false
	if settings := c.ContainerInfo().NetworkSettings; settings != nil {
		for _, ep := range settings.Networks {
			hasAddress = hasAddress || ep != nil && len(ep.MacAddress) > 0
		}
	}
	if !hasAddress {
		return nil, nil
	}

	version := client.api.ClientVersion()
	if versions.GreaterThan(version, configMacAPIVersion) {
		version = configMacAPIVersion
	}
	var info struct {
		Config struct{ MacAddress network.HardwareAddr }
	}
	err := client.request(ctx, http.MethodGet, version, "/containers/"+url.PathEscape(string(c.ID()))+"/json", nil, nil, &info)
	return info.Config.MacAddress, err
}

// keepConfiguredMacAddress clears the MAC addresses the engine assigned by
// itself, leaving only the one the user asked for. Inspect reports both the same
// way, but sending an assigned one back would turn it into a fixed one.
func keepConfiguredMacAddress(endpoints map[string]*network.EndpointSettings, configured network.HardwareAddr) {
	for _, ep := range endpoints {
		if ep != nil && !slices.Equal(ep.MacAddress, configured) {
			ep.MacAddress = nil
		}
	}
}

// create creates a container and returns its ID.
func (client dockerClient) create(ctx context.Context, options sdkClient.ContainerCreateOptions, macAddress network.HardwareAddr) (string, error) {
	if len(macAddress) > 0 && versions.LessThan(client.api.ClientVersion(), endpointMacAPIVersion) {
		return client.createWithMacAddress(ctx, options, macAddress)
	}
	created, err := client.api.ContainerCreate(ctx, options)
	return created.ID, err
}

func (client dockerClient) createWithMacAddress(ctx context.Context, options sdkClient.ContainerCreateOptions, macAddress network.HardwareAddr) (string, error) {
	body := struct {
		*container.Config
		MacAddress       network.HardwareAddr
		HostConfig       *container.HostConfig
		NetworkingConfig *network.NetworkingConfig
	}{options.Config, macAddress, options.HostConfig, options.NetworkingConfig}

	var created container.CreateResponse
	err := client.request(ctx, http.MethodPost, client.api.ClientVersion(), "/containers/create",
		url.Values{"name": {options.Name}}, body, &created)
	return created.ID, err
}

// request talks to the engine with a specific API version.
func (client dockerClient) request(ctx context.Context, method, version, path string, query url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	address := url.URL{Scheme: "http", Host: "docker", Path: "/v" + version + path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, method, address.String(), body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	// The dialer connects to the engine, with TLS if that is configured.
	dial := client.api.Dialer()
	engine := http.Client{Transport: &http.Transport{
		DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		DisableKeepAlives: true,
	}}
	resp, err := engine.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		var failure struct{ Message string }
		_ = json.NewDecoder(resp.Body).Decode(&failure)
		return fmt.Errorf("the engine answered %s: %s", resp.Status, failure.Message)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
