# guardy v0.16.2

The downstream suite now checks malformed tool input for zero handler calls,
zero chunks and safe public diagnostics. Local CI also exercises four published
Prompty and Toolsy combinations. Public APIs, runtime behavior and dependency
minimums are unchanged. No application migration is required.

Keep the Guardy modules used by your application on the same patch. To upgrade,
run `go get github.com/skosovsky/guardy/integration/downstream@v0.16.2` if you
use that adapter, pin any other direct Guardy modules to v0.16.2 and run
`go mod tidy`, `go list -m all` and your tests. From a source checkout follow
[verification](../../verification.md). Once tags are available run
`make downstream-matrix GUARDY_PUBLISHED=v0.16.2`.

To roll back restore the previous go.mod and go.sum, verify the selected
Guardy versions with `go list -m all` and rerun the application tests.
