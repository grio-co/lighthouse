package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	ref "github.com/distribution/reference"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func named(t *testing.T) ref.Named {
	t.Helper()
	n, err := ref.ParseNormalizedNamed("registry.example/app")
	require.NoError(t, err)
	return n
}

func TestCredentialsAreNotSentWithoutTLS(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		assert.Empty(t, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"token":"x"}`))
	}))
	defer server.Close()
	challenge := `bearer realm="` + server.URL + `",service="s"`

	_, err := GetBearerHeader(challenge, named(t), "dXNlcjpwYXNz")
	assert.ErrorContains(t, err, "https")
	assert.Zero(t, requests)

	header, err := GetBearerHeader(challenge, named(t), "")
	assert.NoError(t, err, "anonymous access still works")
	assert.Equal(t, "Bearer x", header)
}

func TestMalformedRealmIsAnError(t *testing.T) {
	_, err := GetAuthURL(`bearer realm="https://%zz",service="s"`, named(t))
	assert.ErrorContains(t, err, "realm")
}

func TestSilentRegistryTimesOut(t *testing.T) {
	assert.NotZero(t, client.Timeout)
	old := client.Timeout
	client.Timeout = 50 * time.Millisecond
	defer func() { client.Timeout = old }()

	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer server.Close()
	defer close(stop)

	_, err := GetBearerHeader(`bearer realm="`+server.URL+`",service="s"`, named(t), "")
	assert.Error(t, err)
}
