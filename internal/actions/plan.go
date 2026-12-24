package actions

import (
	"errors"
	"strings"

	"github.com/grio-co/lighthouse/v2/pkg/container"
	"github.com/grio-co/lighthouse/v2/pkg/sorter"
	"github.com/grio-co/lighthouse/v2/pkg/types"
)

// Action is what an update run would do with a container.
type Action string

const (
	// ActionUpdate replaces the container with one from the newer image.
	ActionUpdate Action = "update"
	// ActionRestart recreates it because of a container it is linked to.
	ActionRestart Action = "restart"
	// ActionNotify only reports the newer image.
	ActionNotify Action = "notify only"
	// ActionNone means there is no newer image.
	ActionNone Action = "up to date"
	// ActionSkip means that it can't be updated.
	ActionSkip Action = "skip"
	// ActionUnknown means that the image has to be downloaded to find out.
	ActionUnknown Action = "unknown"
)

// PlannedAction is what an update run would do with one container, and why.
type PlannedAction struct {
	Name, Image string
	Action      Action
	Detail      string
}

// Plan works out what Update would do. It changes and downloads nothing, and
// doesn't run lifecycle hooks.
func Plan(client container.Client, params types.UpdateParams) ([]PlannedAction, error) {
	if err := CheckForSanity(client, params.Filter, params.RollingRestart); err != nil {
		return nil, err
	}
	containers, err := client.ListContainers(params.Filter)
	if err != nil {
		return nil, err
	}

	problems := map[types.ContainerID]error{}
	for i, c := range containers {
		stale, err := client.LookForUpdate(c, params)
		if err == nil && stale && !params.NoRestart && !c.IsMonitorOnly(params) {
			if err = verifyConfiguration(c); err == nil {
				err = checkProbeBefore(client, c)
			}
		}
		if err != nil {
			problems[c.ID()] = err
		}
		containers[i].SetStale(stale && err == nil)
	}

	if containers, err = sorter.SortByDependencies(containers); err != nil {
		return nil, err
	}
	UpdateImplicitRestart(containers)

	plan := make([]PlannedAction, 0, len(containers))
	for _, c := range containers {
		p := PlannedAction{Name: strings.TrimPrefix(c.Name(), "/"), Image: c.ImageName()}
		p.Action, p.Detail = planOne(c, containers, problems[c.ID()], params)
		plan = append(plan, p)
	}
	return plan, nil
}

func planOne(c types.Container, all []types.Container, problem error, params types.UpdateParams) (Action, string) {
	restarts := c.ToRestart() && !c.IsMonitorOnly(params)
	switch {
	case restarts && !c.IsStale():
		// This happens even if its own image could not be checked.
		detail := "linked to " + strings.TrimPrefix(linkedContainerMarkedForRestart(c.Links(), all), "/") + ", which is updated"
		if err := c.VerifyConfiguration(); err != nil {
			return ActionSkip, err.Error()
		}
		return ActionRestart, detail
	case errors.Is(problem, container.ErrNeedsDownload):
		return ActionUnknown, problem.Error()
	case problem != nil:
		return ActionSkip, problem.Error()
	case !c.IsStale():
		return ActionNone, ""
	case !restarts:
		return ActionNotify, "newer image available; monitor only"
	}

	var notes []string
	switch {
	case c.IsWatchtower():
		notes = append(notes, "this is Lighthouse; no rollback")
	case params.NoRestart:
		notes = append(notes, "stopped and not started again (--no-restart)")
	case isStopped(c):
		notes = append(notes, "container is stopped; not checked after the update")
	case c.Probe() != "":
		notes = append(notes, "rolls back if "+c.Probe()+" stops answering")
	case params.HealthGated:
		notes = append(notes, "rolls back if it isn't healthy")
	default:
		notes = append(notes, "rolls back only if it can't start")
	}
	if params.LifecycleHooks && c.GetLifecyclePreUpdateCommand() != "" {
		notes = append(notes, "its pre-update hook can stop this")
	}
	return ActionUpdate, strings.Join(notes, "; ")
}
