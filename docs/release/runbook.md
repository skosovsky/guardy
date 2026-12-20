# Releasing Guardy

Use Bash, Git, GNU Make, Python 3.9+, Go, golangci-lint and govulncheck v1.11.0.
Install the scanner with the project toolchain using
`go install golang.org/x/vuln/cmd/govulncheck@v1.11.0`.
Run from a clean main checkout. Preserve unrelated work in a separate clone.
Use GIT_ALLOW_PROTOCOL=https:file and disable commit, tag and push signing in
the environment for Git and its children. The script also sets those controls.
Use a single origin at https://github.com/skosovsky/guardy.git. Its canonical
GitHub SSH spelling is translated in memory. URL rewrites and other destinations
are rejected. Tests use absolute paths to disposable local bare repositories.

## Checks before publication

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
An empty group requires inspection of the inventory. CI runs lint, unit,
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
phase, status and verification receipt. Gate logs are outside the checkout.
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

For failed preparation before any push attempt, make release-abandon checks
the original remote main and absence of every planned tag, then moves the
transaction to history. Restart on the corrected source. Unknown state,
a changed remote, or an attempted send forbids abandonment.
