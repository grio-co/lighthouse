package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	sdkClient "github.com/moby/moby/client"
	"github.com/moby/moby/client/pkg/versions"
	log "github.com/sirupsen/logrus"

	"github.com/grio-co/lighthouse/v2/pkg/probe"
	"github.com/grio-co/lighthouse/v2/pkg/registry"
	"github.com/grio-co/lighthouse/v2/pkg/registry/digest"
	t "github.com/grio-co/lighthouse/v2/pkg/types"
)

const defaultStopSignal = "SIGTERM"

// A Client is the interface through which watchtower interacts with the
// Docker API.
type Client interface {
	ListContainers(t.Filter) ([]t.Container, error)
	GetContainer(containerID t.ContainerID) (t.Container, error)
	StopContainer(t.Container, time.Duration) error
	StartContainer(t.Container) (t.ContainerID, error)
	SetAsideContainer(t.Container, time.Duration) error
	RestoreContainer(c t.Container, replacement t.ContainerID) error
	DiscardContainer(t.Container) error
	RecoverContainers(t.Filter) error
	GetContainerHealth(t.ContainerID) (t.HealthState, error)
	ProbeContainer(id t.ContainerID, address string) error
	RenameContainer(t.Container, string) error
	IsContainerStale(t.Container, t.UpdateParams) (stale bool, latestImage t.ImageID, err error)
	ExecuteCommand(containerID t.ContainerID, command string, timeout int) (SkipUpdate bool, err error)
	RemoveImageByID(t.ImageID) error
	WarnOnHeadPullFailed(container t.Container) bool
}

// NewClient returns a new Client instance which can be used to interact with
// the Docker API.
// The client reads its configuration from the following environment variables:
//   - DOCKER_HOST			the docker-engine host to send api requests to
//   - DOCKER_TLS_VERIFY		whether to verify tls certificates
//   - DOCKER_API_VERSION	pins the docker api version; negotiated when unset
func NewClient(opts ClientOptions) Client {
	// The client agrees on a mutually-supported API
	// version with the daemon when DOCKER_API_VERSION is not explicitly pinned.
	// This avoids "client version X is too old" failures against modern daemons.
	cli, err := sdkClient.New(sdkClient.FromEnv)

	if err != nil {
		log.Fatalf("Error instantiating Docker client: %s", err)
	}

	return dockerClient{
		api:           cli,
		ClientOptions: opts,
	}
}

// ClientOptions contains the options for how the docker client wrapper should behave
type ClientOptions struct {
	RemoveVolumes     bool
	IncludeStopped    bool
	ReviveStopped     bool
	IncludeRestarting bool
	WarnOnHeadFailed  WarningStrategy
}

// WarningStrategy is a value determining when to show warnings
type WarningStrategy string

const (
	// WarnAlways warns whenever the problem occurs
	WarnAlways WarningStrategy = "always"
	// WarnNever never warns when the problem occurs
	WarnNever WarningStrategy = "never"
	// WarnAuto skips warning when the problem was expected
	WarnAuto WarningStrategy = "auto"
)

type dockerClient struct {
	api *sdkClient.Client
	ClientOptions
}

func (client dockerClient) WarnOnHeadPullFailed(container t.Container) bool {
	if client.WarnOnHeadFailed == WarnAlways {
		return true
	}
	if client.WarnOnHeadFailed == WarnNever {
		return false
	}

	return registry.WarnOnAPIConsumption(container)
}

