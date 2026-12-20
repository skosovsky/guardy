package partitions_test

import (
	"testing"

	"github.com/skosovsky/guardy/internal/partitions"
)

func TestSingleCuts(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"x", "🙂", "{\"a\":\n12}\n", "abc\ndef\n"} {
		pairs := partitions.SingleCuts(input)

		if len(pairs) != len(input)+1 {
			t.Fatal("cut count")
		}
		for i, pair := range pairs {
			if len(pair) != 2 || pair[0] != input[:i] || pair[1] != input[i:] {
				t.Error("cut", i)
			}
		}
	}
}
