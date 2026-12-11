#!/usr/bin/env sh
# Run the Go test suite in a Linux container against the compose PostgreSQL.
# The host toolchain is not used: Windows hosts fail the 0700 and symlink
# permission assertions for reasons unrelated to the code.
#
# Usage:
#   scripts/test-in-docker.sh              # go test ./...
#   scripts/test-in-docker.sh ./internal/agent/ -run TestPlanner
set -eu
cd "$(dirname "$0")/.."

COMPOSE="docker compose -f compose.yaml -f compose.lab.yaml"

pg_id=$($COMPOSE ps -q postgres 2>/dev/null || true)
if [ -z "$pg_id" ]; then
  echo "postgres is not running. Start it with:" >&2
  echo "  $COMPOSE up -d postgres" >&2
  exit 2
fi

network=$(docker inspect -f '{{range $name, $_ := .NetworkSettings.Networks}}{{$name}}{{end}}' "$pg_id")
if [ -z "$network" ]; then
  echo "cannot determine the compose network for postgres" >&2
  exit 2
fi

if ! $COMPOSE exec -T postgres psql -U tianfa -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname='tianfa_test'" | grep -q 1; then
  echo "creating tianfa_test database"
  $COMPOSE exec -T postgres psql -U tianfa -d postgres -c 'CREATE DATABASE tianfa_test' >/dev/null
fi

case "$(uname -s 2>/dev/null || echo unknown)" in
  MINGW*|MSYS*|CYGWIN*) export MSYS_NO_PATHCONV=1 ;;
esac

if [ "$#" -eq 0 ]; then
  set -- ./...
fi

echo "running go test $* on network $network"
docker run --rm \
  -v "$PWD:/src" \
  -v tianfa-gomod:/go/pkg/mod \
  -w /src \
  --network "$network" \
  -e TIANFA_TEST_DATABASE_URL='postgres://tianfa:tianfa@postgres:5432/tianfa_test?sslmode=disable' \
  golang:1.27.4-alpine go test "$@"
