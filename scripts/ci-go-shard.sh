#!/usr/bin/env bash
# Runs vet and the test suite for one shard of the Go packages.
#
#   ci-go-shard.sh <shard> <total> test   vet + tests, with a coverage profile
#   ci-go-shard.sh <shard> <total> race   tests under the race detector
#
# The coverage profile is written to coverage-<shard>.out in the working
# directory; the coverage job concatenates them (the shards are disjoint, so a
# block never appears twice).
set -euo pipefail

shard=${1:?shard index required}
total=${2:?shard count required}
mode=${3:?mode required (test|race)}

here=$(cd -- "$(dirname -- "$0")" && pwd)

pkgs=()
while IFS= read -r pkg; do
  [[ -n $pkg ]] && pkgs+=("$pkg")
done < <(bash "$here/ci-shard.sh" "$shard" "$total")

if (( ${#pkgs[@]} == 0 )); then
  # An empty shard would make go test fall back to "." and look green.
  printf 'shard %s/%s is empty\n' "$shard" "$total" >&2
  exit 1
fi

printf 'shard %s/%s: %d packages\n' "$shard" "$total" "${#pkgs[@]}"

case $mode in
  test)
    go vet "${pkgs[@]}"
    # Exclude packages with no test files from -coverprofile: in Go 1.27.4,
    # passing a testless transitive dependency (e.g. internal/codexplan) alongside
    # cmd/9router-go to `go test -covermode=atomic -coverprofile` triggers a
    # linker fingerprint mismatch on shared dependencies (internal/daemon).
    test_pkgs=()
    while IFS= read -r pkg; do
      [[ -n $pkg ]] && test_pkgs+=("$pkg")
    done < <(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' "${pkgs[@]}")
    if (( ${#test_pkgs[@]} > 0 )); then
      go test -count=1 -covermode=atomic -coverprofile="coverage-${shard}.out" "${test_pkgs[@]}"
    else
      printf 'mode: atomic\n' > "coverage-${shard}.out"
    fi
    ;;
  race)
    go test -race -count=1 -timeout 20m "${pkgs[@]}"
    ;;
  *)
    printf 'unknown mode %q (want test or race)\n' "$mode" >&2
    exit 2
    ;;
esac
