#!/usr/bin/env bash
#
# Checks a multi-platform image before it is published: it exists for every
# platform, starts there, reports the right version, has an SBOM, and its provenance
# doesn't give away who pushed the tag.
#
#   scripts/release/check-image.sh IMAGE@DIGEST standard|agent VERSION
set -euo pipefail

IMAGE=${1:?usage: check-image.sh IMAGE@DIGEST standard|agent VERSION}
VARIANT=${2:?missing variant}
VERSION=${3:?missing version}

fail() { echo "FAIL: $*" >&2; exit 1; }

for platform in linux/amd64 linux/arm64 linux/arm/v7; do
  docker pull -q --platform "$platform" "$IMAGE" >/dev/null || fail "no image for $platform"

  got=$(docker run --rm --platform "$platform" "$IMAGE" --version)
  [[ $got == *"$VERSION"* ]] || fail "$platform reports '$got', want $VERSION"

  if [ "$VARIANT" = agent ]; then
    docker run --rm --platform "$platform" --entrypoint ssh "$IMAGE" -V || fail "$platform has no ssh client"
  fi

  # Lighthouse recognises its own container by this label.
  label=$(docker image inspect --platform "$platform" --format '{{index .Config.Labels "lighthouse"}}' "$IMAGE")
  [ "$label" = true ] || fail "$platform lacks the lighthouse label"

  packages=$(docker buildx imagetools inspect --format "{{json (index .SBOM \"$platform\")}}" "$IMAGE" |
    jq '[.SPDX.packages[].name] | unique | length')
  docker buildx imagetools inspect --format "{{json (index .SBOM \"$platform\")}}" "$IMAGE" |
    jq -e 'any(.SPDX.packages[]; .name == "github.com/moby/moby/client")' >/dev/null ||
    fail "the SBOM for $platform does not list the Go modules"

  provenance=$(docker buildx imagetools inspect --format "{{json (index .Provenance \"$platform\")}}" "$IMAGE")
  jq -e '.SLSA | length > 0' <<<"$provenance" >/dev/null || fail "$platform has no provenance"
  if grep -qE 'github_event_payload|"email"' <<<"$provenance"; then
    fail "the provenance for $platform contains the GitHub event"
  fi

  echo "ok: $platform, $got, $packages packages in the SBOM"
done
