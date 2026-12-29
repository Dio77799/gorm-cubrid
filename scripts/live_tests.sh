#!/usr/bin/env bash
# Run the live tests and fail unless they really ran against the expected server.
#
# Usage: scripts/live_tests.sh <expected version, for example 11.4> <evidence file>
#
# CUBRID_DSN names the server. The run fails when a test fails, when none
# passed, when one was skipped, or when the server is another version. The
# evidence file gets the commit, the Go, GORM, driver and server versions, the
# counts and the name of every test that passed.
set -euo pipefail

expected=${1:?expected server version, for example 11.4}
evidence=$(realpath "${2:?evidence file}")
results=$(mktemp)
trap 'rm -f "$results"' EXIT
cd "$(dirname "$0")/../integration"

status=0
go test -timeout 5m -tags integration -race -count=1 -json ./... > "$results" || status=$?
jq -r 'select(.Action == "output") | .Output' "$results"

tests() { jq -r "select(.Test != null and .Action == \"$1\") | .Test" "$results" | sort; }
count() { grep -c . <<< "$1" || true; }
passed=$(tests pass)
failed=$(tests fail)
skipped=$(tests skip)
server=$(go run ./consumer) || server="unknown"

{
  echo "### Live tests, CUBRID $expected"
  echo
  echo "- Commit: $(git rev-parse HEAD)"
  echo "- Server: $server"
  echo "- $(go version)"
  go list -m -f '- {{.Path}} {{.Version}}' gorm.io/gorm github.com/cubrid-lab/cubrid-go
  echo "- Passed: $(count "$passed"), failed: $(count "$failed"), skipped: $(count "$skipped")"
  echo
  [ -z "$passed" ] || sed 's/^/- /' <<< "$passed"
} > "$evidence"

[ "$status" -eq 0 ] || { echo "::error::go test failed (exit $status)"; exit 1; }
[ -n "$passed" ] || { echo "::error::no live test ran"; exit 1; }
[ -z "$skipped" ] || { echo "::error::skipped live tests:" $skipped; exit 1; }
[[ "$server" == "$expected".* ]] || { echo "::error::server is $server, expected $expected"; exit 1; }
echo "live tests passed on CUBRID $server: $(count "$passed")"
