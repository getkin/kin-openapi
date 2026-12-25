package openapi3_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// const is OpenAPI 3.1 only, so it is validated by the JSON Schema 2020-12
// validator; the built-in one ignores it.
func TestSchemaConst_BuiltInValidatorIgnoresIt(t *testing.T) {
	t.Parallel()

	schema := &openapi3.Schema{Const: new(any("production"))}
	err := schema.VisitJSON("development")
	require.NoError(t, err)
	err = schema.VisitJSON("development", openapi3.EnableJSONSchema2020())
	require.Error(t, err)
}

func TestSchemaConst_JSONSchema2020(t *testing.T) {
	t.Parallel()

	opt := openapi3.EnableJSONSchema2020()

	t.Run("string const", func(t *testing.T) {
		schema := &openapi3.Schema{
			Const: new(any("production")),
		}

		err := schema.VisitJSON("production", opt)
		require.NoError(t, err)

		err = schema.VisitJSON("development", opt)
		require.Error(t, err)
		require.ErrorContains(t, err, "production")
	})

	t.Run("number const", func(t *testing.T) {
		schema := &openapi3.Schema{
			Const: new(any(float64(42))),
		}

		err := schema.VisitJSON(float64(42), opt)
		require.NoError(t, err)

		err = schema.VisitJSON(float64(43), opt)
		require.Error(t, err)
	})

	t.Run("boolean const", func(t *testing.T) {
		schema := &openapi3.Schema{
			Const: new(any(true)),
		}

		err := schema.VisitJSON(true, opt)
		require.NoError(t, err)

		err = schema.VisitJSON(false, opt)
		require.Error(t, err)
	})

	t.Run("null const", func(t *testing.T) {
		schema := &openapi3.Schema{
			Type:  &openapi3.Types{"null"},
			Const: nil,
		}

		// nil const means "not set", so this should pass as empty schema
		err := schema.VisitJSON(nil, opt)
		require.NoError(t, err)

		// const: null, set from Go
		schema = &openapi3.Schema{Const: new(any)}
		require.NoError(t, schema.VisitJSON(nil, opt))
		require.ErrorContains(t, schema.VisitJSON("x", opt), "value must be <nil>")
		raw, err := json.Marshal(schema)
		require.NoError(t, err)
		require.JSONEq(t, `{"const":null}`, string(raw))
	})

	t.Run("object const", func(t *testing.T) {
		schema := &openapi3.Schema{
			Const: new(any(map[string]any{"key": "value"})),
		}

		err := schema.VisitJSON(map[string]any{"key": "value"}, opt)
		require.NoError(t, err)

		err = schema.VisitJSON(map[string]any{"key": "other"}, opt)
		require.Error(t, err)
	})

	t.Run("const with type constraint", func(t *testing.T) {
		schema := &openapi3.Schema{
			Type:  &openapi3.Types{"string"},
			Const: new(any("fixed")),
		}

		err := schema.VisitJSON("fixed", opt)
		require.NoError(t, err)

		err = schema.VisitJSON("other", opt)
		require.Error(t, err)
	})

	t.Run("const with multiError", func(t *testing.T) {
		schema := &openapi3.Schema{
			Type:  &openapi3.Types{"string"},
			Const: new(any("fixed")),
		}

		err := schema.VisitJSON("other", opt, openapi3.MultiErrors())
		require.Error(t, err)
	})
}

