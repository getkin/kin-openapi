package openapi3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// DisableExamplesValidation only turns off example validation. A Parameter
// Object's unknown fields are checked either way, as they are on the objects
// around it.
func TestParameterExtensionsWithExamplesValidationDisabled(t *testing.T) {
	t.Run("unknown field", func(t *testing.T) {
		loader := openapi3.NewLoader()
		doc, err := loader.LoadFromData([]byte(`
openapi: 3.0.0
info: {title: t, version: "1"}
paths:
  /items:
    get:
      parameters:
      - name: p
        in: query
        nonsense: true
        schema: {type: string}
      responses:
        "200": {description: ok}
`))
		require.NoError(t, err)

		require.ErrorContains(t, doc.Validate(t.Context()), `extra sibling fields: [nonsense]`)
		require.ErrorContains(t, doc.Validate(t.Context(), openapi3.DisableExamplesValidation()), `extra sibling fields: [nonsense]`)
	})

	t.Run("example that does not match its schema", func(t *testing.T) {
		loader := openapi3.NewLoader()
		doc, err := loader.LoadFromData([]byte(`
openapi: 3.0.0
info: {title: t, version: "1"}
paths:
  /items:
    get:
      parameters:
      - name: p
        in: query
        example: 42
        schema: {type: string}
      responses:
        "200": {description: ok}
`))
		require.NoError(t, err)

		require.ErrorContains(t, doc.Validate(t.Context()), `value must be a string`)
		require.NoError(t, doc.Validate(t.Context(), openapi3.DisableExamplesValidation()))
	})
}
