# Releasing Guardy

[Guardy v0.14.3 → v0.15.0 migration notice](../releases/v0.15.0/NOTICE.md)

Use Bash, Git, GNU Make, Python 3.9+, Go 1.27.5+, golangci-lint 2.16.0 and govulncheck v1.11.0.
Install the scanner with the project toolchain using
`go install golang.org/x/vuln/cmd/govulncheck@v1.11.0`.
Run from a clean main checkout. Preserve unrelated work in a separate clone.
Use GIT_ALLOW_PROTOCOL=https:file and disable commit, tag and push signing in
the environment for Git and its children. The script also sets those controls.
Use a single origin at https://github.com/skosovsky/guardy.git. Its canonical
GitHub SSH spelling is translated in memory. URL rewrites and other destinations
are rejected. Tests use absolute paths to disposable local bare repositories.

## Checks before publication

Before release, record the source SHA and all local CI results per
[verification](../verification.md). Run `make act` and the native macOS
sequence including `make downstream-matrix`. GitHub CI is disabled. Missing
jobs block acceptance. The published graph is separate from the isolated
candidate gate below. Keep both gates.

Save the full source SHA. Run the following sequence with GOWORK=off and
RELEASE_GATE=1. Save output outside the checkout and stop on failure.
Allow for a second live run on the candidate. Use authorized test resources only.

    make modules
    make lint
    make test
    make test-integration
    make test-e2e
    make test-live
    make vuln
    make cover
    make fuzz
    make bench

Make matrix runs the same sequence. Check test discovery, excluded names, JSON
events, skip reasons and exit codes. A tagged suite outside its filter fails.
An empty group requires inspection of the inventory.
Module discovery must succeed in every Make invocation. Discard all output
from a failed scan, including any incomplete final path. Each candidate target
compares the discovered modules with the saved inventory before execution.
A failed scan or mismatch stops verification before a receipt or prompt. CI runs lint, unit,
integration and e2e. The release also requires the other checks above.

Verify HEAD, tracked files and index again. Use make release RELEASE_SOURCE=<SHA>
for the next v0 minor and make release-patch RELEASE_SOURCE=<SHA> for a patch.
The source must belong to main and allow a fast-forward from remote main.
A break requires a tracked docs/releases/<version>/NOTICE.md with a matching
heading. The latest remote stable root tag determines the version. A break
after v1 requires an import path migration first.

All discovered modules get lightweight tags. Only go.mod and go.sum may
change in the isolated commit. Internal requirements are pinned, local
replacements removed and checksums generated in dependency order. A private
file proxy and disposable module cache serve future versions. Public checksums
remain enabled. An external module consumes the archives without workspace
or replacements. The complete matrix runs on the exact candidate. Review
the saved source, candidate, destination, version and each ref before typing y.
A single unsigned atomic push sends source to main and candidate to the root
and directory-prefixed tags. A refusal retains the candidate.

## Recovery

The common Git directory holds library-releases/active, with plain text
source, candidate, version, kind, remote, initial-main, module paths, refs,
initial tags, phase, attempt state, status and verification receipt. Gate logs are outside the checkout.
Never edit the record. Check for a running process before treating a lock as stale.
Recover older formats with their original tooling.

Use make release-inspect after a lost response. Unknown, partial and colliding
refs require reconciliation. Never force a push or bump again. With no delivery,
make release-resume checks the same destination, version, source, candidate,
inventory and verification receipt. Missing pre-push verification requires a
fresh gate. Valid evidence avoids another live run. Missing status requires inspection. Missing verification after delivery blocks
resume and finish even when all refs are present. Changed identities block
publication. After delivery, main may have advanced if it contains source.
Only make release-finish archives a verified complete publication.

Preparation starts with phase preparing, status none and attempted=no.
After sealing the candidate the phase becomes prepared. A failed local
validation during release-inspect leaves the delivery status intact. Repeating
inspect is safe. A dirty checkout blocks resume even if the status is none.
Before push the script records attempted=yes permanently and marks delivery
unknown. Only a successful observation can resolve an unknown result.

For failed preparation use make release-abandon. It requires an explicit
attempted=no, status none and a preparing or prepared transaction. It rebuilds
the inventory from the recorded source, checks the destination again and
compares remote main and every tag name and object ID with the initial
snapshot. A missing record, failed read, changed ref or destination, uncertain
result or prior attempt blocks archival. Keep active intact on failure.
On success find the checkout, diagnostics and logs under
library-releases/history/abandoned.*/transaction. Start again on the corrected
source with a new SHA.
