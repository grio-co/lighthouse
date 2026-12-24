package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRegistryAuthIsForOneHost(t *testing.T) {
	const basic = "dXNlcjpwYXNzd29yZA==" // user:password

	a, err := parseRegistryAuth("ghcr.io=" + basic)
	assert.NoError(t, err)
	assert.Equal(t, basic, a.forHost("ghcr.io"))
	assert.Empty(t, a.forHost("evil.example"))

	a, err = parseRegistryAuth("docker.io=" + basic)
	assert.NoError(t, err)
	assert.Equal(t, basic, a.forHost("index.docker.io"))

	a, err = parseRegistryAuth("")
	assert.NoError(t, err)
	assert.Empty(t, a.forHost(""))

	for _, bad := range []string{basic, "ghcr.io", "ghcr.io=", "ghcr.io=nonsense"} {
		_, err := parseRegistryAuth(bad)
		assert.Error(t, err, bad)
	}
}
