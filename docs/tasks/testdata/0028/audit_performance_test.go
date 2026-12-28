package guardy

import (
	"context"
	"fmt"
	"github.com/skosovsky/guardy/internal/jsondoc"
	"strings"
	"testing"
)

func BenchmarkAuditPipeline(b *testing.B) {
	for _, n := range []int{0, 1, 8, 64} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			// Arrange: immutable no-op policies; construction outside measurement.
			rules := make([]PolicyValidator[string], n)
			for i := range rules {
				rules[i], _ = NewPolicyFuncWithScope(nil, func(ctx context.Context, s string, scope ExecutionScope) (string, *Report, error) { return s, nil, nil })
			}
			p := MustNewPipeline(WithPolicyValidators(rules...))
			ctx := context.Background()
			scope := MapScope{}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := p.Run(ctx, scope, "ok")
				if err != nil || out.Output != "ok" {
					b.Fatal(out, err)
				}
			}
		})
	}
}
func BenchmarkAuditBind(b *testing.B) {
	for _, n := range []int{16, 256, 4096} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			input := "[" + strings.Repeat("1,", n-1) + "1]"
			b.ReportAllocs()
			b.SetBytes(int64(len(input)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var out []int
				if err := jsondoc.Bind(input, &out); err != nil || len(out) != n {
					b.Fatal(err)
				}
			}
		})
	}
}
func TestAuditPolicyPhasesAndScope(t *testing.T) {
	// Arrange.
	calls := 0
	rule, _ := NewPolicyFuncWithScope(nil, func(ctx context.Context, s string, scope ExecutionScope) (string, *Report, error) {
		phase, ok := ValidationPhaseFromContext(ctx)
		if !ok || phase != ValidationPhasePolicy {
			t.Fatalf("phase=%s", phase)
		}
		x, _ := scope.Lookup("value")
		calls++
		return x.(string), nil, nil
	})
	p := MustNewPipeline(WithPolicyValidators(rule))
	// Act + Assert independently for two calls: scope must not be cached.
	for _, s := range []string{"first", "second"} {
		got, err := p.Run(context.Background(), MapScope{"value": s}, "input")
		if err != nil || got.Output != s {
			t.Fatal(got, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}
