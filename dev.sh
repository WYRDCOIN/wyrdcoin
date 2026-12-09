#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"

for command in go nginx; do
    if ! command -v "$command" >/dev/null 2>&1; then
        printf 'Missing required command: %s\n' "$command" >&2
        exit 1
    fi
done

NODE="$ROOT/node/nano-node/nano_node"
if [[ ! -x "$NODE" ]]; then
    printf 'Nano node executable not found: %s\nBuild the bundled node first.\n' "$NODE" >&2
    exit 1
fi

mkdir -p "$ROOT/build/nginx/client_body" "$ROOT/build/nginx/proxy" \
    "$ROOT/build/nginx/fastcgi" "$ROOT/build/nginx/uwsgi" "$ROOT/build/nginx/scgi"
(
    cd "$ROOT/backend"
    go build -o "$ROOT/build/wyrdcoin-backend" .
)
nginx -p "$ROOT/" -c deploy/nginx.conf -t

pids=()
stop_children() {
    local status=$?
    trap - EXIT INT TERM

    for pid in "${pids[@]}"; do
        kill "$pid" 2>/dev/null || true
    done
    for pid in "${pids[@]}"; do
        wait "$pid" 2>/dev/null || true
    done
    exit "$status"
}
trap stop_children EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf 'Starting the dev node, backend, and wallet at http://localhost:8000\nPress Ctrl-C to stop all services.\n'
(
    cd "$ROOT/node"
    exec ./nano-node/nano_node --enable_rpc --data_path ./nano_data/dev --daemon \
        --network dev --config enable_voting=true --rpcconfig enable_control=true
) &
pids+=("$!")
(
    cd "$ROOT/backend"
    if [[ ! -f .env ]]; then
        export NANO_RPC_URL="${NANO_RPC_URL:-http://[::1]:45000}"
    fi
    exec "$ROOT/build/wyrdcoin-backend"
) &
pids+=("$!")
nginx -p "$ROOT/" -c deploy/nginx.conf -g 'daemon off;' &
pids+=("$!")

# These services are meant to run together; if any one stops, stop the others.
if wait -n "${pids[@]}"; then
    status=1
else
    status=$?
fi
printf 'A dev service exited; stopping the remaining services.\n' >&2
exit "$status"
