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

type panickingDecode struct{}

func (*panickingDecode) UnmarshalJSON([]byte) error { panic(context.DeadlineExceeded) }

type panickingEncode struct{}

func (panickingEncode) MarshalJSON() ([]byte, error) { panic(context.DeadlineExceeded) }

func TestDefaultJSONPanic(t *testing.T) {
	t.Parallel()
	checkJSONPanic[panickingDecode](t)
	checkJSONPanic[panickingEncode](t)
}

func checkJSONPanic[T comparable](t *testing.T) {
	t.Helper()
	// Arrange.
	classify := ValidatorFunc[string](func(_ context.Context, s string) (string, *Report, error) {
		return s, &Report{PayloadKind: PayloadTechnicalPayload}, nil
	})
	pipe := MustCompileArgs[T](MustNewPipeline(WithSequential(classify)))
	calls := 0
	run := WrapArgs(pipe, nil, func(context.Context, T) (int, error) { calls++; return 1, nil })

	// Act.
	_, got, err := run(t.Context(), faultInput)

	// Assert.
	var zero T
	checkFaultProjection(t, got.Decision, err, context.DeadlineExceeded)
	if calls != 0 || got.Value != zero || got.SanitizedRaw != "" || got.PayloadKind != PayloadTechnicalPayload {
		t.Fatal("invalid codec failure projection")
	}
}
