#!/usr/bin/env bash
#
# Copies a checked image to its final tags and signs it. The digest doesn't
# change, so what was checked is what is published.
#
#   TAGS=... DIGEST=... PUBLISH=true|false IDENTITY=... publish-image.sh SOURCE
#
# Without PUBLISH=true, TAGS are on a registry on this machine, and the image is
# signed with a throwaway key: a real signature is recorded in a public log.
set -euo pipefail

SOURCE=${1:?usage: publish-image.sh IMAGE@DIGEST}
: "${TAGS:?}" "${DIGEST:?}" "${PUBLISH:?}" "${IDENTITY:?}"

insecure=()
if [ "$PUBLISH" != true ]; then
  insecure=(--dest-tls-verify=false)
fi

# Sign before adding tags, so that nobody can pull an unsigned image by tag.
first=$(head -n 1 <<<"$TAGS")
target=${first%:*}
skopeo copy --all --preserve-digests --src-tls-verify=false ${insecure[@]+"${insecure[@]}"} \
  "docker://$SOURCE" "docker://$target@$DIGEST"

if [ "$PUBLISH" = true ]; then
  cosign sign --yes "$target@$DIGEST"
  cosign verify "$target@$DIGEST" \
    --certificate-identity "$IDENTITY" \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com >/dev/null
else
  keys=$(mktemp -d)
  trap 'rm -rf "$keys"' EXIT
  export COSIGN_PASSWORD=rehearsal
  cosign generate-key-pair --output-key-prefix "$keys/rehearsal"
  cosign sign --yes --key "$keys/rehearsal.key" --tlog-upload=false --use-signing-config=false \
    --allow-insecure-registry "$target@$DIGEST"
  cosign verify --key "$keys/rehearsal.pub" --insecure-ignore-tlog=true \
    --allow-insecure-registry "$target@$DIGEST" >/dev/null
fi
echo "signed and verified: $target@$DIGEST"

while read -r tag; do
  [ -n "$tag" ] || continue
  skopeo copy --all --preserve-digests --src-tls-verify=false ${insecure[@]+"${insecure[@]}"} \
    "docker://$SOURCE" "docker://$tag"
  echo "published: $tag"
done <<<"$TAGS"