func (client dockerClient) ListContainers(fn t.Filter) ([]t.Container, error) {
	cs := []t.Container{}
	bg := context.Background()

	if client.IncludeStopped && client.IncludeRestarting {
		log.Debug("Retrieving running, stopped, restarting and exited containers")
	} else if client.IncludeStopped {
		log.Debug("Retrieving running, stopped and exited containers")
	} else if client.IncludeRestarting {
		log.Debug("Retrieving running and restarting containers")
	} else {
		log.Debug("Retrieving running containers")
	}

	filter := client.createListFilter()
	containers, err := client.api.ContainerList(
		bg,
		sdkClient.ContainerListOptions{
			Filters: filter,
		})

	if err != nil {
		return nil, err
	}

	for _, runningContainer := range containers.Items {

		c, err := client.GetContainer(t.ContainerID(runningContainer.ID))
		if err != nil {
			return nil, err
		}

		if strings.Contains(c.Name(), setAsideMarker) {
			log.Warnf("Ignoring %s: it was kept by an update that did not finish. "+
				"Remove it, or rename it back if its replacement is missing.", c.Name())
			continue
		}

		if fn(c) {
			cs = append(cs, c)
		}
	}

	return cs, nil
}

func (client dockerClient) createListFilter() sdkClient.Filters {
	filterArgs := sdkClient.Filters{}
	filterArgs.Add("status", "running")

	if client.IncludeStopped {
		filterArgs.Add("status", "created")
		filterArgs.Add("status", "exited")
	}

	if client.IncludeRestarting {
		filterArgs.Add("status", "restarting")
	}

	return filterArgs
}

func (client dockerClient) GetContainer(containerID t.ContainerID) (t.Container, error) {
	bg := context.Background()

	containerInfo, err := client.inspect(bg, string(containerID))
	if err != nil {
		return &Container{}, err
	}

	netType, netContainerId, found := strings.Cut(string(containerInfo.HostConfig.NetworkMode), ":")
	if found && netType == "container" {
		parentContainer, err := client.inspect(bg, netContainerId)
		if err != nil {
			log.WithFields(map[string]interface{}{
				"container":         containerInfo.Name,
				"error":             err,
				"network-container": netContainerId,
			}).Warnf("Unable to resolve network container: %v", err)

		} else {
			// Replace the container ID with a container name to allow it to reference the re-created network container
			containerInfo.HostConfig.NetworkMode = container.NetworkMode(fmt.Sprintf("container:%s", parentContainer.Name))
		}
	}

	imageInfo, err := client.api.ImageInspect(bg, containerInfo.Image)
	if err != nil {
		log.Warnf("Failed to retrieve container image info: %v", err)
		return &Container{containerInfo: &containerInfo, imageInfo: nil}, nil
	}

	return &Container{containerInfo: &containerInfo, imageInfo: &imageInfo.InspectResponse}, nil
}

func (client dockerClient) inspect(ctx context.Context, id string) (container.InspectResponse, error) {
	result, err := client.api.ContainerInspect(ctx, id, sdkClient.ContainerInspectOptions{})
	return result.Container, err
}

func (client dockerClient) StopContainer(c t.Container, timeout time.Duration) error {
	bg := context.Background()
	signal := c.StopSignal()
	if signal == "" {
		signal = defaultStopSignal
	}

	idStr := string(c.ID())
	shortID := c.ID().ShortID()

	if c.IsRunning() {
		log.Infof("Stopping %s (%s) with %s", c.Name(), shortID, signal)
		if _, err := client.api.ContainerKill(bg, idStr, sdkClient.ContainerKillOptions{Signal: signal}); err != nil {
			return err
		}
	}

	// TODO: This should probably be checked.
	_ = client.waitForStopOrTimeout(c, timeout)

	if c.ContainerInfo().HostConfig.AutoRemove {
		log.Debugf("AutoRemove container %s, skipping ContainerRemove call.", shortID)
	} else {
		log.Debugf("Removing container %s", shortID)

		if _, err := client.api.ContainerRemove(bg, idStr, sdkClient.ContainerRemoveOptions{Force: true, RemoveVolumes: client.RemoveVolumes}); err != nil {
			if cerrdefs.IsNotFound(err) {
				log.Debugf("Container %s not found, skipping removal.", shortID)
				return nil
			}
			return err
		}
	}

	// Wait for container to be removed. In this case an error is a good thing
	if err := client.waitForStopOrTimeout(c, timeout); err == nil {
		return fmt.Errorf("container %s (%s) could not be removed", c.Name(), shortID)
	}

	return nil
}

