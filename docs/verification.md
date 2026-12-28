# Repository verification

Make uses Python 3.9+ to inventory Go tests, invoke tools and check their
results. Discovery covers every go.mod except hidden and vendor trees.
Make and CI set GOWORK=off and GOTOOLCHAIN=local. Use Go 1.27.5. Run `make setup` to install pinned tools and cache module dependencies.
On a minimal Debian or Ubuntu image start with `bash scripts/setup.sh` as root or with noninteractive sudo.
The script verifies the Go archive digest on Linux amd64 and arm64. It uses a C toolchain for race tests. The offline scanner fixture uses a
synthetic vulnerability database.

| Command | Scope |
|---|---|
| `make check` | Build, vet, lint (including formatting) and ordinary race tests with GOPROXY=off. |
| `make fmt` | Apply the configured formatters. |
| `make run` | Run the declarative guard example locally. |
| `make modules` | List all discovered development modules. |
| `make matrix` | Run modules, lint, test, test-integration, test-e2e, test-live, vuln, cover, fuzz and bench in order. |
| `make vuln` | Check govulncheck v1.11.0, public database timestamp and findings in every module. |
| `make test` | Fresh ordinary race tests across all modules. |
| `make test-integration` | Files with integration build tag; execute TestIntegration… functions only. |
| `make test-e2e` | Files with e2e build tag; execute TestE2E… functions only. |
| `make test-live` | Files with live build tag; execute TestLive… functions only, including paid calls. |
| `make lint` | Formatting diff and lint without rewriting files. |
| `make fix` | Go fix, formatting and lint fixes; modifies files. |
| `make fuzz` | Every discovered fuzz function separately, 30 seconds per function. |
| `make bench` / `make cover` | Benchmarks / per-module coverage. |

Build tags alone do not exclude ordinary test files. Profile targets combine the tag
with a matching test-name prefix so a module without such tests executes none.
Use the same convention for new tests; each profile runs directly through Go too:

```sh
GOWORK=off go test -race -tags=integration -run '^TestIntegration' ./...
GOWORK=off go test -race -tags=e2e -run '^TestE2E' ./...
```

The runner reports selected and excluded tests, JSON events including
skip reasons, and exit codes. Tests hidden by an unsupported build profile,
missing results and newly tagged tests outside their filter fail the check.
Set `RELEASE_GATE=1` for release checks to reject skipped tests and require
the public vulnerability database. Check live authorization before running
the matrix. See the [release runbook](release/runbook.md) for the separate
source and candidate checks.

## Guardy modules and prerequisites

Core and optional modules remain independent. Development replacements point to
this repository; external toolsy/prompty dependencies stay pinned. go.work records the same modules and Go minimum as the manifests.
The tooling inventory test compares it with Make discovery. Update the
workspace when adding modules. Checks resolve each module independently.

`integration` contains cross-module contracts (integration tag) and the complete
document/API reference flow (e2e tag). `integration/downstream` tests real toolsy
argument binding and prompty stream boundaries under integration; destination,
post-handler and restore recipes use e2e. Executable examples run as ordinary tests.
No live provider calls currently exist. Benchmarks and fuzz campaigns are separate.

`tooling` contains Go tests, not a runner or release executable. Unit tests exercise
Make dispatch and Bash release recovery against disposable bare repositories.
Integration tests retain exact source peer revisions and published peer selections
from downstream/conformance.json, and verify all discovered candidate modules via
a temporary module proxy plus a real downstream semantic consumer. The local profile verifies the resolved Guardy directories and
published peer versions. The historical profile runs the published downstream
v0.14.3 archive and rejects replacements and version drift. Internal candidate versions are
computed from the fixture, not duplicated in that peer manifest.

Install Bash, Git, GNU Make, Python 3.9+, Go, a C toolchain for race tests,
govulncheck and golangci-lint. Integration tooling additionally needs network access for pinned
peer Git revisions and Go dependencies. Missing prerequisites fail, never skip.
The tests require no database server or Docker daemon.
Docker can be used to reproduce Linux checks from macOS.

The local workflow uses actions/checkout v7.0.1 and actions/setup-go v7.1.0. It pins Go
1.27.5 and golangci-lint 2.16.0, downloads dependencies and caches sums
for every discovered module, then runs `make check`, `make test-integration` `make test-e2e` and `make downstream-matrix` on
Linux and macOS. Make resolves tools from PATH and verifies the scanner version.
All modules, including examples and tooling, participate in release discovery.

The lint baseline comes from ragy commit 91e3ff2cdc87c49b5ad9d1cf0afa23d35832521e.
Ragy-specific adapters and fixture exceptions are removed. Lint enables both
integration and e2e tags so static checks include every deterministic profile. Guardy's Report,
ControlSpec, PolicyConfig and ext.RuleConfig intentionally support optional fields
with zero meaning unset; their exact types are excluded from exhaustive struct
initialization. Constructors and FinishReport normalize those fields. Other
implementation structs remain checked; shared rules and thresholds are unchanged.

## Running CI locally

GitHub workflow 253333789 is disabled. Keep `.github/workflows/ci.yml` in Git.
Use act 0.2.97 and Docker Engine 29.9.2 on arm64 with the default Unix socket.
Run `make act` from a committed checkout. The script clones HEAD into a
temporary directory, uses an empty HOME and loads no personal event secrets.
It selects only ci.yml, job check on ubuntu-latest (linux/arm64), using
`catthehacker/ubuntu@sha256:6a02a73c40afee2b08159858a4c57fc1977da4c6f53a2e9b807f7677f16616f1`.
The fixtures exercise a PR to main, a push to main and a synthetic v* tag.
Check for all steps and job success in each log. No tag is created.

On a native Mac run the same event-independent commands once per SHA from
a clean clone, in order: `make setup`, `make check`, `make test-integration`,
`make test-e2e`, `make downstream-matrix`. The last target copies tests into
four temporary external modules using the published baseline v0.16.1.
After publication use `make downstream-matrix GUARDY_PUBLISHED=v0.16.2`
to check the new tags. The release field in conformance.json is the candidate.
It checks go list -m all, rejects replacements, skips and version drift, and
runs both tagged suites. See the [contract](../integration/downstream/README.md).
Use test-integration separately for local replacements and candidate archives.
