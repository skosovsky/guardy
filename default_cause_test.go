package guardy

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

var nilMethodCalls atomic.Int32 //nolint:gochecknoglobals // The nil receiver cannot carry the test counter.

type nilCodecError struct{}

func (*nilCodecError) Error() string {
	nilMethodCalls.Add(1)
	return "PRIVATE-MARKER"
}

type nilCodecInput struct{}

func (*nilCodecInput) UnmarshalJSON([]byte) error { return (*nilCodecError)(nil) }

func TestDefaultCodecNilCause(t *testing.T) {
	// Arrange.
	nilMethodCalls.Store(0)
	pipe := MustCompileArgs[*nilCodecInput](MustNewPipeline[string]())

	calls := 0
	run := WrapArgs(pipe, nil, func(context.Context, *nilCodecInput) (int, error) { calls++; return 1, nil })

	// Act.
	_, result, err := run(t.Context(), "{}")

	// Assert.
	var original *nilCodecError
	checkFaultProjection(t, result.Decision, err, (*nilCodecError)(nil))
	if calls != 0 || !errors.As(err, &original) || original != nil || result.Value != nil ||
		result.SanitizedRaw != "" ||
		nilMethodCalls.Load() != 0 {
		t.Fatalf("invalid nil cause handling, calls=%d", nilMethodCalls.Load())
	}
}
