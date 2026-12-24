package container

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIdentityLabelCanBeOverridden(t *testing.T) {
	assert.True(t, ContainsWatchtowerLabel(map[string]string{lighthouseLabel: "true"}))
	assert.True(t, ContainsWatchtowerLabel(map[string]string{watchtowerLabel: "true"}))
	assert.False(t, ContainsWatchtowerLabel(map[string]string{lighthouseLabel: "false", watchtowerLabel: "true"}))
	assert.False(t, ContainsWatchtowerLabel(nil))
}
