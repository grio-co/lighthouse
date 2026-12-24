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
MAC=02:11:22:33:44:55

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
    # This image shares the host's namespaces with every container, because it
    # is meant to run nested. Go back to Podman's defaults for the ones that
    # change what a container's configuration looks like.
    #
    # --init, because the main thread of the Podman service sometimes stays
    # behind in a container's network namespace. "docker exec" joins the
    # namespaces of process 1, so if that were Podman, the registry would
    # suddenly be unreachable for every command run here.
    docker run -d --init --privileged --label lighthouse-test=true --name "$BOX" \
      "quay.io/podman/stable:${VERSION}" sh -c '
        mkdir -p /run/podman /etc/containers/registries.conf.d
        printf "[[registry]]\nlocation = \"localhost:5000\"\ninsecure = true\n" \
          > /etc/containers/registries.conf.d/lighthouse-it.conf
        sed -i -E "/^(netns|ipcns|utsns) *=/d" /etc/containers/containers.conf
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
# Podman builds OCI images by default, and those can't have a HEALTHCHECK.
publish() {
  local rev=$1 extra=${2:-} format=()
  [ "$ENGINE" = podman ] && format=(--format docker)
  printf 'FROM %s\nLABEL rev=%s\n%b\nCMD ["sh","-c","trap exit TERM; while :; do sleep 1; done"]\n' \
    "$busybox_ref" "$rev" "$extra" | e build -q ${format[@]+"${format[@]}"} -t "$APP:latest" - >/dev/null
  local try output
  for try in 1 2 3 4 5; do
    if output=$(e push "$APP:latest" 2>&1); then return; fi
    printf 'push attempt %s failed: %s\n' "$try" "$output"
    sleep "$try"
  done
  e ps -a || true
  e container inspect --format 'registry: {{json .State}}' registry || true
  docker exec "$BOX" sh -c 'dmesg 2>/dev/null | tail -15; free -m 2>/dev/null' || true
  fail "could not push $APP:latest rev $rev"
}

# publish_newer REV [extra]: push a newer :latest, then point the engine's local
# :latest back at the current image, so that only a real pull can find it. The
# helper tag is dropped again so it can't keep the old image alive for rollback.
publish_newer() {
  e tag "$(e container inspect --format '{{.Image}}' app)" "$APP:current"
  publish "$@"
  e tag "$APP:current" "$APP:latest"
  e rmi "$APP:current" >/dev/null
}

lighthouse() {
  e run --rm --security-opt label=disable --network host \
    -v "$SOCKET:/var/run/docker.sock" "$lighthouse_ref" --run-once --debug "$@" app
}

field() { e container inspect --format "$1" app; }

expect() {
  local what=$1 want=$2 got=$3
  [ "$got" = "$want" ] || fail "$what: got '$got', want '$want'"
  printf 'ok: %s = %s\n' "$what" "$got"
}

# expect_mac WHAT: the configured MAC address is kept. Known limitation: not on
# Podman, where Lighthouse does not get to see that an address was configured,
# so the container gets a new one.
expect_mac() {
  [ "$ENGINE" = podman ] && { echo "skipped on podman: $1"; return; }
  expect "$1" "$MAC" "$(field '{{.NetworkSettings.Networks.appnet.MacAddress}}')"
}

log "a newer image is pulled and the container keeps its settings"
publish 1
e network create appnet >/dev/null
e network create sidenet >/dev/null
e run -d --name app --network appnet -e KEEP=me -v appdata:/data -p 18080:80 \
  --mac-address "$MAC" --restart unless-stopped "$APP:latest" >/dev/null
e network connect --alias side-alias sidenet app
publish_newer 2
expect "revision before" 1 "$(field '{{index .Config.Labels "rev"}}')"
lighthouse
expect "revision"       2              "$(field '{{index .Config.Labels "rev"}}')"
expect "running"        true           "$(field '{{.State.Running}}')"
expect "restart policy" unless-stopped "$(field '{{.HostConfig.RestartPolicy.Name}}')"
expect "volume"         appdata        "$(field '{{range .Mounts}}{{.Name}}{{end}}')"
expect "networks"       "appnet sidenet " "$(field '{{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}')"
field '{{json .NetworkSettings.Networks.sidenet.Aliases}}' | grep -q side-alias || fail "network alias was lost"
echo "ok: network alias kept"
expect_mac "configured MAC"
expect "host port"      18080          "$(field '{{(index (index .HostConfig.PortBindings "80/tcp") 0).HostPort}}')"
field '{{range .Config.Env}}{{println .}}{{end}}' | grep -qx 'KEEP=me' || fail "environment was lost"
echo "ok: environment kept"

# Nothing may be left behind: not the previous container, not a failed one.
expect_no_leftovers() {
  expect "containers" "app registry " "$(e ps -a --format '{{.Names}}' | sort | tr '\n' ' ')"
}
expect_no_leftovers

log "a second run changes nothing"
before=$(field '{{.Id}}')
lighthouse
expect "container ID" "$before" "$(field '{{.Id}}')"

