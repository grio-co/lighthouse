package types

import "errors"

// ErrRolledBack is wrapped by the error of a container whose update was undone,
// so that the container runs its previous image again.
var ErrRolledBack = errors.New("rolled back")

// Report contains reports for all the containers processed during a session
type Report interface {
	Scanned() []ContainerReport
	Updated() []ContainerReport
	Failed() []ContainerReport
	Skipped() []ContainerReport
	Stale() []ContainerReport
	Fresh() []ContainerReport
	All() []ContainerReport
}

// ContainerReport represents a container that was included in watchtower session
type ContainerReport interface {
	ID() ContainerID
	Name() string
	CurrentImageID() ImageID
	LatestImageID() ImageID
	ImageName() string
	Error() string
	State() string
	// RolledBack reports whether a failed update was undone.
	RolledBack() bool
}
