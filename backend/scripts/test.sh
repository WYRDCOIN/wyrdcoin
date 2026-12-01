#!/bin/sh

set -eu

backend_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
coverage_file="$backend_dir/coverage.out"
go_cache_dir=$(mktemp -d "${TMPDIR:-/tmp}/wyrdcoin-go-cache.XXXXXX")

cleanup() {
    rm -f "$coverage_file"
    rm -rf "$go_cache_dir"
}
trap cleanup EXIT HUP INT TERM

cd "$backend_dir"
printf '%s\n' 'Running Go tests with coverage...'
GOCACHE="$go_cache_dir" go test -v -coverprofile="$coverage_file" ./...
printf '\n%s\n' 'Coverage summary:'
GOCACHE="$go_cache_dir" go tool cover -func="$coverage_file"
