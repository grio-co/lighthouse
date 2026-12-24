package mocks

import (
	"errors"
	"fmt"
	"time"

	t "github.com/grio-co/lighthouse/v2/pkg/types"
)

// MockClient is a mock that passes as a watchtower Client
type MockClient struct {
	TestData      *TestData
	pullImages    bool
	removeVolumes bool
}

// TestData is the data used to perform the test
type TestData struct {
	TriedToRemoveImageCount int
	NameOfContainerToKeep   string
	Containers              []t.Container
	Staleness               map[string]bool
	// LookErrors are returned by LookForUpdate, by container name.
	LookErrors map[string]error
	// Health is returned by GetContainerHealth, letting tests drive the
	// health-gated rollback path.
	Health t.HealthState
	// NewestImage is the image ID IsContainerStale reports as available.
	NewestImage t.ImageID
	// ProbeResults are returned by ProbeContainer in turn; the last one stays.
	ProbeResults []error
	// StartError is returned by StartContainer.
	StartError error
	// RolledBackCount counts RestoreContainer calls (i.e. rollbacks).
	RolledBackCount int
	// SetAsideCount and DiscardedCount count the calls for previous containers.
	SetAsideCount  int
	DiscardedCount int
	// RecoverCount counts RecoverContainers calls.
	RecoverCount int
}

// TriedToRemoveImage is a test helper function to check whether RemoveImageByID has been called
func (testdata *TestData) TriedToRemoveImage() bool {
	return testdata.TriedToRemoveImageCount > 0
}

// CreateMockClient creates a mock watchtower Client for usage in tests
func CreateMockClient(data *TestData, pullImages bool, removeVolumes bool) MockClient {
	return MockClient{
		data,
		pullImages,
		removeVolumes,
	}
}

// ListContainers is a mock method returning the provided container testdata
func (client MockClient) ListContainers(_ t.Filter) ([]t.Container, error) {
	return client.TestData.Containers, nil
}

// StopContainer is a mock method
func (client MockClient) StopContainer(c t.Container, _ time.Duration) error {
	if c.Name() == client.TestData.NameOfContainerToKeep {
		return errors.New("tried to stop the instance we want to keep")
	}
	return nil
}

// StartContainer is a mock method
func (client MockClient) StartContainer(_ t.Container) (t.ContainerID, error) {
	return "", client.TestData.StartError
}

// SetAsideContainer is a mock method
func (client MockClient) SetAsideContainer(_ t.Container, _ time.Duration) error {
	client.TestData.SetAsideCount++
	return nil
}

// RestoreContainer is a mock method that records rollback invocations
func (client MockClient) RestoreContainer(_ t.Container, _ t.ContainerID) error {
	client.TestData.RolledBackCount++
	return nil
}

// DiscardContainer is a mock method
func (client MockClient) DiscardContainer(_ t.Container) error {
	client.TestData.DiscardedCount++
	return nil
}

// RecoverContainers is a mock method that counts its calls
func (client MockClient) RecoverContainers(_ t.Filter) error {
	client.TestData.RecoverCount++
	return nil
}

// GetContainerHealth is a mock method returning the health configured in TestData
func (client MockClient) GetContainerHealth(_ t.ContainerID) (t.HealthState, error) {
	return client.TestData.Health, nil
}

// ProbeContainer is a mock method returning the next of the ProbeResults
func (client MockClient) ProbeContainer(_ t.ContainerID, _ string) error {
	results := client.TestData.ProbeResults
	if len(results) == 0 {
		return nil
	}
	if len(results) > 1 {
		client.TestData.ProbeResults = results[1:]
	}
	return results[0]
}

// RenameContainer is a mock method
func (client MockClient) RenameContainer(_ t.Container, _ string) error {
	return nil
}

// RemoveImageByID increments the TriedToRemoveImageCount on being called
func (client MockClient) RemoveImageByID(_ t.ImageID) error {
	client.TestData.TriedToRemoveImageCount++
	return nil
}

// GetContainer is a mock method
func (client MockClient) GetContainer(_ t.ContainerID) (t.Container, error) {
	return client.TestData.Containers[0], nil
}

// ExecuteCommand is a mock method
func (client MockClient) ExecuteCommand(_ t.ContainerID, command string, _ int) (SkipUpdate bool, err error) {
	switch command {
	case "/PreUpdateReturn0.sh":
		return false, nil
	case "/PreUpdateReturn1.sh":
		return false, fmt.Errorf("command exited with code 1")
	case "/PreUpdateReturn75.sh":
		return true, nil
	default:
		return false, nil
	}
}

// IsContainerStale is true if not explicitly stated in TestData for the mock client
func (client MockClient) IsContainerStale(cont t.Container, params t.UpdateParams) (bool, t.ImageID, error) {
	stale, found := client.TestData.Staleness[cont.Name()]
	if !found {
		stale = true
	}
	return stale, client.TestData.NewestImage, nil
}

// LookForUpdate is a mock method returning the LookError or Staleness of the container
func (client MockClient) LookForUpdate(cont t.Container, params t.UpdateParams) (bool, error) {
	if err := client.TestData.LookErrors[cont.Name()]; err != nil {
		return false, err
	}
	stale, _, err := client.IsContainerStale(cont, params)
	return stale, err
}

// WarnOnHeadPullFailed is always true for the mock client
func (client MockClient) WarnOnHeadPullFailed(_ t.Container) bool {
	return true
}