// setAsideMarker is part of the name of every container kept by SetAsideContainer.
const setAsideMarker = ".lighthouse-old."

// notRunningSuffix ends the name of a kept container that wasn't running before
// the update, so that RecoverContainers doesn't start it.
const notRunningSuffix = ".stopped"

func setAsideName(c t.Container) string {
	name := strings.TrimPrefix(c.Name(), "/") + setAsideMarker + c.ID().ShortID()
	if !c.IsRunning() {
		name += notRunningSuffix
	}
	return name
}

// SetAsideContainer renames a container and stops it, which frees its name,
// ports and addresses for a replacement. The container itself is kept, so that
// RestoreContainer can bring it back exactly as it was. Once the replacement is
// known to work, DiscardContainer removes it.
//
// Renaming comes first. If Lighthouse is killed at any point after that, the
// name tells RecoverContainers what to bring back.
//
// A container with AutoRemove set can't be kept, as the engine deletes it when
// it stops.
func (client dockerClient) SetAsideContainer(c t.Container, timeout time.Duration) error {
	if c.ContainerInfo().HostConfig.AutoRemove {
		return client.StopContainer(c, timeout)
	}

	bg := context.Background()
	id := string(c.ID())

	log.Debugf("Keeping %s as %s until its replacement runs", c.Name(), setAsideName(c))
	if _, err := client.api.ContainerRename(bg, id, sdkClient.ContainerRenameOptions{NewName: setAsideName(c)}); err != nil {
		return err
	}
	if !c.IsRunning() {
		return nil
	}

	signal := c.StopSignal()
	if signal == "" {
		signal = defaultStopSignal
	}
	log.Infof("Stopping %s (%s) with %s", c.Name(), c.ID().ShortID(), signal)
	if _, err := client.api.ContainerKill(bg, id, sdkClient.ContainerKillOptions{Signal: signal}); err != nil {
		return client.undoSetAside(c, err)
	}
	if err := client.waitForStopOrTimeout(c, timeout); err != nil {
		return client.undoSetAside(c, err)
	}
	// This kills a container that ignored the signal. It also tells the
	// engine that the stop was deliberate, which a custom stop signal does
	// not, so that a restart policy can't start the container again.
	now := 0
	if _, err := client.api.ContainerStop(bg, id, sdkClient.ContainerStopOptions{Timeout: &now}); err != nil {
		return client.undoSetAside(c, err)
	}
	return nil
}

// undoSetAside brings back a container that was set aside but not replaced.
func (client dockerClient) undoSetAside(c t.Container, cause error) error {
	if err := client.RestoreContainer(c, ""); err != nil {
		return fmt.Errorf("%w; bringing it back also failed: %v", cause, err)
	}
	return cause
}

// RecoverContainers brings back the containers that an update set aside and
// never finished replacing, because Lighthouse was stopped in the middle. It
// must not run while another update is in progress.
//
// If something has run under the container's name since, that is left alone: it
// may be a finished update, or the user's own repair.
func (client dockerClient) RecoverContainers(fn t.Filter) error {
	bg := context.Background()
	all, err := client.api.ContainerList(bg, sdkClient.ContainerListOptions{All: true})
	if err != nil {
		return err
	}

	var failures []error
	for _, summary := range all.Items {
		name, wasRunning, ok := parseSetAsideName(t.ContainerID(summary.ID), summary.Names)
		if !ok {
			continue
		}
		c, err := client.GetContainer(t.ContainerID(summary.ID))
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
			continue
		}
		keptAs := strings.TrimPrefix(c.Name(), "/")
		c.ContainerInfo().Name = "/" + name
		if !fn(c) {
			continue
		}
		if err := client.recoverContainer(c, keptAs, wasRunning); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(failures...)
}

