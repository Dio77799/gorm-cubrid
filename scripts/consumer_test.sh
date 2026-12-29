#!/usr/bin/env bash
# Use one commit of gorm-cubrid as an outside program does, against a server.
#
# Usage: scripts/consumer_test.sh <40-hex commit> <evidence file>
#
# Works in an empty module without a `replace` line and with the newest released
# cubrid-go, which is what `go get` gives a user. The commit must be pushed. It
# is fetched from GitHub directly (GOPRIVATE), so the module proxy and the
# checksum database never see a commit that is not released.
set -euo pipefail

commit=${1:?commit}
evidence=$(realpath "${2:?evidence file}")
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || { echo "::error::not a full commit: $commit"; exit 1; }
module=github.com/cubrid-lab/gorm-cubrid
program=$(cd "$(dirname "$0")/../integration/consumer" && pwd)/main.go
work=$(mktemp -d)

export GOPRIVATE=$module GOFLAGS=-mod=mod GOMODCACHE="$work/cache" GOWORK=off
trap 'go clean -modcache; rm -rf "$work"' EXIT
mkdir "$work/app"
cp "$program" "$work/app/"
cd "$work/app"
go mod init example.com/consumer
go get "$module@$commit" github.com/cubrid-lab/cubrid-go@latest
go mod tidy

resolved=$(go list -m "$module")
[[ "$resolved" == *"${commit:0:12}"* ]] || { echo "::error::$resolved is not commit $commit"; exit 1; }
go vet .
server=$(go run .)
{
  echo
  echo "Outside module, create and read back a row: passed on CUBRID $server"
  echo
  go list -m -f '- {{.Path}} {{.Version}}' "$module" github.com/cubrid-lab/cubrid-go gorm.io/gorm
} | tee -a "$evidence"