func TestSchemaConstNull(t *testing.T) {
	t.Parallel()
	opt := openapi3.EnableJSONSchema2020()

	load := func(t *testing.T, data string) *openapi3.T {
		t.Helper()
		loader := openapi3.NewLoader()
		doc, err := loader.LoadFromData([]byte(data))
		require.NoError(t, err)
		require.NoError(t, doc.Validate(loader.Context))
		return doc
	}
	checkNull := func(t *testing.T, s *openapi3.Schema) {
		t.Helper()
		require.False(t, s.IsEmpty())
		require.NoError(t, s.VisitJSON(nil, opt))
		for _, bad := range []any{float64(0), "x", map[string]any{}, []any{}} {
			require.ErrorContains(t, s.VisitJSON(bad, opt), "value must be <nil>")
		}
	}

	// Raw U+0085 forces Loader.unmarshal through the UnmarshalJSON path.
	cases := []struct{ name, spec string }{
		{"json", `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{},"components":{"schemas":{"S":{"const":null}}}}`},
		{"json fallback", "{\"openapi\":\"3.1.0\",\"info\":{\"title\":\"t\u0085\",\"version\":\"1\"},\"paths\":{},\"components\":{\"schemas\":{\"S\":{\"const\":null}}}}"},
		{"yaml", "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    S: {const: null}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := load(t, tc.spec)
			s := doc.Components.Schemas["S"].Value
			checkNull(t, s)
			raw, err := json.Marshal(s)
			require.NoError(t, err)
			require.JSONEq(t, `{"const":null}`, string(raw))
			var reloaded openapi3.Schema
			require.NoError(t, json.Unmarshal(raw, &reloaded))
			checkNull(t, &reloaded)
		})
	}

	t.Run("yaml number", func(t *testing.T) {
		doc := load(t, "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    S: {const: 5}\n")
		s := doc.Components.Schemas["S"].Value
		require.Equal(t, new(any(float64(5))), s.Const)
		value, err := s.JSONLookup("const")
		require.NoError(t, err)
		require.Equal(t, float64(5), value)
	})

	t.Run("yaml null forms and quoted null", func(t *testing.T) {
		const spec = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
x-anchors: {s: &nullSchema {const: null}}
components:
  schemas:
    Tilde: {const: ~}
    Empty: {const:}
    Anchor: {const: &nullval null}
    Alias: {const: *nullval}
    AliasedSchema: *nullSchema
    Merged: {<<: *nullSchema}
    Quoted: {const: "null"}
`
		doc := load(t, spec)
		for _, name := range []string{"Tilde", "Empty", "Anchor", "Alias", "AliasedSchema", "Merged"} {
			checkNull(t, doc.Components.Schemas[name].Value)
		}
		quoted := doc.Components.Schemas["Quoted"].Value
		require.NoError(t, quoted.VisitJSON("null", opt))
		require.ErrorContains(t, quoted.VisitJSON(nil, opt), "must be 'null'")
	})

	t.Run("ref sibling, oneOf, 3.0 rejection, fallback guard and Go override", func(t *testing.T) {
		doc := load(t, `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{},"components":{"schemas":{
			"Base":{},
			"Ref":{"$ref":"#/components/schemas/Base","const":null},
			"Union":{"oneOf":[{"type":"string"},{"const":null},{"type":"integer"}]}
		}}}`)
		checkNull(t, doc.Components.Schemas["Ref"].Value)
		raw, err := doc.MarshalJSON()
		require.NoError(t, err)
		checkNull(t, load(t, string(raw)).Components.Schemas["Ref"].Value)

		union := doc.Components.Schemas["Union"].Value
		require.NoError(t, union.VisitJSON(float64(1), opt))
		require.NoError(t, union.VisitJSON(nil, opt))
		require.ErrorContains(t, union.VisitJSON(true, opt), "value must be <nil>")

		loader := openapi3.NewLoader()
		doc30, err := loader.LoadFromData([]byte(`{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{},"components":{"schemas":{"S":{"const":null}}}}`))
		require.NoError(t, err)
		require.ErrorContains(t, doc30.Validate(loader.Context), "const")

		var unresolved openapi3.Schema
		require.NoError(t, json.Unmarshal([]byte(`{"const":null,"$ref":"#/components/schemas/Missing"}`), &unresolved))
		require.ErrorContains(t, unresolved.VisitJSON(nil, opt), "not found")

		var overridden openapi3.Schema
		require.NoError(t, json.Unmarshal([]byte(`{"const":null}`), &overridden))
		overridden.Const = new(any("override"))
		raw, err = json.Marshal(&overridden)
		require.NoError(t, err)
		require.JSONEq(t, `{"const":"override"}`, string(raw))
		require.NoError(t, overridden.VisitJSON("override", opt))
		require.ErrorContains(t, overridden.VisitJSON(nil, opt), "must be 'override'")
	})
}