func (client dockerClient) recoverContainer(c t.Container, keptAs string, wasRunning bool) error {
	bg := context.Background()
	name := strings.TrimPrefix(c.Name(), "/")

	current, err := client.inspect(bg, name)
	if err != nil && !cerrdefs.IsNotFound(err) {
		return err
	}
	// The engine also looks containers up by the start of their ID.
	if err == nil && strings.TrimPrefix(current.Name, "/") == name {
		if current.State == nil || current.State.Status != container.StateCreated {
			log.Warnf("An update of %s was interrupted, but a newer container has run under that name. "+
				"The previous one is kept as %s. Remove it if you don't need it.", name, keptAs)
			return nil
		}
		// The replacement was created but never started.
		if _, err := client.api.ContainerRemove(bg, current.ID, sdkClient.ContainerRemoveOptions{}); err != nil {
			return fmt.Errorf("removing the unfinished replacement: %w", err)
		}
	}

	log.Warnf("An update of %s was interrupted. Bringing the previous container back.", name)
	if _, err := client.api.ContainerRename(bg, string(c.ID()), sdkClient.ContainerRenameOptions{NewName: name}); err != nil {
		return err
	}
	if !wasRunning || c.IsRunning() {
		return nil
	}
	return client.startAgain(c)
}

// parseSetAsideName returns the original name of a container that was set aside,
// and whether it was running before.
func parseSetAsideName(id t.ContainerID, names []string) (original string, wasRunning, ok bool) {
	for _, name := range names {
		original, rest, found := strings.Cut(strings.TrimPrefix(name, "/"), setAsideMarker)
		if !found || original == "" {
			continue
		}
		shortID, stopped := strings.CutSuffix(rest, notRunningSuffix)
		if shortID == id.ShortID() {
			return original, !stopped, true
		}
	}
	return "", false, false
}

// RestoreContainer undoes an update: it removes the replacement, if one was
// created, and brings the container back under its own name.
func (client dockerClient) RestoreContainer(c t.Container, replacement t.ContainerID) error {
	bg := context.Background()

	if replacement != "" {
		_, err := client.api.ContainerRemove(bg, string(replacement),
			sdkClient.ContainerRemoveOptions{Force: true, RemoveVolumes: client.RemoveVolumes})
		if err != nil && !cerrdefs.IsNotFound(err) {
			return fmt.Errorf("removing the replacement: %w", err)
		}
	}

	if c.ContainerInfo().HostConfig.AutoRemove && !c.IsWatchtower() {
		_, err := client.startContainer(c, c.ImageID())
		return err
	}

	if err := client.RenameContainer(c, strings.TrimPrefix(c.Name(), "/")); err != nil {
		return fmt.Errorf("renaming %s back: %w", setAsideName(c), err)
	}
	if !c.IsRunning() {
		return nil
	}
	return client.startAgain(c)
}

// startAgainTimeout is how long startAgain keeps trying. It has to be longer
// than two minutes because of Podman: when a container's command can't be
// started, its API service doesn't close the sockets that reserve the host
// ports. They stay open until Go's garbage collector closes them, and it runs
// at least every two minutes.
var (
	startAgainTimeout  = 3 * time.Minute
	startAgainInterval = 2 * time.Second
)

// startAgain starts a container that was stopped for an update. It is the last
// chance to keep the service up, so it doesn't give up on the first error: the
// ports of the container that was just removed may still be taken. Starting a
// container that already runs succeeds without effect.
func (client dockerClient) startAgain(c t.Container) error {
	began := time.Now()
	for attempt := 1; ; attempt++ {
		_, err := client.api.ContainerStart(context.Background(), string(c.ID()), sdkClient.ContainerStartOptions{})
		if err == nil {
			if attempt > 1 {
				log.Infof("Started %s again after %s", c.Name(), time.Since(began).Round(time.Second))
			}
			return nil
		}
		if time.Since(began) >= startAgainTimeout {
			return err
		}
		if attempt == 1 {
			log.WithError(err).Warnf("Could not start %s again yet, retrying for up to %s", c.Name(), startAgainTimeout)
		}
		time.Sleep(startAgainInterval)
	}
}

