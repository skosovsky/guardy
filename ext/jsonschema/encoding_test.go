package jsonschema

import (
	"testing"

	"github.com/skosovsky/guardy"
)

func TestInvalidUTF8Audit(t *testing.T) {
	t.Parallel()
	// Arrange.
	v, err := NewJSONSchemaValidator(`{"const":"�"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"\"\xff\"", `"�"`, `"\ufffd"`} {
		// Act.
		out, rep, validateErr := v.Validate(t.Context(), input)
		// Assert.
		if validateErr != nil || out != input || rep == nil {
			t.Fatal(validateErr, rep)
		}
		if input == "\"\xff\"" {
			if rep.Action != guardy.ActionRetry || rep.Code != guardy.CodeJSONInvalid {
				t.Error("malformed document reached schema", rep)
			}
		} else if rep.Action != guardy.ActionPass {
			t.Error("valid replacement character rejected", rep)
		}
	}
}

func TestInvalidUTF8Resource(t *testing.T) {
	t.Parallel()
	// Arrange.
	const invalid = "{\"const\":\"\xff\"}"
	// Act.
	root, rootErr := NewJSONSchemaValidator(invalid)
	resource, resourceErr := NewJSONSchemaValidatorWithResources(
		`{"$ref":"urn:test:bad"}`,
		map[string]string{"urn:test:bad": invalid},
	)
	// Assert.
	if root != nil || rootErr == nil || resource != nil || resourceErr == nil {
		t.Fatal("invalid schema or resource compiled", rootErr, resourceErr)
	}
}
