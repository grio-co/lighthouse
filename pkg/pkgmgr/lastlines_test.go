package pkgmgr

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLastLinesKeepsTheReason(t *testing.T) {
	noise := strings.Repeat("perl: warning: Setting locale failed.\n", 50)
	got := lastLines(noise+"install script failed\nE: Sub-process /usr/bin/dpkg returned an error code (1)\n", 100)
	assert.Equal(t, "install script failed\nE: Sub-process /usr/bin/dpkg returned an error code (1)", got)
	assert.Equal(t, "short", lastLines(" short\n", 100))
}