// DiscardContainer removes a container kept by SetAsideContainer.
func (client dockerClient) DiscardContainer(c t.Container) error {
	if c.ContainerInfo().HostConfig.AutoRemove {
		return nil
	}
	log.Debugf("Removing %s", setAsideName(c))
	_, err := client.api.ContainerRemove(context.Background(), string(c.ID()),
		sdkClient.ContainerRemoveOptions{Force: true, RemoveVolumes: client.RemoveVolumes})
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	return err
}

// ProbeContainer checks an http://, https:// or tcp:// address once. Without a
// host in the address, the container itself is checked. Lighthouse then has to
// share one of its networks, or use the network of the host.
func (client dockerClient) ProbeContainer(id t.ContainerID, address string) error {
	ctx := context.Background()
	u, err := url.Parse(address)
	if err != nil {
		return fmt.Errorf("probe %q: %w", address, err)
	}
	if u.Hostname() != "" || u.Port() == "" {
		return probeOnce(ctx, address)
	}

	info, err := client.inspect(ctx, string(id))
	if err != nil {
		return err
	}
	var failures []error
	for _, ip := range containerAddresses(info) {
		u.Host = net.JoinHostPort(ip, u.Port())
		err := probeOnce(ctx, u.String())
		if err == nil {
			return nil
		}
		failures = append(failures, err)
	}
	if len(failures) == 0 {
		return fmt.Errorf("probe %q: the container has no address of its own; add a host to the probe", address)
	}
	return errors.Join(failures...)
}

func probeOnce(ctx context.Context, address string) error {
	p, err := probe.Parse(address)
	if err != nil {
		return err
	}
	return p.Once(ctx)
}

// containerAddresses returns the container's IP address on each of its
// networks. Lighthouse may be able to reach only some of them.
func containerAddresses(info container.InspectResponse) []string {
	if info.NetworkSettings == nil {
		return nil
	}
	var addresses []string
	for _, endpoint := range info.NetworkSettings.Networks {
		if endpoint != nil && endpoint.IPAddress.IsValid() {
			addresses = append(addresses, endpoint.IPAddress.String())
		}
	}
	sort.Strings(addresses)
	return addresses
}

func (client dockerClient) GetNetworkConfig(c t.Container) *network.NetworkingConfig {
	config := &network.NetworkingConfig{
		EndpointsConfig: c.ContainerInfo().NetworkSettings.Networks,
	}

	for _, ep := range config.EndpointsConfig {
		aliases := make([]string, 0, len(ep.Aliases))
		cidAlias := c.ID().ShortID()

		// Remove the old container ID alias from the network aliases, as it would accumulate across updates otherwise
		for _, alias := range ep.Aliases {
			if alias == cidAlias {
				continue
			}
			aliases = append(aliases, alias)
		}

		ep.Aliases = aliases
	}

	return config
}

// StartContainer creates and starts a container with the configuration of c. If
// it fails after creating the container, the ID is returned with the error.
func (client dockerClient) StartContainer(c t.Container) (t.ContainerID, error) {
	return client.startContainer(c, "")
}

// primaryNetwork picks the network to create a container on. That is the one its
// network mode names, and then the container is already connected correctly
// (owned is true). Reconnecting it would lose a configured MAC address, which
// the engine forgets when a stopped container is connected to a network.
//
// A container that has left the network its mode names has no such network. Any
// other one is returned instead, and has to be disconnected and connected again
// so that the engine drops the one from the network mode.
func primaryNetwork(mode container.NetworkMode, endpoints map[string]*network.EndpointSettings) (name string, owned bool) {
	name = mode.NetworkName()
	if mode.IsDefault() {
		name = network.NetworkBridge
	}
	if _, ok := endpoints[name]; ok {
		return name, true
	}
	for name := range endpoints {
		return name, false
	}
	return "", false
}

