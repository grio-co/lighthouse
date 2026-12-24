package actions

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/grio-co/lighthouse/v2/internal/util"
	"github.com/grio-co/lighthouse/v2/pkg/container"
	"github.com/grio-co/lighthouse/v2/pkg/lifecycle"
	"github.com/grio-co/lighthouse/v2/pkg/session"
	"github.com/grio-co/lighthouse/v2/pkg/sorter"
	"github.com/grio-co/lighthouse/v2/pkg/types"
	log "github.com/sirupsen/logrus"
)

// defaultHealthTimeout is how long a health-gated update waits for an updated
// container to become healthy before rolling back, when no timeout is provided.
const defaultHealthTimeout = 60 * time.Second

// Update looks at the running Docker containers to see if any of the images
// used to start those containers have been updated. If a change is detected in
// any of the images, the associated containers are stopped and restarted with
// the new image.
func Update(client container.Client, params types.UpdateParams) (types.Report, error) {
	log.Debug("Checking containers for updated images")
	progress := &session.Progress{}
	staleCount := 0

	if params.LifecycleHooks {
		lifecycle.ExecutePreChecks(client, params)
	}

	containers, err := client.ListContainers(params.Filter)
	if err != nil {
		return nil, err
	}

	staleCheckFailed := 0
	newestImages := make(map[types.ContainerID]types.ImageID, len(containers))

	for i, targetContainer := range containers {
		stale, newestImage, err := client.IsContainerStale(targetContainer, params)
		shouldUpdate := stale && !params.NoRestart && !targetContainer.IsMonitorOnly(params)
		if err == nil && shouldUpdate {
			err = verifyConfiguration(targetContainer)
		}

		newestImages[targetContainer.ID()] = newestImage
		if rejected, ok := rejectedImages.Load(targetContainer.Name()); ok && err == nil && shouldUpdate && rejected == newestImage {
			err = errRejectedImage
		}

		if err == nil && shouldUpdate {
			err = checkProbeBefore(client, targetContainer)
		}

		if err != nil {
			log.Infof("Unable to update container %q: %v. Proceeding to next.", targetContainer.Name(), err)
			stale = false
			staleCheckFailed++
			progress.AddSkipped(targetContainer, err)
		} else {
			progress.AddScanned(targetContainer, newestImage)
		}
		containers[i].SetStale(stale)

		if stale {
			staleCount++
		}
	}

	containers, err = sorter.SortByDependencies(containers)
	if err != nil {
		return nil, err
	}

	UpdateImplicitRestart(containers)

	var containersToUpdate []types.Container
	for _, c := range containers {
		if !c.IsMonitorOnly(params) {
			containersToUpdate = append(containersToUpdate, c)
			// Leave the others alone: marking one that was skipped would hide
			// why, and report it as up to date.
			if c.ToRestart() {
				progress.MarkForUpdate(c.ID())
			}
		}
	}

	if params.RollingRestart {
		failed := performRollingRestart(containersToUpdate, client, params)
		rememberRejected(containersToUpdate, newestImages, failed)
		progress.UpdateFailed(failed)
	} else {
		failedStop, stoppedImages := stopContainersInReversedOrder(containersToUpdate, client, params)
		progress.UpdateFailed(failedStop)
		failedStart := restartContainersInSortedOrder(containersToUpdate, client, params, stoppedImages)
		rememberRejected(containersToUpdate, newestImages, failedStart)
		progress.UpdateFailed(failedStart)
	}

	if params.LifecycleHooks {
		lifecycle.ExecutePostChecks(client, params)
	}
	return progress.Report(), nil
}

// verifyConfiguration makes sure we have all the necessary information for
// recreating the container.
func verifyConfiguration(c types.Container) error {
	err := c.VerifyConfiguration()
	// If the image information is incomplete and trace logging is enabled, log it for further diagnosis
	if err != nil && log.IsLevelEnabled(log.TraceLevel) {
		imageInfo := c.ImageInfo()
		log.Tracef("Image info: %#v", imageInfo)
		log.Tracef("Container info: %#v", c.ContainerInfo())
		if imageInfo != nil {
			log.Tracef("Image config: %#v", imageInfo.Config)
		}
	}
	return err
}

