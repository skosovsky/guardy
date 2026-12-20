package main

import (
	"testing"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/build"
)

func TestAddressRuleByDialect(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, prefix string
		rejected     int
	}{
		{"default", "", 0},
		{"4", `"$schema":"http://json-schema.org/draft-04/schema#",`, 2},
		{"6", `"$schema":"http://json-schema.org/draft-06/schema#",`, 2},
		{"7", `"$schema":"http://json-schema.org/draft-07/schema#",`, 2},
		{"2019", `"$schema":"https://json-schema.org/draft/2019-09/schema",`, 0},
		{"2020", `"$schema":"https://json-schema.org/draft/2020-12/schema",`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			measureAddressRule(t, tc.prefix, tc.rejected)
		})
	}
}

func measureAddressRule(t *testing.T, prefix string, rejected int) {
	t.Helper()
	schema := `{` + prefix + `"type":"string","format":"email"}`
	pipeline, err := build.CompileStringGuard(build.GuardSpec{}, build.WithJSONSchema([]byte(schema)))
	if err != nil {
		t.Fatal(err)
	}
	invalid := []string{`"bad"`, `"@example.org"`, `"two@@example.org"`}
	var standard, host int
	for _, input := range invalid {
		a, b := addressActions(t, pipeline, schema, input)
		if a == guardy.ActionRetry {
			standard++
		}
		if b == guardy.ActionRetry {
			host++
		}
		if input == `"@example.org"` && a != guardy.ActionPass {
			t.Fatal("engine behavior changed for empty local part")
		}
	}
	a, b := addressActions(t, pipeline, schema, `"a@example.org"`)
	if a != guardy.ActionPass || b != guardy.ActionPass {
		t.Fatal("valid address rejected")
	}
	t.Logf("invalid=%d standard=%d host=%d valid=pass", len(invalid), standard, host)
	if standard != rejected || host != len(invalid) {
		t.Fatalf("standard=%d host=%d", standard, host)
	}
}

func addressActions(
	t *testing.T,
	pipeline *guardy.Pipeline[string],
	schema, input string,
) (guardy.Action, guardy.Action) {
	t.Helper()
	result, runErr := pipeline.Run(t.Context(), nil, input)
	action, hostErr := checkAddress(t.Context(), schema, input)

	if runErr != nil || hostErr != nil {
		t.Fatalf("standard=%v host=%v", runErr, hostErr)
	}
	standard := result.Decision().Action
	if standard != guardy.ActionPass && standard != guardy.ActionRetry {
		t.Fatal(standard)
	}
	t.Logf("%s standard=%v host=%v", input, standard, action)
	return standard, action
}

func TestAddressRuleASCIIWhitespace(t *testing.T) {
	t.Parallel()
	for _, space := range []string{` `, `\t`, `\n`, `\u000b`, `\f`, `\r`} {
		for _, input := range []string{`"a` + space + `b@example.org"`, `"a@ex` + space + `ample.org"`} {
			action, err := checkAddress(t.Context(), `{}`, input)

			if err != nil || action != guardy.ActionRetry {
				t.Errorf("%s action=%v err=%v", input, action, err)
			}
		}
	}
}
