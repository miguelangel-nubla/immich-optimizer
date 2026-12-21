#!/usr/bin/env bash
# Moves the Immich version the tests run against to another release.
#
#   scripts/bump-immich.sh v4.0.0    move to that release
#   scripts/bump-immich.sh current   print the release the tests run against now
#
# The version is written in several places, and this changes all of them:
#   - e2e/docker-compose.yml: the Immich the end-to-end tests start;
#   - e2e/clients_test.go: immich-cli (left as it is when that release has
#     no immich-cli image);
#   - scripts/android-emulator.sh and scripts/ios-simulator.sh: the apps;
#   - docs/app-sync.md and docs/proxy.md: where the docs name the apps' version;
#   - internal/adapter/immich/testdata/immich-api.json: the release's own
#     description of its API, for the contract test;
#   - internal/adapter/immich/version.go: TestedVersion, the newest Immich
#     the optimizer starts with without a warning.
# It ends by running the contract test against the new description. When that
# fails, Immich changed something the optimizer uses: the files are left
# changed, to work from.
#
# The weekly "Newest Immich" workflow runs this and opens a pull request when
# a newer release passes its tests.
set -euo pipefail

cd "$(dirname "$0")/.."

OLD="$(sed -n 's/.*immich-server:${IMMICH_VERSION:-\(v[0-9.]*\)}.*/\1/p' e2e/docker-compose.yml)"
[ -n "$OLD" ] || { echo "cannot read the current version from e2e/docker-compose.yml" >&2; exit 1; }

NEW="${1:-}"
case "$NEW" in
  current) echo "$OLD"; exit 0 ;;
esac
if ! [[ "$NEW" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "usage: $0 vX.Y.Z | current" >&2
  exit 2
fi
if [ "$NEW" = "$OLD" ]; then
  echo "already at $NEW"
  exit 0
fi

# swap FILE COUNT FROM TO: replaces FROM with TO in FILE, and fails unless
# that changed exactly COUNT lines, so a place that was reworded is noticed.
swap() {
  local file="$1" want="$2" from="$3" to="$4" got
  got="$(grep -cF -- "$from" "$file" || true)"
  if [ "$got" != "$want" ]; then
    echo "$file: expected $want line(s) with '$from', found $got: update scripts/bump-immich.sh" >&2
    exit 1
  fi
  FROM="$from" TO="$to" perl -pi -e 's/\Q$ENV{FROM}\E/$ENV{TO}/g' "$file"
}

# go_version vX.Y.Z: the release as internal/adapter/immich/version.go writes it.
go_version() {
  local major minor patch
  IFS=. read -r major minor patch <<<"${1#v}"
  echo "Version{Major: $major, Minor: $minor, Patch: $patch}"
}

SPEC="$(mktemp)"
trap 'rm -f "$SPEC"' EXIT
curl -fsSL -o "$SPEC" "https://raw.githubusercontent.com/immich-app/immich/$NEW/open-api/immich-openapi-specs.json"

swap e2e/docker-compose.yml 2 "${IMMICH_VERSION:-$OLD}" "${IMMICH_VERSION:-$NEW}"
swap scripts/android-emulator.sh 1 "${IMMICH_APP_VERSION:-$OLD}" "${IMMICH_APP_VERSION:-$NEW}"
swap scripts/ios-simulator.sh 1 "${IMMICH_APP_VERSION:-$OLD}" "${IMMICH_APP_VERSION:-$NEW}"
swap docs/app-sync.md 1 "Immich apps ($OLD)" "Immich apps ($NEW)"
swap docs/proxy.md 1 "Immich apps ($OLD)" "Immich apps ($NEW)"
swap internal/adapter/immich/version.go 1 "TestedVersion = $(go_version "$OLD")" "TestedVersion = $(go_version "$NEW")"

# immich-cli has its own releases: usually one with the same number, not always.
CLI_OLD="$(sed -n 's/.*immich-cli:\([0-9.]*\)".*/\1/p' e2e/clients_test.go)"
if docker manifest inspect "ghcr.io/immich-app/immich-cli:${NEW#v}" >/dev/null 2>&1; then
  swap e2e/clients_test.go 1 "immich-cli:$CLI_OLD\"" "immich-cli:${NEW#v}\""
else
  echo "no immich-cli ${NEW#v}: e2e/clients_test.go stays at $CLI_OLD"
fi

IO_IMMICH_SPEC="$SPEC" IO_IMMICH_VERSION="$NEW" go test ./internal/adapter/immich -run TestImmichAPIContract -count=1
echo "The tests now run against Immich $NEW (was $OLD)."