log "an update that fails its healthcheck is rolled back"
publish_newer 3 'HEALTHCHECK --interval=1s --timeout=1s --retries=2 CMD false'
before=$(field '{{.Id}}')
lighthouse --health-gated --health-timeout 20s || true
expect "container ID after rollback" "$before" "$(field '{{.Id}}')"
expect "image name after rollback" "$APP:latest" "$(field '{{.Config.Image}}')"
expect "revision after rollback" 2    "$(field '{{index .Config.Labels "rev"}}')"
expect "running after rollback"  true "$(field '{{.State.Running}}')"

expect_mac "MAC after rollback"

expect_no_leftovers

log "an update that can't start is undone"
# Repeated, because Podman often keeps the failed container's port reserved for
# up to two minutes, but not always. See startAgain in pkg/container/client.go.
for _ in 1 2 3; do
  publish_newer 4 'ENTRYPOINT ["/does-not-exist"]'
  lighthouse || true
  expect "container ID" "$before" "$(field '{{.Id}}')"
  expect "running"      true      "$(field '{{.State.Running}}')"
  expect_no_leftovers
done

log "a container that was rolled back still gets later updates"
publish_newer 5
lighthouse --health-gated --health-timeout 20s
expect "revision" 5    "$(field '{{index .Config.Labels "rev"}}')"
expect "running"  true "$(field '{{.State.Running}}')"
expect_no_leftovers

log "an update that stops answering its probe is rolled back"
# Both revisions keep running, so only the probe can tell them apart.
serving='ENTRYPOINT ["sh","-c","trap exit TERM; httpd -p 80; while :; do sleep 1; done"]'
silent='ENTRYPOINT ["sh","-c","trap exit TERM; while :; do sleep 1; done"]'
e rm -f app >/dev/null
publish 10 "$serving"
e run -d --name app --network appnet --label lighthouse.probe=tcp://:80 "$APP:latest" >/dev/null
before=$(field '{{.Id}}')
publish_newer 11 "$silent"
lighthouse --health-timeout 5s || true
expect "container ID" "$before" "$(field '{{.Id}}')"
expect "running"      true      "$(field '{{.State.Running}}')"
publish_newer 12 "$serving"
lighthouse --health-timeout 5s
expect "revision" 12 "$(field '{{index .Config.Labels "rev"}}')"
expect_no_leftovers

log "an interrupted update is undone at the next start"
before=$(field '{{.Id}}')
kept=app.lighthouse-old.${before:0:12}
# Killed after the replacement was created, but before it was started.
e stop -t 1 app >/dev/null
e rename app "$kept"
e create --name app --network appnet "$APP:latest" >/dev/null
lighthouse
expect "container ID" "$before" "$(field '{{.Id}}')"
expect "running"      true      "$(field '{{.State.Running}}')"
expect_no_leftovers
# Killed while the container was still stopping.
e rename app "$kept"
lighthouse
expect "container ID" "$before" "$(field '{{.Id}}')"
expect "running"      true      "$(field '{{.State.Running}}')"
expect_no_leftovers

log "lifecycle hooks run and can postpone an update"
e rm -f app >/dev/null
publish 20
# The hook postpones the update until the file exists.
e run -d --name app --network appnet \
  --label lighthouse.lifecycle.pre-update='test -e /tmp/ready || exit 75' \
  --label lighthouse.lifecycle.post-update='echo done > /tmp/hooked' "$APP:latest" >/dev/null
publish_newer 21
lighthouse --enable-lifecycle-hooks || true
expect "revision while postponed" 20 "$(field '{{index .Config.Labels "rev"}}')"
e exec app touch /tmp/ready
lighthouse --enable-lifecycle-hooks
expect "revision"         21   "$(field '{{index .Config.Labels "rev"}}')"
expect "post-update hook" done "$(e exec app cat /tmp/hooked)"
expect_no_leftovers

log "an assigned MAC address is not turned into a fixed one"
e rm -f app >/dev/null
publish 6
e run -d --name app --network appnet "$APP:latest" >/dev/null
publish_newer 7
lighthouse
expect "revision" 7 "$(field '{{index .Config.Labels "rev"}}')"
expect "running" true "$(field '{{.State.Running}}')"
if [ "$ENGINE" = docker ]; then
  expect "fixed MAC" "" "$(field '{{.Config.MacAddress}}' 2>/dev/null | sed 's/<no value>//' || true)"
fi

log "a dry run changes and downloads nothing"
before=$(field '{{.Id}}')
publish_newer 8
local_image=$(e image inspect --format '{{.Id}}' "$APP:latest")
report=$(lighthouse --dry-run)
echo "$report"
# Podman can't ask a registry without TLS what its newest image is.
action=update
[ "$ENGINE" = podman ] && action=unknown
grep -Eq "^app +$APP:latest +$action " <<<"$report" || fail "the dry run does not say '$action'"
expect "container ID" "$before" "$(field '{{.Id}}')"
expect "local image" "$local_image" "$(e image inspect --format '{{.Id}}' "$APP:latest")"

log "updates wait for the update window"
days=(Sun Mon Tue Wed Thu Fri Sat)
lighthouse --update-window "${days[($(date -u +%w) + 3) % 7]} 02:00-03:00"
expect "container ID outside the window" "$before" "$(field '{{.Id}}')"
lighthouse --update-window "00:00-24:00"
expect "revision inside the window" 8 "$(field '{{index .Config.Labels "rev"}}')"
expect_no_leftovers

log "PASS: $ENGINE $VERSION"
