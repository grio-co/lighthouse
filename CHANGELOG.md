# Changelog

All notable changes to Lighthouse are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Lighthouse is a maintained fork of [containrrr/watchtower](https://github.com/containrrr/watchtower).
Version 1.0.1 is the first Lighthouse release and represents the cumulative work
of taking the torch from the (no-longer-maintained) Watchtower project: security
hardening, a full rebrand, modernization, and a new health-gated rollback
feature — all while staying drop-in compatible with existing Watchtower setups.

## [2.0.0] - Unreleased

Lighthouse now looks after a whole Proxmox and Docker homelab, and an update that breaks a container or guest is undone.

### Before you upgrade

- **The image is `ghcr.io/grio-co/lighthouse`.** The project moved from `grioghar` to `grio-co`.
- **`REPO_USER` and `REPO_PASS` are only sent to Docker Hub.** For another registry, also set `REPO_HOST`, such
  as `ghcr.io`. Before, every registry received them.
- **Lighthouse doesn't start** if the file of a secret is missing, or if only one of `--tls-cert` and
  `--tls-key` is set. Before, it used the path as the secret, or ran without TLS.
- **`--api-version` has no default any more.** Remove `DOCKER_API_VERSION` if you set it to make Docker 29 work.
- The Go module is `github.com/grio-co/lighthouse/v2`.

All `WATCHTOWER_*` variables and `com.centurylinklabs.watchtower.*` labels keep working. See
[Coming from Watchtower](docs/migration.md).

### Added

- **Proxmox guests, nodes and other Linux hosts.** `lighthouse agent` finds outdated packages in LXC guests, on
  the node and in containers, with apt, dnf, yum, apk, zypper or pacman. It changes nothing without `--apply`
  and never reboots a machine. `lighthouse proxmox` also compares guests made from OCI images with their registry.
- **LXC guests are rolled back.** Lighthouse takes a snapshot before it updates a guest, and goes back to it if the
  update fails, a service stops working or an address given with `--probe` doesn't answer. Nodes and hosts are
  never rolled back.
- **`lighthouse.probe`**, a label with an HTTP or TCP address that has to answer after an update. If it
  doesn't, the previous container comes back.
- **`--dry-run`** shows what an update would do with each container, without downloading anything.
- **`--update-window`** installs updates only at the times you choose. Checking and notifying go on.
- **Notifications from the agent**, one per run, and only if there is something to tell.
- **Images for amd64, arm64 and armv7**, signed and with a list of their contents. The `-agent` images include
  an SSH client, for Proxmox.
- `--apply-timeout`, so that a slow package upgrade isn't cut off halfway.
- New documentation: quick start, migration, Proxmox and a threat model.

### Changed

- **The old container is kept until the new one works**, also without `--health-gated`. If the new one can't be
  created or started, the old one comes back.
- **An update that was undone isn't tried again** until there is a newer image or Lighthouse restarts.
- **Docker 24 to 29 and Podman 5** are tested for every change. The API version is agreed on with the engine.
- Lighthouse uses the maintained Docker client, `github.com/moby/moby/client`, and is built with Go 1.27.

### Fixed

- An update could remove a container and then fail to create the new one, so that nothing was left running.
- A container stayed down if Lighthouse was stopped in the middle of an update. The next start brings it back.
- A configured MAC address was lost in an update. On Podman it still is.
- Lifecycle hooks didn't work on Podman, and one that never ended blocked all other updates.
- Signing out of the web console didn't work.
- Lighthouse crashed when Docker couldn't be reached.

### Security

- Registry credentials go to one registry, and only over https.
- The path of a missing secret file no longer becomes the API token.
- Tokens in notification addresses no longer reach the log when sending fails.
- A registry can no longer crash Lighthouse, or block it by not answering.
- Web sessions end when the API token changes. The console can't be shown inside another page.
- `lighthouse=false` keeps an image that claims to be Lighthouse from replacing it.

## [1.2.0] - 2026-06-13

The web administration interface — a dashboard and control console, **API-driven
underneath**. Opt-in (`--web`, off by default) so existing deployments are unchanged.

### Added
- **Web administration interface** (`--web`). A server-rendered dashboard (Go
  templates + htmx, all assets embedded) showing watched containers,
  daemon/schedule status, recent scan history and a live log. Sign in with the
  existing `--http-api-token` (exchanged for a signed, httpOnly session cookie via
  `--session-secret`); binds to `--web-address` (default `:8080`).
- **JSON API** (`/api/v1`, session-cookie or bearer auth): `status`, `containers`,
  `sessions`, `sessions/{id}`, `config` (secrets redacted), `settings` (GET/POST),
  `scan`, `containers/{id}/update`, and an SSE `events` stream for live progress.
- **Runtime control console.** Update behavior (cleanup, monitor-only, no-restart,
  no-pull, lifecycle-hooks, rolling-restart, health-gated, health-timeout) is
  editable from the dashboard and applied to the next scan, optionally persisted
  across restarts via `--config-file`.
- **Optional TLS** for the UI/API via `--tls-cert` / `--tls-key`.

### Security
- CSRF double-submit protection on cookie-authenticated state-changing requests
  (bearer clients exempt); per-IP login rate limiting; the live-log stream is gated
  to info level and above so trace-level credentials never reach the browser.

## [1.0.1] - 2026-06-10

### Added
- **Health-gated updates with rollback.** With `--health-gated`
  (`WATCHTOWER_HEALTH_GATED` / `LIGHTHOUSE_HEALTH_GATED`), Lighthouse waits up to
  `--health-timeout` (default `60s`) for an updated container to report a healthy
  Docker `HEALTHCHECK` — or, for images without one, to stay running without
  crash-looping. If it doesn't become healthy, the container is stopped and
  **recreated from the previous image**, and the update is reported as failed so
  the previous image is preserved. Protects services from bad releases.
- **Root `Dockerfile`** so `docker build https://github.com/grioghar/lighthouse.git`
  and a Compose `build:` stanza pointing at the repo work without specifying a
  Dockerfile path.
- **`LIGHTHOUSE_*` environment variables** and **`lighthouse.*` container labels**
  as the new canonical names, with the legacy `WATCHTOWER_*` variables and
  `com.centurylinklabs.watchtower.*` labels honoured as fallbacks (the new form
  wins when both are set).
- **`NOTICE.md`** and README attribution crediting the original Watchtower
  authors and CenturyLink Labs.
- New monogram-badge **logo** and favicons.

### Changed
- **Rebranded** the project from Watchtower to Lighthouse: Go module path
  (`github.com/containrrr/watchtower` → `github.com/grioghar/lighthouse`), binary
  and command name, user-facing logs, notification sender/title, Dockerfiles,
  Compose, goreleaser, and CI references.
- **Docker API version negotiation.** The client now negotiates a mutually
  supported API version with the daemon (and the pinned default moved `1.25` →
  `1.40`), fixing crash-loops against modern daemons that reject old API
  versions (`client version 1.25 is too old. Minimum supported API version is
  1.40`).
- **Toolchain:** Go `1.20` → `1.25`; `golang.org/x/net` `0.19.0` → `0.55.0`;
  replaced the deprecated `golang.org/x/net/context` with the standard library
  `context`.
- **CI:** test/lint/build on Go `1.25.x`; staticcheck `2026.1`; GitHub Actions
  bumped (`checkout` v5, `setup-go` v5, `codecov-action` v5) and opted into the
  Node 24 runtime. Dockerfile base images pinned to `golang:1.25-alpine`. The
  production release workflow skips image publishing when registry secrets are
  absent, so tagging a release no longer fails on forks.

### Security
- **Registry TLS verification restored** — removed `InsecureSkipVerify` from the
  registry digest client, which had trusted any certificate while sending
  registry credentials (MITM / credential-exposure risk).
- **HTTP API hardening** — constant-time API-token comparison, a dedicated
  `ServeMux` with read/write/idle timeouts (Slowloris hardening), a bounded
  request body on the update endpoint (removed an unbounded copy to stdout), and
  a closed/handled registry auth response body.
- **Efficiency:** the registry digest client is reused across a scan instead of
  being reallocated per request.

### Removed
- A 20 MB build artifact (`oryxBuildBinary`) that had been committed to the repo.

---

## Attribution

The foundation of this project is **Watchtower** by the Watchtower contributors
and CenturyLink Labs, licensed under the Apache License 2.0. Lighthouse retains
that license and is grateful for their work. See [NOTICE.md](NOTICE.md).

[1.0.1]: https://github.com/grioghar/lighthouse/releases/tag/v1.0.1
