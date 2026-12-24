package flags

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsMissingFile(t *testing.T) {
	assert.True(t, isMissingFile("/run/secrets/token"))
	assert.True(t, isMissingFile(filepath.Join(t.TempDir(), "token")))

	// Random tokens can start with a slash and contain more of them.
	assert.False(t, isMissingFile("/3fQk9+zLw=="))
	assert.False(t, isMissingFile("/3fQk9/zLw=="))
	assert.False(t, isMissingFile("plain"))
	assert.False(t, isMissingFile(""))
	assert.False(t, isMissingFile("slack://token@channel"))
}
