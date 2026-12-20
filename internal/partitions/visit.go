// Package partitions shares the test matrix without importing the root package.
package partitions

import (
	"context"
	"errors"
)

const (
	maxInput   = 65536
	extraCases = 5 // Whole, one extra edge cut and three widths.
	maxCases   = 4096
)

var (
	ErrIncomplete = errors.New("partition budget exhausted")
	errInvalid    = errors.New("invalid partition request")
)

// Visit builds one independent variant at a time.
func Visit(ctx context.Context, input string, budget int, visit func([]string) error) (int, error) {
	if ctx == nil || visit == nil || len(input) > maxInput || budget < 1 || budget > maxCases {
		return 0, errInvalid
	}

	total := len(input) + extraCases
	if input == "" {
		total = 1
	}
	for i := range total {
		if err := ctx.Err(); err != nil {
			return i, err
		}
		if i == budget {
			return i, ErrIncomplete
		}
		chunks := variant(ctx, input, i)
		if err := ctx.Err(); err != nil {
			return i, err
		}
		if err := visit(chunks); err != nil {
			return i + 1, err
		}
	}
	return total, ctx.Err()
}

func variant(ctx context.Context, s string, index int) []string {
	if index == 0 {
		return []string{s}
	}
	cut := index - 1
	if cut <= len(s) {
		return []string{s[:cut], s[cut:]}
	}
	width := [...]int{1, 3, 7}[cut-len(s)-1]
	parts := make([]string, 0, (len(s)+width-1)/width)
	for offset := 0; offset < len(s); offset += width {
		if ctx.Err() != nil {
			return nil
		}
		parts = append(parts, s[offset:min(offset+width, len(s))])
	}
	return parts
}

// SingleCuts collects only the two-write cases for short, fixed test inputs.
// Panicking on a bad fixture prevents silent loss of coverage.
func SingleCuts(input string) [][]string {
	if input == "" || len(input) > maxCases-extraCases {
		panic(errInvalid)
	}
	cuts := make([][]string, 0, len(input)+1)
	index := 0
	_, err := Visit(context.Background(), input, maxCases, func(chunks []string) error {
		if index > 0 && index <= len(input)+1 {
			cuts = append(cuts, chunks)
		}
		index++
		return nil
	})
	if err != nil {
		panic(err)
	}
	return cuts
}