// checkProbeBefore tries a container's probe before it is updated. One that
// fails already can't tell whether the update works, and every update would be
// rolled back.
func checkProbeBefore(client container.Client, c types.Container) error {
	address := c.Probe()
	if address == "" || isStopped(c) {
		return nil
	}
	if err := client.ProbeContainer(c.ID(), address); err != nil {
		return fmt.Errorf("its probe fails before the update, so the result could not be checked: %w", err)
	}
	return nil
}

func performRollingRestart(containers []types.Container, client container.Client, params types.UpdateParams) map[types.ContainerID]error {
	cleanupImageIDs := make(map[types.ImageID]bool, len(containers))
	failed := make(map[types.ContainerID]error, len(containers))

	for i := len(containers) - 1; i >= 0; i-- {
		if containers[i].ToRestart() {
			err := stopStaleContainer(containers[i], client, params)
			if err != nil {
				failed[containers[i].ID()] = err
			} else {
				if err := restartStaleContainer(containers[i], client, params); err != nil {
					failed[containers[i].ID()] = err
				} else if containers[i].IsStale() {
					// Only add (previously) stale containers' images to cleanup
					cleanupImageIDs[containers[i].ImageID()] = true
				}
			}
		}
	}

	if params.Cleanup {
		cleanupImages(client, cleanupImageIDs)
	}
	return failed
}

func stopContainersInReversedOrder(containers []types.Container, client container.Client, params types.UpdateParams) (failed map[types.ContainerID]error, stopped map[types.ImageID]bool) {
	failed = make(map[types.ContainerID]error, len(containers))
	stopped = make(map[types.ImageID]bool, len(containers))
	for i := len(containers) - 1; i >= 0; i-- {
		if err := stopStaleContainer(containers[i], client, params); err != nil {
			failed[containers[i].ID()] = err
		} else {
			// NOTE: If a container is restarted due to a dependency this might be empty
			stopped[containers[i].SafeImageID()] = true
		}

	}
	return
}

func stopStaleContainer(container types.Container, client container.Client, params types.UpdateParams) error {
	if container.IsWatchtower() {
		log.Debugf("This is the lighthouse container %s", container.Name())
		return nil
	}

	if !container.ToRestart() {
		return nil
	}

	// Perform an additional check here to prevent us from stopping a linked container we cannot restart
	if container.IsLinkedToRestarting() {
		if err := container.VerifyConfiguration(); err != nil {
			return err
		}
	}

	if params.LifecycleHooks {
		skipUpdate, err := lifecycle.ExecutePreUpdateCommand(client, container)
		if err != nil {
			log.Error(err)
			log.Info("Skipping container as the pre-update command failed")
			return err
		}
		if skipUpdate {
			log.Debug("Skipping container as the pre-update command returned exit code 75 (EX_TEMPFAIL)")
			return errors.New("skipping container as the pre-update command returned exit code 75 (EX_TEMPFAIL)")
		}
	}

	stop := client.SetAsideContainer
	if params.NoRestart {
		// Nothing will replace the container, so there is no reason to keep it.
		stop = client.StopContainer
	}
	if err := stop(container, params.Timeout); err != nil {
		log.Error(err)
		return err
	}
	return nil
}

func restartContainersInSortedOrder(containers []types.Container, client container.Client, params types.UpdateParams, stoppedImages map[types.ImageID]bool) map[types.ContainerID]error {
	cleanupImageIDs := make(map[types.ImageID]bool, len(containers))
	failed := make(map[types.ContainerID]error, len(containers))

	for _, c := range containers {
		if !c.ToRestart() {
			continue
		}
		if stoppedImages[c.SafeImageID()] {
			if err := restartStaleContainer(c, client, params); err != nil {
				failed[c.ID()] = err
			} else if c.IsStale() {
				// Only add (previously) stale containers' images to cleanup
				cleanupImageIDs[c.ImageID()] = true
			}
		}
	}

	if params.Cleanup {
		cleanupImages(client, cleanupImageIDs)
	}

	return failed
}