func (client dockerClient) startContainer(c t.Container, imageOverride t.ImageID) (t.ContainerID, error) {
	bg := context.Background()
	// Work on a copy: the Docker client clears fields on the config it is given,
	// and a rollback needs the original values to create the container again.
	createConfig := *c.GetCreateConfig()
	config := &createConfig
	if imageOverride != "" {
		config.Image = string(imageOverride)
	}
	hostConfig := c.GetCreateHostConfig()
	networkConfig := client.GetNetworkConfig(c)
	macAddress, err := client.configuredMacAddress(bg, c)
	if err != nil {
		log.WithError(err).Warnf("Could not find out whether %s has a fixed MAC address. If it had one, it gets a new one.", c.Name())
	}
	endpointMacAddress := macAddress
	if versions.LessThan(client.api.ClientVersion(), endpointMacAPIVersion) {
		endpointMacAddress = nil // see createWithMacAddress
	}
	keepConfiguredMacAddress(networkConfig.EndpointsConfig, endpointMacAddress)

	// Older engines accept only one network when creating a container, so the
	// rest are connected afterwards.
	// see: https://github.com/docker/docker/issues/29265
	firstNetwork, ownsFirst := primaryNetwork(hostConfig.NetworkMode, networkConfig.EndpointsConfig)
	firstNetworkConfig := &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{}}
	if ep, ok := networkConfig.EndpointsConfig[firstNetwork]; ok {
		firstNetworkConfig.EndpointsConfig[firstNetwork] = ep
	}

	name := c.Name()

	log.Infof("Creating %s", name)

	createdContainer, err := client.create(bg, sdkClient.ContainerCreateOptions{
		Config:           config,
		HostConfig:       hostConfig,
		NetworkingConfig: firstNetworkConfig,
		Name:             strings.TrimPrefix(name, "/"),
	}, macAddress)
	if err != nil {
		return "", err
	}
	createdContainerID := t.ContainerID(createdContainer)

	if !hostConfig.NetworkMode.IsHost() {
		if !ownsFirst && firstNetwork != "" {
			if _, err := client.api.NetworkDisconnect(bg, firstNetwork,
				sdkClient.NetworkDisconnectOptions{Container: createdContainer, Force: true}); err != nil {
				return createdContainerID, err
			}
		}

		for k, v := range networkConfig.EndpointsConfig {
			if ownsFirst && k == firstNetwork {
				continue
			}
			if _, err := client.api.NetworkConnect(bg, k,
				sdkClient.NetworkConnectOptions{Container: createdContainer, EndpointConfig: v}); err != nil {
				return createdContainerID, err
			}
		}
	}

	if !c.IsRunning() && !client.ReviveStopped {
		return createdContainerID, nil
	}

	return createdContainerID, client.doStartContainer(bg, c, createdContainer)

}

func (client dockerClient) doStartContainer(bg context.Context, c t.Container, id string) error {
	name := c.Name()

	log.Debugf("Starting container %s (%s)", name, t.ContainerID(id).ShortID())
	_, err := client.api.ContainerStart(bg, id, sdkClient.ContainerStartOptions{})
	if err != nil {
		return err
	}
	return nil
}

func (client dockerClient) RenameContainer(c t.Container, newName string) error {
	bg := context.Background()
	log.Debugf("Renaming container %s (%s) to %s", c.Name(), c.ID().ShortID(), newName)
	_, err := client.api.ContainerRename(bg, string(c.ID()), sdkClient.ContainerRenameOptions{NewName: newName})
	return err
}

// GetContainerHealth inspects the container and reports its current run state and
// Docker health status. HealthState.Status is empty when the image defines no
// HEALTHCHECK.
func (client dockerClient) GetContainerHealth(id t.ContainerID) (t.HealthState, error) {
	info, err := client.inspect(context.Background(), string(id))
	if err != nil {
		return t.HealthState{}, err
	}

	hs := t.HealthState{}
	if info.State != nil {
		hs.Running = info.State.Running
		hs.Restarting = info.State.Restarting
		hs.ExitCode = info.State.ExitCode
		if info.State.Health != nil {
			if status := info.State.Health.Status; status != container.NoHealthcheck {
				hs.Status = string(status)
			}
		}
	}
	return hs, nil
}

