package openapi3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// A $ref whose value is not a string is rejected from JSON as it is from
// YAML: loading it from JSON wrote it back as YAML that did not load.
func TestJSONNonStringRefIsRejected(t *testing.T) {
	for _, value := range []string{"0", "true", "1.5", "{}", "[]", "null"} {
		t.Run(value, func(t *testing.T) {
			for name, doc := range map[string]string{
				"document": `{"$ref":` + value + `}`,
				"info":     `{"openapi":"3.0.0","info":{"title":"t","version":"1","$ref":` + value + `},"paths":{}}`,
			} {
				t.Run(name, func(t *testing.T) {
					loader := openapi3.NewLoader()
					_, err := loader.LoadFromData([]byte(doc))
					require.ErrorContains(t, err, "$ref must be a string")
				})
			}
		})
	}
}

// A string $ref next to fields of an object that is not a reference stays one
// of its extensions.
func TestJSONStringRefSiblingIsKept(t *testing.T) {
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(`{"openapi":"3.0.0","info":{"title":"t","version":"1","$ref":"x"},"paths":{}}`))
	require.NoError(t, err)
	require.Equal(t, map[string]any{"$ref": "x"}, doc.Info.Extensions)
}
