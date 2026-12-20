#!/bin/sh
set -eu
export GOWORK=off
consumer=$(mktemp -d)
echo "$consumer"
cp "$(dirname "$0")"/*.go "$consumer/"
cd "$consumer"
go mod init guardy.local/turns
go mod edit -require=github.com/skosovsky/contexty@v0.13.4 -require=github.com/skosovsky/prompty@v0.17.3
go mod tidy
go mod verify
go list -m all
test "$(go list -m github.com/skosovsky/contexty)" = 'github.com/skosovsky/contexty v0.13.4'
test "$(go list -m github.com/skosovsky/prompty)" = 'github.com/skosovsky/prompty v0.17.3'
go test -mod=readonly -race -count=1 -v .
