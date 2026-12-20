package main

import (
	"context"
	"testing"

	"github.com/skosovsky/guardy"
)

func TestModerationMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		report  *guardy.Report
		failure error
		want    string
	}{
		{"redact", &guardy.Report{Action: guardy.ActionRedact}, nil, `Pass: "approved"`},
		{"deny", &guardy.Report{Action: guardy.ActionBlock}, nil, "Withheld by moderation"},
		{"retry", &guardy.Report{Action: guardy.ActionRetry, Retryable: true}, nil, "Withheld by moderation"},
		{"fault", &guardy.Report{Disposition: guardy.DispositionSystemFault}, nil, "Withheld by moderation"},
		{"error", nil, context.Canceled, "Moderation failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange.
			validator := guardy.ValidatorFunc[string](func(context.Context, string) (string, *guardy.Report, error) {
				return "approved", tc.report, tc.failure
			})
			pipeline := guardy.MustNewPipeline(guardy.WithSequential(validator))

			// Act.
			result, err := pipeline.Run(t.Context(), nil, "PRIVATE-MARKER")
			got := moderationMessage(result, err)

			// Assert.
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
