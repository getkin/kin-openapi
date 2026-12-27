package openapi3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestExampleExamplesExclusiveWithoutSchema(t *testing.T) {
	t.Parallel()
	examples := openapi3.Examples{"one": {Value: &openapi3.Example{Value: "x"}}}

	mt := &openapi3.MediaType{Example: "x", Examples: examples}
	require.ErrorContains(t, mt.Validate(t.Context()), "example and examples are mutually exclusive")

	param := &openapi3.Parameter{
		Name: "q", In: openapi3.ParameterInQuery,
		Content:  openapi3.Content{"application/json": openapi3.NewMediaType()},
		Example:  "x",
		Examples: examples,
	}
	require.ErrorContains(t, param.Validate(t.Context()), "example and examples are mutually exclusive")

	header := &openapi3.Header{
		Parameter: openapi3.Parameter{
			Content:  openapi3.Content{"application/json": openapi3.NewMediaType()},
			Example:  "x",
			Examples: examples,
		},
	}
	require.ErrorContains(t, header.Validate(t.Context()), "example and examples are mutually exclusive")
}