func (client dockerClient) IsContainerStale(container t.Container, params t.UpdateParams) (stale bool, latestImage t.ImageID, err error) {
	ctx := context.Background()

	if container.IsNoPull(params) {
		log.Debugf("Skipping image pull.")
	} else if err := client.PullImage(ctx, container); err != nil {
		return false, container.SafeImageID(), err
	}

	return client.HasNewImage(ctx, container)
}

func (client dockerClient) HasNewImage(ctx context.Context, container t.Container) (hasNew bool, latestImage t.ImageID, err error) {
	currentImageID := t.ImageID(container.ContainerInfo().Image)
	imageName := container.ImageName()

	newImageInfo, err := client.api.ImageInspect(ctx, imageName)
	if err != nil {
		return false, currentImageID, err
	}

	newImageID := t.ImageID(newImageInfo.ID)
	if newImageID == currentImageID {
		log.Debugf("No new images found for %s", container.Name())
		return false, currentImageID, nil
	}

	log.Infof("Found new %s image (%s)", imageName, newImageID.ShortID())
	return true, newImageID, nil
}

// PullImage pulls the latest image for the supplied container, optionally skipping if it's digest can be confirmed
// to match the one that the registry reports via a HEAD request
func (client dockerClient) PullImage(ctx context.Context, container t.Container) error {
	containerName := container.Name()
	imageName := container.ImageName()

	fields := log.Fields{
		"image":     imageName,
		"container": containerName,
	}

	if strings.HasPrefix(imageName, "sha256:") {
		return fmt.Errorf("container uses a pinned image, and cannot be updated by watchtower")
	}

	log.WithFields(fields).Debugf("Trying to load authentication credentials.")
	opts, err := registry.GetPullOptions(imageName)
	if err != nil {
		log.Debugf("Error loading authentication credentials %s", err)
		return err
	}
	if opts.RegistryAuth != "" {
		log.Debug("Credentials loaded")
	}

	log.WithFields(fields).Debugf("Checking if pull is needed")

	if match, err := digest.CompareDigest(container, opts.RegistryAuth); err != nil {
		headLevel := log.DebugLevel
		if client.WarnOnHeadPullFailed(container) {
			headLevel = log.WarnLevel
		}
		log.WithFields(fields).Logf(headLevel, "Could not do a head request for %q, falling back to regular pull.", imageName)
		log.WithFields(fields).Log(headLevel, "Reason: ", err)
	} else if match {
		log.Debug("No pull needed. Skipping image.")
		return nil
	} else {
		log.Debug("Digests did not match, doing a pull.")
	}

	log.WithFields(fields).Debugf("Pulling image")

	response, err := client.api.ImagePull(ctx, imageName, opts)
	if err != nil {
		log.Debugf("Error pulling image %s, %s", imageName, err)
		return err
	}

	defer response.Close()
	// The pull is aborted unless the response is read. A pull that fails halfway
	// reports it there.
	if err = response.Wait(ctx); err != nil {
		log.Error(err)
		return err
	}
	return nil
}

func (client dockerClient) RemoveImageByID(id t.ImageID) error {
	log.Infof("Removing image %s", id.ShortID())

	items, err := client.api.ImageRemove(
		context.Background(),
		string(id),
		sdkClient.ImageRemoveOptions{
			Force: true,
		})

	if log.IsLevelEnabled(log.DebugLevel) {
		deleted := strings.Builder{}
		untagged := strings.Builder{}
		for _, item := range items.Items {
			if item.Deleted != "" {
				if deleted.Len() > 0 {
					deleted.WriteString(`, `)
				}
				deleted.WriteString(t.ImageID(item.Deleted).ShortID())
			}
			if item.Untagged != "" {
				if untagged.Len() > 0 {
					untagged.WriteString(`, `)
				}
				untagged.WriteString(t.ImageID(item.Untagged).ShortID())
			}
		}
		fields := log.Fields{`deleted`: deleted.String(), `untagged`: untagged.String()}
		log.WithFields(fields).Debug("Image removal completed")
	}

	return err
}

