package guardy

import (
	"encoding/json"
	"fmt"
	"github.com/skosovsky/guardy/internal/jsondoc"
	"strings"
	"testing"
)

func BenchmarkAuditDecodeControls(b *testing.B) {
	for _, n := range []int{16, 256, 4096} {
		input := "[" + strings.Repeat("1,", n-1) + "1]"
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.Run("Tree", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					v, e := jsondoc.Decode(input)
					if e != nil || len(v.([]any)) != n {
						b.Fatal(e)
					}
				}
			})
			b.Run("TypedOnlyNotContractEquivalent", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					var out []int
					d := json.NewDecoder(strings.NewReader(input))
					d.UseNumber()
					if e := d.Decode(&out); e != nil || len(out) != n {
						b.Fatal(e)
					}
				}
			})
		})
	}
}
