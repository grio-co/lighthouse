// Package probe decides whether something still works after an update.
package probe

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// attemptTimeout bounds a single attempt, so that one hanging connection
// doesn't use up the whole time a target has to recover.
const attemptTimeout = 5 * time.Second

// Probe checks a service from where Lighthouse runs.
type Probe struct {
	url *url.URL
}

// Parse reads a probe address: http://host:port/path, https://… or
// tcp://host:port.
func Parse(s string) (*Probe, error) {
	u, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("probe %q: %w", s, err)
	}
	switch u.Scheme {
	case "http", "https":
		if u.Host == "" {
			return nil, fmt.Errorf("probe %q: no host", s)
		}
	case "tcp":
		if u.Hostname() == "" || u.Port() == "" {
			return nil, fmt.Errorf("probe %q: want tcp://host:port", s)
		}
	default:
		return nil, fmt.Errorf("probe %q: want http://, https:// or tcp://", s)
	}
	return &Probe{url: u}, nil
}

func (p *Probe) String() string { return p.url.Redacted() }

// Once makes a single attempt. An HTTP probe passes on any 2xx or 3xx status;
// redirects are not followed, as they often lead to a login page elsewhere.
func (p *Probe) Once(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()

	if p.url.Scheme == "tcp" {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", p.url.Host)
		if err != nil {
			return fmt.Errorf("probe %s: %w", p, err)
		}
		return conn.Close()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.url.String(), nil)
	if err != nil {
		return fmt.Errorf("probe %s: %w", p, err)
	}
	client := &http.Client{
		// A fresh connection each time: a kept-alive one could outlive the
		// service being probed.
		Transport: &http.Transport{DisableKeepAlives: true, Proxy: http.ProxyFromEnvironment},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", p, err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 400 {
		return fmt.Errorf("probe %s: got %s", p, res.Status)
	}
	return nil
}

// Set maps targets to their probes.
type Set []entry

type entry struct {
	pattern string
	probe   *Probe
}

// ParseSet reads TARGET=URL pairs. TARGET is an ID, a name or a glob.
func ParseSet(specs []string) (Set, error) {
	var set Set
	for _, spec := range specs {
		target, address, ok := strings.Cut(spec, "=")
		target = strings.ToLower(strings.TrimSpace(target))
		if !ok || target == "" {
			return nil, fmt.Errorf("probe %q: want TARGET=URL", spec)
		}
		if _, err := path.Match(target, ""); err != nil {
			return nil, fmt.Errorf("probe %q: %w", spec, err)
		}
		p, err := Parse(strings.TrimSpace(address))
		if err != nil {
			return nil, err
		}
		set = append(set, entry{target, p})
	}
	return set, nil
}

// For returns every probe whose target matches one of the given names.
func (s Set) For(names ...string) []*Probe {
	var out []*Probe
	for _, e := range s {
		for _, name := range names {
			if ok, _ := path.Match(e.pattern, strings.ToLower(name)); ok && name != "" {
				out = append(out, e.probe)
				break
			}
		}
	}
	return out
}
