#!/bin/sh
# Run from integration/downstream. All module changes stay in the new directory.
set -eu
export GOWORK=off
root=$(cd ../.. && pwd)
consumer=$(mktemp -d)
printf 'Consumer directory %s\n' "$consumer"
cp response_example_test.go testdata/routed/*.go "$consumer/"
cd "$consumer"
go mod init guardy.local/routed
go mod edit -require=github.com/skosovsky/guardy@v0.14.3 \
 -require=github.com/skosovsky/guardy/integration/downstream@v0.14.3 \
 -require=github.com/skosovsky/prompty@v0.17.3 -require=github.com/skosovsky/routery@v0.7.3 \
 -replace=github.com/skosovsky/guardy="$root" \
 -replace=github.com/skosovsky/guardy/ext/jsonschema="$root/ext/jsonschema" \
 -replace=github.com/skosovsky/guardy/integration/downstream="$root/integration/downstream"
go mod tidy
go mod verify
go list -m all
go test -mod=readonly -race -count=1 -timeout=45s -v .
