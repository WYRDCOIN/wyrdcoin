#!/usr/bin/env bash
# Print the path to a new staging release bundle. Build on Linux amd64.
set -euo pipefail
umask 077

if (( $# != 1 )) || [[ ! -f $1 || ! -x $1 ]]; then
    printf 'Usage: %s /path/to/built/nano_node\n' "$0" >&2
    exit 2
fi
if [[ $(uname -s) != Linux || $(uname -m) != x86_64 ]]; then
    printf 'Build on Linux x86_64 (the NAS architecture).\n' >&2
    exit 1
fi

node_binary=$(realpath -- "$1")
deploy=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo=$(git -C "$deploy" rev-parse --show-toplevel)
parent=$(git -C "$repo" rev-parse HEAD)
node=$(git -C "$repo" rev-parse "${parent}:node/nano-node")
if [[ $(git -C "$repo/node/nano-node" rev-parse HEAD) != "$node" ]]; then
    printf 'The node checkout must match the pinned commit %s.\n' "$node" >&2
    exit 1
fi
release="$(date -u +%Y%m%dT%H%M%SZ)-${parent:0:12}-${node:0:12}"
work=$(mktemp -d)
bundle=''
trap 'rc=$?; rm -rf -- "$work"; if (( rc )) && [[ -n $bundle ]]; then rm -rf -- "$bundle"; fi' EXIT
bundle=$(mktemp -d "${TMPDIR:-/tmp}/wyrdcoin-staging-${release}.XXXXXX")

# Build the Go service and serve only committed public assets, not local state.
mkdir -p "$work/source" "$work/context/bin" "$work/context/frontend"
git -C "$repo" archive "$parent" backend frontend/public deploy/nginx.conf \
    | tar -xf - -C "$work/source"
(cd "$work/source/backend" && CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
    go build -trimpath -o "$work/context/bin/wyrdcoin-backend" .)
install -m 0755 -- "$node_binary" "$work/context/bin/nano_node"
cp -R "$work/source/frontend/public" "$work/context/frontend/"
sed -e 's|build/nginx/|/tmp/wyrdcoin-nginx-|g' \
    -e 's/127\.0\.0\.1:8000/127.0.0.1:18080/g' \
    -e 's/127\.0\.0\.1:8080/127.0.0.1:18081/g' \
    "$work/source/deploy/nginx.conf" > "$work/context/nginx-staging.conf"

images=()
for service in node backend web; do
    image="wyrdcoin/staging-${service}:${release}"
    docker build --platform linux/amd64 --target "$service" -t "$image" \
        -f "$deploy/staging.Dockerfile" "$work/context" >&2
    images+=("$image")
done

cp "$deploy/compose.staging.yaml" "$bundle/compose.yaml"
printf 'WYRDCOIN_RELEASE=%s\n' "$release" > "$bundle/release.env"
node_sha=$(sha256sum < "$work/context/bin/nano_node")
printf 'parent_commit=%s\nnode_commit=%s\nnode_binary_sha256=%s\n' \
    "$parent" "$node" "${node_sha%% *}" > "$bundle/BUILD_INFO"
export WYRDCOIN_RELEASE="$release"
docker compose -f "$bundle/compose.yaml" config -q
docker save "${images[@]}" | gzip -1 > "$bundle/images.tar.gz"
(cd "$bundle" && sha256sum images.tar.gz compose.yaml release.env BUILD_INFO > SHA256SUMS)
printf '%s\n' "$bundle"
