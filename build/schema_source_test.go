package build_test

import (
	"errors"
	"testing"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/build"
)

func TestSchemaSource(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		opts []build.CompileOption
		code string
		want guardy.Action
	}{
		{"absent", nil, "", guardy.ActionPass},
		{"nil", []build.CompileOption{build.WithJSONSchema(nil)}, "empty", 0},
		{"empty", []build.CompileOption{build.WithJSONSchema([]byte{})}, "empty", 0},
		{"object", []build.CompileOption{build.WithJSONSchema([]byte("{}"))}, "", guardy.ActionRetry},
		{"null", []build.CompileOption{build.WithJSONSchema([]byte("null"))}, "invalid_schema", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pipeline, err := build.CompileStringGuard(build.GuardSpec{}, tc.opts...)
			if tc.code != "" {
				config, ok := errors.AsType[*guardy.ConfigurationError](err)
				if !ok || config.Code != tc.code || config.Field != "JSONSchema" || pipeline != nil {
					t.Fatalf("pipeline=%v err=%v", pipeline, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			result, err := pipeline.Run(t.Context(), nil, "broken")

			if err != nil || result.Decision().Action != tc.want {
				t.Fatalf("got %v err=%v", result.Decision(), err)
			}
		})
	}
}