// maxHookOutput is how much of a command's output is kept.
const maxHookOutput = 1 << 20

// hookTimeoutUnit is shortened in tests.
var hookTimeoutUnit = time.Minute

func (client dockerClient) ExecuteCommand(containerID t.ContainerID, command string, timeout int) (SkipUpdate bool, err error) {
	bg := context.Background()
	clog := log.WithField("containerID", containerID)

	// Create the exec
	exec, err := client.api.ExecCreate(bg, string(containerID), sdkClient.ExecCreateOptions{
		TTY:          true,
		AttachStdout: true,
		AttachStderr: true,
		Cmd:          []string{"sh", "-c", command},
	})
	if err != nil {
		return false, err
	}

	// Attaching also starts the exec. Reading returns when the command is done.
	response, err := client.api.ExecAttach(bg, exec.ID, sdkClient.ExecAttachOptions{TTY: true})
	if err != nil {
		return false, err
	}
	defer response.Close()

	// The timeout has to end the reading too, or a command that never ends would
	// hold up every update. The engine can't stop the command itself.
	timedOut := make(chan struct{})
	if timeout > 0 {
		timer := time.AfterFunc(time.Duration(timeout)*hookTimeoutUnit, func() {
			close(timedOut)
			response.Close()
		})
		defer timer.Stop()
	}

	var writer bytes.Buffer
	_, err = io.CopyN(&writer, response.Reader, maxHookOutput)
	if err == nil {
		_, err = io.Copy(io.Discard, response.Reader)
	}
	select {
	case <-timedOut:
		return true, fmt.Errorf("the command was still running after %d minute(s)", timeout)
	default:
	}
	if err != nil && !errors.Is(err, io.EOF) {
		clog.Error(err)
	}
	output := strings.TrimSpace(writer.String())

	// Inspect the exec to get the exit code and print a message if the
	// exit code is not success.
	skipUpdate, err := client.waitForExecOrTimeout(bg, exec.ID, output, timeout)
	if err != nil {
		return true, err
	}

	return skipUpdate, nil
}

func (client dockerClient) waitForExecOrTimeout(bg context.Context, ID string, execOutput string, timeout int) (SkipUpdate bool, err error) {
	const ExTempFail = 75
	var ctx context.Context
	var cancel context.CancelFunc

	if timeout > 0 {
		ctx, cancel = context.WithTimeout(bg, time.Duration(timeout)*time.Minute)
		defer cancel()
	} else {
		ctx = bg
	}

	for {
		execInspect, err := client.api.ExecInspect(ctx, ID, sdkClient.ExecInspectOptions{})

		//goland:noinspection GoNilness
		log.WithFields(log.Fields{
			"exit-code":    execInspect.ExitCode,
			"exec-id":      execInspect.ID,
			"running":      execInspect.Running,
			"container-id": execInspect.ContainerID,
		}).Debug("Awaiting timeout or completion")

		if err != nil {
			return false, err
		}
		if execInspect.Running {
			time.Sleep(1 * time.Second)
			continue
		}
		if len(execOutput) > 0 {
			log.Infof("Command output:\n%v", execOutput)
		}

		if execInspect.ExitCode == ExTempFail {
			return true, nil
		}

		if execInspect.ExitCode > 0 {
			return false, fmt.Errorf("command exited with code %v  %s", execInspect.ExitCode, execOutput)
		}
		break
	}
	return false, nil
}

func (client dockerClient) waitForStopOrTimeout(c t.Container, waitTime time.Duration) error {
	bg := context.Background()
	timeout := time.After(waitTime)

	for {
		select {
		case <-timeout:
			return nil
		default:
			if ci, err := client.inspect(bg, string(c.ID())); err != nil {
				return err
			} else if !ci.State.Running {
				return nil
			}
		}
		time.Sleep(1 * time.Second)
	}
}
