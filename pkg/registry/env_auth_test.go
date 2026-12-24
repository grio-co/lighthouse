package registry

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnvCredentialsGoToOneRegistryOnly(t *testing.T) {
	t.Setenv("REPO_USER", "user")
	t.Setenv("REPO_PASS", "pass")
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	for _, tc := range []struct {
		host, image string
		sent        bool
	}{
		{"", "nginx", true},
		{"", "docker.io/me/app:1", true},
		{"", "ghcr.io/me/app", false},
		{"docker.io", "me/app", true},
		{"ghcr.io", "ghcr.io/me/app", true},
		{"https://GHCR.io/", "ghcr.io/me/app", true},
		{"ghcr.io", "nginx", false},
		{"ghcr.io", "ghcr.io.evil.example/app", false},
		{"nas.lan:5000", "nas.lan:5000/app", true},
		{"nas.lan:5000", "nas.lan/app", false},
	} {
		t.Setenv("REPO_HOST", tc.host)
		auth, err := EncodedAuth(tc.image)
		assert.NoError(t, err, tc.image)
		assert.Equal(t, tc.sent, auth != "", "REPO_HOST=%q, %s", tc.host, tc.image)
	}
}
