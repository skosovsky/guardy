package guardytest_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	g "github.com/skosovsky/guardy"
	gt "github.com/skosovsky/guardy/guardytest"
)

func TestPartitionOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"", []string{""}},
		{"abcdefgh", []string{"abcdefgh", "|abcdefgh", "a|bcdefgh", "ab|cdefgh", "abc|defgh", "abcd|efgh", "abcde|fgh", "abcdef|gh", "abcdefg|h", "abcdefgh|", "a|b|c|d|e|f|g|h", "abc|def|gh", "abcdefg|h"}},
	} {
		for range 2 {
			var got []string

			n, err := gt.VisitPartitions(t.Context(), tc.input, len(tc.want), func(chunks []string) error {
				got = append(got, strings.Join(chunks, "|"))
				chunks[0] = "changed"
				return nil
			})

			if err != nil || n != len(tc.want) || !slices.Equal(got, tc.want) {
				t.Error("order")
			}
		}
	}
}

func TestPartitionBudget(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 65536)
	calls := 0
	visit := func(chunks []string) error {
		calls++
		if len(chunks) > 2 || strings.Join(chunks, "") != long {
			t.Error("prefix")
		}
		return nil
	}

	n, err := gt.VisitPartitions(t.Context(), long, 4, visit)

	if calls != 4 || n != 4 || !errors.Is(err, gt.ErrIncompleteCoverage) {
		t.Fatal("budget")
	}
	for _, tc := range []struct {
		input string
		limit int
		fn    func([]string) error
	}{
		{long, 0, visit}, {long, -1, visit}, {long, 4097, visit}, {long + "x", 1, visit}, {long, 4, nil},
	} {
		count, e := gt.VisitPartitions(t.Context(), tc.input, tc.limit, tc.fn)
		if e == nil || count != 0 || calls != 4 || errors.Is(e, gt.ErrIncompleteCoverage) {
			t.Error("validation")
		}
	}
}

func TestPartitionStop(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 65536)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	stop := errors.New("stop")

	n, err := gt.VisitPartitions(ctx, long, 4096, func([]string) error { calls++; cancel(); return nil })
	zero, canceled := gt.VisitPartitions(ctx, long, 4096, func([]string) error { calls++; return nil })
	failed, callback := gt.VisitPartitions(t.Context(), long, 4096, func([]string) error { return stop })

	if n != 1 || zero != 0 || calls != 1 || !errors.Is(err, context.Canceled) ||
		!errors.Is(canceled, context.Canceled) ||
		failed != 1 ||
		!errors.Is(callback, stop) {
		t.Fatal("early stop")
	}
}

func BenchmarkPartitionPrefix(b *testing.B) {
	for _, size := range []int{64, 65536} {
		b.Run(fmt.Sprint("bytes-", size), func(b *testing.B) {
			input := strings.Repeat("x", size)
			b.ReportAllocs()
			for b.Loop() {
				n, err := gt.VisitPartitions(b.Context(), input, 4, func([]string) error { return nil })
				if n != 4 || !errors.Is(err, gt.ErrIncompleteCoverage) {
					b.Fatal("prefix")
				}
			}
		})
	}
}

func ExampleVisitPartitions() {
	misses := 0
	n, err := gt.VisitPartitions(context.Background(), "secret", 16, func(chunks []string) error {
		// Deliberately wrong. This filter loses matches spanning writes.
		for _, chunk := range chunks {
			if strings.Contains(chunk, "secret") {
				return nil
			}
		}
		misses++
		return nil
	})
	fmt.Println(n, err, misses)
	// Output: 11 <nil> 7
}

type streamCase struct {
	name, input, remove, prefix string
	profile                     g.ReleaseProfile
	json                        bool
	limit                       int
	category                    g.StreamCategory
	cause                       error
	sequence                    uint64
}

