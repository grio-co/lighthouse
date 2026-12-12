package probe

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grio-co/lighthouse/v2/pkg/execx"
)

func TestParseRejectsUnusableAddresses(t *testing.T) {
	for _, s := range []string{"", "10.0.0.1:80", "ftp://host", "http://", "tcp://host", "tcp://:80"} {
		_, err := Parse(s)
		assert.Error(t, err, s)
	}
}

func TestHTTPProbeStatus(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://127.0.0.1:1/login")
		w.WriteHeader(status)
	}))
	defer server.Close()
	p, err := Parse(server.URL)
	require.NoError(t, err)

	for s, healthy := range map[int]bool{200: true, 204: true, 302: true, 404: false, 503: false} {
		status = s
		assert.Equal(t, healthy, p.Once(context.Background()) == nil, "status %d", s)
	}
}

func TestTCPProbe(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	p, err := Parse("tcp://" + listener.Addr().String())
	require.NoError(t, err)

	assert.NoError(t, p.Once(context.Background()))
	listener.Close()
	assert.Error(t, p.Once(context.Background()))
}

func TestSetFor(t *testing.T) {
	set, err := ParseSet([]string{"Web=http://a/?x=1", "ct:10*=tcp://b:1", "db=tcp://c:1"})
	require.NoError(t, err)

	assert.Len(t, set.For("web", "101", "ct:101"), 2)
	assert.Equal(t, "http://a/?x=1", set.For("web")[0].String())
	assert.Empty(t, set.For("other", ""))

	for _, bad := range []string{"http://a", "=http://a", "web=", "[=http://a"} {
		_, err := ParseSet([]string{bad})
		assert.Error(t, err, bad)
	}
}

// systemWith returns a system whose failed units are given by a function.
func systemWith(units func() string) execx.Runner {
	return execx.Func(func(context.Context, string, ...string) (execx.Result, error) {
		return execx.Result{Stdout: units()}, nil
	})
}

func TestHealthWaitsForRecovery(t *testing.T) {
	failures := 5
	h := &Health{Timeout: time.Second, Settle: 5 * time.Millisecond, Interval: time.Millisecond}
	h.Runner = systemWith(func() string { return "" })
	require.NoError(t, h.Before(context.Background()))

	h.Runner = systemWith(func() string {
		if failures > 0 {
			failures--
			return "app.service loaded failed failed App\n"
		}
		return ""
	})
	assert.NoError(t, h.After(context.Background()))
	assert.Zero(t, failures)
}

func TestHealthCatchesLateCrash(t *testing.T) {
	// Healthy at first, and down for good after a few checks.
	checks := 0
	h := &Health{Timeout: 50 * time.Millisecond, Settle: 30 * time.Millisecond, Interval: time.Millisecond}
	h.Runner = systemWith(func() string {
		if checks++; checks > 5 {
			return "app.service loaded failed failed App\n"
		}
		return ""
	})
	require.NoError(t, h.Before(context.Background()))
	assert.ErrorContains(t, h.After(context.Background()), "app.service")
}
