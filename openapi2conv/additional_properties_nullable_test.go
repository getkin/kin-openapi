package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

const additionalPropertiesNullableV2 = `{
  "Direct": {
    "type": "object",
    "additionalProperties": {"type": "string", "x-nullable": true, "x-other": 1}
  },
  "Nested": {
    "type": "object",
    "additionalProperties": {
      "type": "object",
      "properties": {"property": {"type": "string", "x-nullable": true}},
      "additionalProperties": {
        "type": "array",
        "items": {"type": "string", "x-nullable": true}
      }
    }
  },
  "AllOf": {
    "type": "object",
    "additionalProperties": {
      "allOf": [{"type": "string", "x-nullable": true}]
    }
  },
  "NotNullable": {
    "type": "object",
    "additionalProperties": {"type": "string"}
  }
}`

const additionalPropertiesNullableV3 = `{
  "Direct": {
    "type": "object",
    "additionalProperties": {"type": "string", "nullable": true, "x-other": 1}
  },
  "Nested": {
    "type": "object",
    "additionalProperties": {
      "type": "object",
      "properties": {"property": {"type": "string", "nullable": true}},
      "additionalProperties": {
        "type": "array",
        "items": {"type": "string", "nullable": true}
      }
    }
  },
  "AllOf": {
    "type": "object",
    "additionalProperties": {
      "allOf": [{"type": "string", "nullable": true}]
    }
  },
  "NotNullable": {
    "type": "object",
    "additionalProperties": {"type": "string"}
  }
}`

func TestToV3NullableUnderAdditionalProperties(t *testing.T) {
	t.Parallel()

	var doc2 openapi2.T
	err := json.Unmarshal([]byte(`{
  "swagger": "2.0",
  "info": {"title": "title", "version": "1"},
  "paths": {"/pets": {"get": {"responses": {"200": {"description": "OK"}}}}},
  "definitions": `+additionalPropertiesNullableV2+`
}`), &doc2)
	require.NoError(t, err)

	doc3, err := openapi2conv.ToV3(&doc2)
	require.NoError(t, err)
	require.NoError(t, doc3.Validate(t.Context()))

	schemas, err := json.Marshal(doc3.Components.Schemas)
	require.NoError(t, err)
	require.JSONEq(t, additionalPropertiesNullableV3, string(schemas))

	value := map[string]any{"key": nil}
	require.NoError(t, doc3.Components.Schemas["Direct"].Value.VisitJSON(value))
	err = doc3.Components.Schemas["NotNullable"].Value.VisitJSON(value)
	require.ErrorContains(t, err, "Value is not nullable")

	// The source document keeps its own extensions.
	definitions, err := json.Marshal(doc2.Definitions)
	require.NoError(t, err)
	require.JSONEq(t, additionalPropertiesNullableV2, string(definitions))
}

func TestFromV3NullableUnderAdditionalProperties(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(`{
  "openapi": "3.0.3",
  "info": {"title": "title", "version": "1"},
  "paths": {},
  "components": {"schemas": ` + additionalPropertiesNullableV3 + `}
}`))
	require.NoError(t, err)
	require.NoError(t, doc3.Validate(t.Context()))

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)

	definitions, err := json.Marshal(doc2.Definitions)
	require.NoError(t, err)
	require.JSONEq(t, additionalPropertiesNullableV2, string(definitions))

	// The source document keeps its own nullable and extensions.
	schemas, err := json.Marshal(doc3.Components.Schemas)
	require.NoError(t, err)
	require.JSONEq(t, additionalPropertiesNullableV3, string(schemas))
}

// A "null" type permits null as nullable does, so it gives x-nullable too.
func TestFromV3NullTypeUnderAdditionalProperties(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(`{
  "openapi": "3.1.0",
  "info": {"title": "title", "version": "1"},
  "paths": {},
  "components": {"schemas": {
    "Map": {"type": "object", "additionalProperties": {"type": ["string", "null"]}}
  }}
}`))
	require.NoError(t, err)

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)

	schema, err := json.Marshal(doc2.Definitions["Map"].Value.AdditionalProperties.Schema)
	require.NoError(t, err)
	require.JSONEq(t, `{"type": ["string", "null"], "x-nullable": true}`, string(schema))
}

// An x-nullable that is not a boolean says nothing about null, so it is kept as
// any other extension, and a false one is the default in OpenAPI 3.
func TestToV3AdditionalPropertiesXNullableValues(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, from, to string }{
		{"false", `{"type": "string", "x-nullable": false}`, `{"type": "string"}`},
		{"not a boolean", `{"type": "string", "x-nullable": "yes"}`, `{"type": "string", "x-nullable": "yes"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var doc2 openapi2.T
			err := json.Unmarshal([]byte(`{
  "swagger": "2.0",
  "info": {"title": "title", "version": "1"},
  "paths": {},
  "definitions": {"Map": {"type": "object", "additionalProperties": `+tt.from+`}}
}`), &doc2)
			require.NoError(t, err)

			doc3, err := openapi2conv.ToV3(&doc2)
			require.NoError(t, err)

			schema, err := json.Marshal(doc3.Components.Schemas["Map"].Value.AdditionalProperties.Schema)
			require.NoError(t, err)
			require.JSONEq(t, tt.to, string(schema))
		})
	}
}