func cleanupImages(client container.Client, imageIDs map[types.ImageID]bool) {
	for imageID := range imageIDs {
		if imageID == "" {
			continue
		}
		if err := client.RemoveImageByID(imageID); err != nil {
			log.Error(err)
		}
	}
}

func restartStaleContainer(container types.Container, client container.Client, params types.UpdateParams) error {
	// Since we can't shutdown a lighthouse container immediately, we need to
	// start the new one while the old one is still running. This prevents us
	// from re-using the same container name so we first rename the current
	// instance so that the new one can adopt the old name.
	if container.IsWatchtower() {
		if err := client.RenameContainer(container, util.RandName()); err != nil {
			log.Error(err)
			return nil
		}
	}

	if params.NoRestart {
		return nil
	}

	newContainerID, err := client.StartContainer(container)
	if err != nil {
		log.Error(err)
		return restorePrevious(client, container, newContainerID, fmt.Errorf("could not be started after update: %w", err))
	}
	if container.ToRestart() && params.LifecycleHooks {
		lifecycle.ExecutePostUpdateCommand(client, newContainerID)
	}

	// The lighthouse container can't supervise its own replacement. The new
	// instance removes the old one when it starts.
	if container.IsWatchtower() {
		return nil
	}

	// Health-gated rollback: if an updated container fails to come up healthy,
	// bring the previous one back so a bad release can't take a service down.
	// A probe on the container asks for this by itself.
	if (params.HealthGated || container.Probe() != "") && container.IsStale() && !staysStopped(client, container, newContainerID) {
		if err := verifyUpdated(client, container, newContainerID, params.HealthTimeout); err != nil {
			return restorePrevious(client, container, newContainerID, err)
		}
	}

	if err := client.DiscardContainer(container); err != nil {
		log.WithError(err).Warnf("Updated %s, but could not remove the previous container", container.Name())
	}
	return nil
}

// isStopped reports whether the container wasn't running before the update.
func isStopped(c types.Container) bool {
	info := c.ContainerInfo()
	return info != nil && info.State != nil && !info.State.Running
}

// staysStopped reports whether a container that wasn't running was updated
// without starting it. There is nothing to check then.
func staysStopped(client container.Client, previous types.Container, id types.ContainerID) bool {
	if !isStopped(previous) {
		return false
	}
	hs, err := client.GetContainerHealth(id)
	return err == nil && !hs.Running && !hs.Restarting
}

// verifyUpdated waits for an updated container to work. The error wraps
// errUnhealthy and says what is wrong.
func verifyUpdated(client container.Client, c types.Container, id types.ContainerID, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = defaultHealthTimeout
	}
	if c.Probe() != "" {
		return waitForProbe(client, id, c.Probe(), timeout)
	}
	if !waitForContainerHealth(client, id, timeout) {
		return errUnhealthy
	}
	return nil
}

var (
	// probeInterval is the pause between two attempts of a probe.
	probeInterval = 2 * time.Second
	// probeSettle is how long a probe has to keep passing, to catch a service
	// that starts and then crashes.
	probeSettle = 10 * time.Second
)

// waitForProbe waits for the probe to pass and keep passing, on a container that
// runs and whose HEALTHCHECK, if it has one, passes too.
func waitForProbe(client container.Client, id types.ContainerID, address string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var passingSince time.Time
	for {
		err := checkWithProbe(client, id, address)
		now := time.Now()
		switch {
		case err != nil && now.After(deadline):
			return fmt.Errorf("%w (%w)", errUnhealthy, err)
		case err != nil:
			passingSince = time.Time{}
		case passingSince.IsZero():
			passingSince = now
		case now.Sub(passingSince) >= probeSettle:
			return nil
		}
		time.Sleep(probeInterval)
	}
}

