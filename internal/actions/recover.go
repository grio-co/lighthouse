package actions

import (
	"github.com/grio-co/lighthouse/v2/pkg/container"
	"github.com/grio-co/lighthouse/v2/pkg/filters"
	"github.com/grio-co/lighthouse/v2/pkg/types"

	log "github.com/sirupsen/logrus"
)

// RecoverInterrupted brings back containers that an interrupted update left
// stopped. Failures are logged, as they shouldn't keep Lighthouse from running.
//
// inContainer says whether this process is itself a Lighthouse container. If
// another one runs in the same scope, it may be in the middle of an update, so
// nothing is done.
func RecoverInterrupted(client container.Client, filter types.Filter, scope string, inContainer bool) {
	instanceFilter := types.Filter(filters.WatchtowerContainersFilter)
	if scope != "" {
		instanceFilter = filters.FilterByScope(scope, instanceFilter)
	}
	instances, err := client.ListContainers(instanceFilter)
	if err != nil {
		log.WithError(err).Warn("Could not look for interrupted updates")
		return
	}
	others := 0
	for _, c := range instances {
		if c.IsRunning() {
			others++
		}
	}
	if inContainer {
		others--
	}
	if others > 0 {
		log.Debug("Another lighthouse container is running, so not looking for interrupted updates")
		return
	}
	if err := client.RecoverContainers(filter); err != nil {
		log.WithError(err).Error("Could not bring back every container from an interrupted update")
	}
}
