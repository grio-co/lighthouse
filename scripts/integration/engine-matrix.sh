#!/usr/bin/env bash
#
# Runs a real Lighthouse image against a real container engine and checks that
# it updates a container, keeps its settings, and rolls back a broken update.
#
#   scripts/integration/engine-matrix.sh docker 29.0
#   scripts/integration/engine-matrix.sh podman v5
#
# The engine runs in its own privileged container, so nothing touches the
# host's containers. LIGHTHOUSE_IMAGE (default lighthouse:it) must already
# exist on the host.
set -euo pipefail

ENGINE=${1:?usage: engine-matrix.sh docker|podman VERSION}
VERSION=${2:?usage: engine-matrix.sh docker|podman VERSION}
LIGHTHOUSE_IMAGE=${LIGHTHOUSE_IMAGE:-lighthouse:it}
BOX="lighthouse-it-${ENGINE}-${VERSION//[^a-zA-Z0-9]/-}-$$"
APP=localhost:5000/app

log()  { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }

cleanup() {
  local status=$?
  if [ "$status" -ne 0 ]; then
    log "engine log (last 40 lines)"
    docker logs --tail 40 "$BOX" 2>&1 || true
  fi
  docker rm -f -v "$BOX" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

# The engine's own CLI is used throughout: a newer CLI on the host refuses to
# talk to the oldest engines tested here.
e() { docker exec -i "$BOX" "$ENGINE" "$@"; }

log "starting $ENGINE $VERSION"
case "$ENGINE" in
  docker)
    SOCKET=/var/run/docker.sock
    docker run -d --privileged --label lighthouse-test=true --name "$BOX" \
      -e DOCKER_TLS_CERTDIR= "docker:${VERSION}-dind" >/dev/null
    ;;
  podman)
    SOCKET=/run/podman/podman.sock
    docker run -d --privileged --label lighthouse-test=true --name "$BOX" \
      "quay.io/podman/stable:${VERSION}" sh -c '
        mkdir -p /run/podman /etc/containers/registries.conf.d
        printf "[[registry]]\nlocation = \"localhost:5000\"\ninsecure = true\n" \
          > /etc/containers/registries.conf.d/lighthouse-it.conf
        exec podman system service --time=0 unix:///run/podman/podman.sock' >/dev/null
    ;;
  *) fail "unknown engine $ENGINE" ;;
esac

ready=
for _ in $(seq 1 60); do
  if docker exec "$BOX" test -S "$SOCKET" && e info >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
[ -n "$ready" ] || fail "$ENGINE $VERSION did not become ready"
e version

log "loading images"
for image in "$LIGHTHOUSE_IMAGE" registry:2 busybox:1.37; do
  docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image"
  docker save "$image" | e load
done
# podman stores an unqualified image under localhost/ or docker.io/library/.
lighthouse_ref=$LIGHTHOUSE_IMAGE registry_ref=registry:2 busybox_ref=busybox:1.37
if [ "$ENGINE" = podman ]; then
  lighthouse_ref=$(e images --format '{{.Repository}}:{{.Tag}}' | grep "/${LIGHTHOUSE_IMAGE}\$")
  registry_ref=docker.io/library/registry:2 busybox_ref=docker.io/library/busybox:1.37
fi

e run -d --name registry --network host "$registry_ref" >/dev/null

# publish REV [extra Dockerfile lines]: push a new :latest to the registry.
publish() {
  local rev=$1 extra=${2:-}
  printf 'FROM %s\nLABEL rev=%s\n%b\nCMD ["sh","-c","trap exit TERM; while :; do sleep 1; done"]\n' \
    "$busybox_ref" "$rev" "$extra" | e build -t "$APP:latest" - >/dev/null
  local try
  for try in 1 2 3 4 5; do
    if e push "$APP:latest" >/dev/null 2>&1; then return; fi
    sleep "$try"
  done
  fail "could not push $APP:latest rev $rev"
}

# Point the engine's local :latest back at the image the container runs, so
# that only a real pull can find the newer one.
forget_latest() { e tag "$(e inspect --format '{{.Image}}' app)" "$APP:latest"; }

lighthouse() {
  e run --rm --security-opt label=disable --network host \
    -v "$SOCKET:/var/run/docker.sock" "$lighthouse_ref" --run-once --debug "$@" app
}

field() { e inspect --format "$1" app; }

expect() {
  local what=$1 want=$2 got=$3
  [ "$got" = "$want" ] || fail "$what: got '$got', want '$want'"
  printf 'ok: %s = %s\n' "$what" "$got"
}

log "a newer image is pulled and the container keeps its settings"
publish 1
e network create appnet >/dev/null
e run -d --name app --network appnet -e KEEP=me -v appdata:/data -p 18080:80 \
  --restart unless-stopped "$APP:latest" >/dev/null
publish 2
forget_latest
expect "revision before" 1 "$(field '{{index .Config.Labels "rev"}}')"
lighthouse
expect "revision"       2              "$(field '{{index .Config.Labels "rev"}}')"
expect "running"        true           "$(field '{{.State.Running}}')"
expect "restart policy" unless-stopped "$(field '{{.HostConfig.RestartPolicy.Name}}')"
expect "volume"         appdata        "$(field '{{range .Mounts}}{{.Name}}{{end}}')"
expect "network"        appnet         "$(field '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{end}}')"
expect "host port"      18080          "$(field '{{(index (index .HostConfig.PortBindings "80/tcp") 0).HostPort}}')"
field '{{range .Config.Env}}{{println .}}{{end}}' | grep -qx 'KEEP=me' || fail "environment was lost"
echo "ok: environment kept"

log "a second run changes nothing"
before=$(field '{{.Id}}')
lighthouse
expect "container ID" "$before" "$(field '{{.Id}}')"

log "an update that fails its healthcheck is rolled back"
publish 3 'HEALTHCHECK --interval=1s --timeout=1s --retries=2 CMD false'
forget_latest
lighthouse --health-gated --health-timeout 20s || true
expect "revision after rollback" 2    "$(field '{{index .Config.Labels "rev"}}')"
expect "running after rollback"  true "$(field '{{.State.Running}}')"

log "PASS: $ENGINE $VERSION"