func checkWithProbe(client container.Client, id types.ContainerID, address string) error {
	hs, err := client.GetContainerHealth(id)
	switch {
	case err != nil:
		return err
	case !hs.Running || hs.Restarting:
		return errors.New("it is not running")
	case hs.Status != "" && hs.Status != types.HealthHealthy:
		return fmt.Errorf("its healthcheck says %s", hs.Status)
	}
	return client.ProbeContainer(id, address)
}

// errUnhealthy marks an update that was undone because the new image does not
// work, as opposed to one that failed for a reason that may pass.
var errUnhealthy = errors.New("was unhealthy after update")

// restorePrevious puts the previous container back after a failed update. It
// always returns an error, so that the update is reported as failed and the
// previous image is not cleaned up.
func restorePrevious(client container.Client, c types.Container, replacement types.ContainerID, cause error) error {
	clog := log.WithField("container", c.Name())
	clog.Warnf("The updated container %v; rolling back to the previous one", cause)

	if err := client.RestoreContainer(c, replacement); err != nil {
		clog.WithError(err).Error("Rollback failed, the container needs attention")
		return fmt.Errorf("container %q %w; rolling back failed: %v", c.Name(), cause, err)
	}

	clog.Warnf("Rolled back to the previous image %s", c.SafeImageID().ShortID())
	return fmt.Errorf("container %q %w; rolled back to the previous image %s", c.Name(), cause, c.SafeImageID().ShortID())
}

// rejectedImages remembers, by container name, the image that was last rolled
// back. Without it every scan would stop the service to try the same broken
// image again. It is not persisted: a restart of Lighthouse allows one retry.
var rejectedImages sync.Map

// errRejectedImage explains why an available update is not applied.
var errRejectedImage = errors.New("the newest image was already rolled back; waiting for a newer one")

func rememberRejected(containers []types.Container, newest map[types.ContainerID]types.ImageID, failed map[types.ContainerID]error) {
	for _, c := range containers {
		if errors.Is(failed[c.ID()], errUnhealthy) && newest[c.ID()] != "" {
			rejectedImages.Store(c.Name(), newest[c.ID()])
		}
	}
}

// waitForContainerHealth polls the container until it is healthy, fails, or the
// timeout elapses. For images with a HEALTHCHECK it honours the reported health
// status; for images without one it falls back to "running and not restarting"
// once the timeout has elapsed, which catches crash-looping containers.
func waitForContainerHealth(client container.Client, id types.ContainerID, timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = defaultHealthTimeout
	}
	const interval = 2 * time.Second
	deadline := time.Now().Add(timeout)

	for {
		hs, err := client.GetContainerHealth(id)
		if err != nil {
			log.WithError(err).Debug("Health check inspection failed")
			return false
		}

		switch hs.Status {
		case types.HealthHealthy:
			return true
		case types.HealthUnhealthy:
			return false
		}

		timedOut := !time.Now().Before(deadline)
		if hs.Status == "" {
			// No HEALTHCHECK defined: judge by run state once settled.
			if timedOut {
				return hs.Running && !hs.Restarting
			}
		} else if timedOut {
			// Still "starting" at the deadline -> treat as failed.
			return false
		}

		time.Sleep(interval)
	}
}

// UpdateImplicitRestart iterates through the passed containers, setting the
// `LinkedToRestarting` flag if any of it's linked containers are marked for restart
func UpdateImplicitRestart(containers []types.Container) {

	for ci, c := range containers {
		if c.ToRestart() {
			// The container is already marked for restart, no need to check
			continue
		}

		if link := linkedContainerMarkedForRestart(c.Links(), containers); link != "" {
			log.WithFields(log.Fields{
				"restarting": link,
				"linked":     c.Name(),
			}).Debug("container is linked to restarting")
			// NOTE: To mutate the array, the `c` variable cannot be used as it's a copy
			containers[ci].SetLinkedToRestarting(true)
		}

	}
}

// linkedContainerMarkedForRestart returns the name of the first link that matches a
// container marked for restart
func linkedContainerMarkedForRestart(links []string, containers []types.Container) string {
	for _, linkName := range links {
		for _, candidate := range containers {
			if candidate.Name() == linkName && candidate.ToRestart() {
				return linkName
			}
		}
	}
	return ""
}