func TestPartitionMatrix(t *testing.T) {
	t.Parallel()
	const units = g.ReleaseValidatedUnits
	const whole = g.ReleaseWholeResponse
	const jsonLine = "{\"x\":\"☺\\u263a\\\"\"}\r\n{}"
	cases := []streamCase{
		{"utf8", "界\r\n😊\ntail", "", "界\r\n😊\ntail", units, false, 32, g.StreamSuccess, nil, 3},
		{"json", jsonLine, "", jsonLine, units, true, 32, g.StreamSuccess, nil, 2},
		{"record", "ok\nsecret\nmore", "", "ok\n", units, false, 32, g.StreamBlocked, g.ErrBlocked, 1},
		{"document", "ok\nsecret\nmore", "", "", whole, false, 64, g.StreamBlocked, g.ErrBlocked, 0},
		{"framing", "{\"a\":\n12}\n", "{\"a\":\n", "", units, false, 6, g.StreamFault, g.ErrInvalidStreamUnit, 0},
		{"merged", "abc\ndef\n", "abc\n", "", units, false, 4, g.StreamFault, g.ErrInvalidStreamUnit, 0},
		{"merged-whole", "abc\ndef\n", "abc\n", "", whole, false, 64, g.StreamBlocked, g.ErrBlocked, 0},
		{"json-whole", "{\"a\":\n12}\n", "{\"a\":\n", "", whole, false, 64, g.StreamBlocked, g.ErrBlocked, 0},
		{"prefix", "ok\nabc\ndef\n", "abc\n", "ok\n", units, false, 4, g.StreamFault, g.ErrInvalidStreamUnit, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			n, err := gt.VisitPartitions(t.Context(), tc.input, 128, func(chunks []string) error {
				checkStreamCase(t, tc, chunks)
				return nil
			})
			if err != nil || n != len(tc.input)+5 {
				t.Fatal("incomplete matrix")
			}
			t.Logf("partitions=%d", n)
		})
	}
}

func checkStreamCase(t *testing.T, tc streamCase, chunks []string) {
	t.Helper()
	capabilities := g.StreamCapabilities{Unit: true, Final: true}
	edit := g.WithStreamingCapabilities(
		g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
			if tc.remove != "" && strings.HasPrefix(s, tc.remove) {
				return strings.Replace(
					s,
					tc.remove,
					strings.TrimSuffix(tc.remove, "\n"),
					1,
				), &g.Report{
					Action: g.ActionRedact,
				}, nil
			}
			return s, nil, nil
		}),
		capabilities,
	)
	deny := g.WithStreamingCapabilities(
		g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
			if strings.Contains(s, "secret") || strings.Contains(s, "abcdef") {
				return s, &g.Report{Action: g.ActionBlock}, nil
			}
			return s, nil, nil
		}),
		capabilities,
	)
	delivery := g.NewUserTextPolicy("external")
	if tc.json {
		delivery = g.NewUserTextPolicy(
			"internal",
			g.WithDeliveryAllowedKinds(g.PayloadTechnicalPayload, g.PayloadSafeUserText),
		)
	}
	var sink bytes.Buffer
	stream, err := g.CompileStream(&sink, g.StreamConfig{
		Identity: "matrix", Profile: tc.profile, JSONValues: tc.json, Delivery: delivery,
		Pipeline: g.MustNewPipeline(g.WithSequential(edit), g.WithParallel(deny)), MaxUnitBytes: tc.limit,
		MaxInputBytes: 64, MaxPendingBytes: 64, MaxOutputBytes: 64, ValidationTimeout: time.Second,
	})
	if err != nil {
		t.Fatal("compile")
	}

	for _, chunk := range chunks {
		if _, err = stream.WriteContext(t.Context(), []byte(chunk)); err != nil {
			break
		}
	}
	out, final := stream.Complete(t.Context())

	if !out.Terminal || out.Category != tc.category || !errors.Is(final, tc.cause) ||
		(err != nil && !errors.Is(err, tc.cause)) ||
		out.Sequence != tc.sequence ||
		out.ReleasedBytes != int64(len(tc.prefix)) ||
		sink.String() != tc.prefix {
		t.Fatalf("category=%s sequence=%d bytes=%d", out.Category, out.Sequence, out.ReleasedBytes)
	}
}

func TestPartitionMaximum(t *testing.T) {
	t.Parallel()
	for _, size := range []int{4091, 4092, 65536} {
		calls := 0
		input := strings.Repeat("a", size)

		n, err := gt.VisitPartitions(t.Context(), input, 4096, func([]string) error { calls++; return nil })

		if n != 4096 || calls != 4096 || (size == 4091 && err != nil) ||
			(size > 4091 && !errors.Is(err, gt.ErrIncompleteCoverage)) {
			t.Fatal("limit")
		}
	}
}
