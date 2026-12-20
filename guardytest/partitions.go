package guardytest

import (
	"context"

	"github.com/skosovsky/guardy/internal/partitions"
)

// ErrIncompleteCoverage indicates that the budget allowed only a prefix of the matrix.
var ErrIncompleteCoverage = partitions.ErrIncomplete

// VisitPartitions calls visit synchronously with independent slices of byte
// chunks. For n nonempty bytes it visits one block, each cut from 0 through n,
// then widths 1, 3 and 7, including duplicates. Empty input gives one empty
// chunk once. Limits are 65536 input bytes and 1..4096 variants. Invalid
// requests fail before any callback. A short budget returns ErrIncompleteCoverage.
// The count includes a failing callback. Its error takes precedence over
// cancellation. Callbacks must honor ctx and use fresh state for every run.
//
// Compare only partition-invariant contracts with sufficient input budgets.
// Unit validation cannot detect matches across records. ReleaseBestEffort
// has no general partition invariance.
func VisitPartitions(ctx context.Context, input string, budget int, visit func([]string) error) (int, error) {
	return partitions.Visit(ctx, input, budget, visit)
}
