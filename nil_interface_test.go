package guardy

import (
	"context"
	"errors"
	"testing"
)

type nilHookInput struct{}

func (*nilHookInput) ValidatePostBind(ctx context.Context) error {
	ctx.Value(hookCallsKey{}).(func())()
	return nil
}

type hookCallsKey struct{}

func TestNilPointerInsideInterface(t *testing.T) {
	// Arrange.
	calls := 0
	ctx := context.WithValue(t.Context(), hookCallsKey{}, func() { calls++ })
	codec := WithArgsCodec(
		func(_ string, p *any) error { *p = (*nilHookInput)(nil); return nil },
		func(any) (string, error) { calls++; return "null", nil },
	)
	p := MustCompileArgs(MustNewPipeline[string](), codec)
	run := WrapArgs(p, nil, func(context.Context, any) (int, error) { calls++; return 1, nil })

	// Act.
	_, got, err := run(ctx, "null")

	// Assert.
	if calls != 0 || !errors.Is(err, ErrRetryRequested) || got.Decision.Code != CodePostBindViolation ||
		got.Value != nil ||
		got.SanitizedRaw != "" {
		t.Fatalf("calls=%d decision=%v", calls, got.Decision)
	}
}
