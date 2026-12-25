package openapi3_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"

	"github.com/getkin/kin-openapi/openapi3"
)

type noExportResources struct{}

func (noExportResources) Load(url string) (any, error) {
	return nil, fmt.Errorf("unexpected resource: %s", url)
}

func compileExport(t *testing.T, data json.RawMessage) *jsonschema.Schema {
	t.Helper()
	const url = "https://example.test/standalone.json"
	var resource any
	require.NoError(t, json.Unmarshal(data, &resource))
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(noExportResources{})
	require.NoError(t, c.AddResource(url, resource))
	schema, err := c.Compile(url)
	require.NoError(t, err)
	return schema
}

func TestSchemaRefToJSONSchema(t *testing.T) {
	t.Parallel()
	const spec = `
openapi: 3.1.0
info: {title: Tree, version: '1'}
paths: {}
components:
  schemas:
    Envelope:
      $defs: {ref0: false, Node: {const: reserved}}
      examples: [{$ref: '#/components/schemas/Node'}]
      type: object
      required: [tree, tag]
      properties:
        tree: {$ref: '#/components/schemas/Node'}
        tag: {enum: [{$ref: '#/components/schemas/Node'}]}
    Node:
      oneOf:
        - {$ref: '#/components/schemas/Leaf'}
        - {type: array, items: {$ref: '#/components/schemas/Node'}}
    Leaf: {type: string, minLength: 2}
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	before, err := json.Marshal(doc)
	require.NoError(t, err)
	root := doc.Components.Schemas["Envelope"]
	data, err := root.ToJSONSchema(doc.Components.Schemas)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	tag := map[string]any{"$ref": "#/components/schemas/Node"}
	tree := []any{[]any{"ok"}}
	require.NoError(t, compiled.Validate(map[string]any{"tree": tree, "tag": tag}))
	require.Error(t, compiled.Validate(map[string]any{"tree": []any{[]any{"x"}}, "tag": tag}))
	require.Error(t, compiled.Validate(map[string]any{"tree": tree, "tag": "not the literal object"}))

	var preserved struct {
		Defs     map[string]json.RawMessage `json:"$defs"`
		Examples []map[string]any           `json:"examples"`
	}
	require.NoError(t, json.Unmarshal(data, &preserved))
	require.JSONEq(t, `false`, string(preserved.Defs["ref0"]))
	require.JSONEq(t, `{"const":"reserved"}`, string(preserved.Defs["Node"]))
	require.Equal(t, []map[string]any{tag}, preserved.Examples)

	// A property selected from the same document may itself be a reference.
	property, err := root.Value.Properties["tree"].ToJSONSchema(doc.Components.Schemas)
	require.NoError(t, err)
	selected := compileExport(t, property)
	require.NoError(t, selected.Validate(tree))
	require.Error(t, selected.Validate([]any{false}))

	for range 10 {
		again, err := root.ToJSONSchema(doc.Components.Schemas)
		require.NoError(t, err)
		require.Equal(t, data, again)
	}
	after, err := json.Marshal(doc)
	require.NoError(t, err)
	require.JSONEq(t, string(before), string(after))
}

func TestSchemaRefToJSONSchemaExistingTarget(t *testing.T) {
	t.Parallel()
	// The two fields refer to the very same subschema. Putting it into a
	// second $defs entry would register its anchor twice.
	const name = "part/%~"
	part := &openapi3.Schema{Type: &openapi3.Types{"string"}, Anchor: "part"}
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Defs: openapi3.Schemas{name: {Value: part}},
		Properties: openapi3.Schemas{"value": {
			Ref: "#/components/schemas/Box/$defs/part~1%25~0", Value: part,
		}},
	}}
	data, err := root.ToJSONSchema(openapi3.Schemas{"Box": root})
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"value": "yes"}))
	require.Error(t, compiled.Validate(map[string]any{"value": false}))
}

func TestSchemaRefToJSONSchemaBoolean(t *testing.T) {
	t.Parallel()
	for _, allow := range []bool{false, true} {
		ref := &openapi3.SchemaRef{Value: &openapi3.Schema{Always: &allow}}
		data, err := ref.ToJSONSchema(nil)
		require.NoError(t, err)
		require.JSONEq(t, fmt.Sprint(allow), string(data))
		err = compileExport(t, data).Validate(nil)
		if allow {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
	}
}

func TestSchemaRefToJSONSchemaUnresolved(t *testing.T) {
	t.Parallel()
	missing := &openapi3.SchemaRef{Ref: "#/components/schemas/Missing"}
	for _, ref := range []*openapi3.SchemaRef{missing, {Value: &openapi3.Schema{Items: missing}}} {
		_, err := ref.ToJSONSchema(nil)
		require.Error(t, err)
	}
	nested := &openapi3.SchemaRef{Ref: "#/components/schemas/Thing/properties/missing"}
	_, err := nested.ToJSONSchema(openapi3.Schemas{"Thing": {Value: openapi3.NewObjectSchema()}})
	require.ErrorContains(t, err, "does not point to an exported schema")

}

func TestSchemaRefToJSONSchemaSiblings(t *testing.T) {
	t.Parallel()
	doc := loadSchemaRefSiblings(t, "3.1.0", `{
  "Base": {"type": "string", "minLength": 2},
  "Pair": {"type": "object", "required": ["long", "plain"], "properties": {
    "long": {"$ref": "#/components/schemas/Base", "minLength": 4},
    "plain": {"$ref": "#/components/schemas/Base"}
  }}
}`)
	data, err := doc.Components.Schemas["Pair"].ToJSONSchema(doc.Components.Schemas)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"long": "abcd", "plain": "ab"}))
	require.Error(t, compiled.Validate(map[string]any{"long": "ab", "plain": "abcd"}))
	require.Error(t, compiled.Validate(map[string]any{"long": "abcd", "plain": "a"}))
}

func TestSchemaRefToJSONSchemaUnsupported(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		ref  *openapi3.SchemaRef
	}{
		{"other dialect", &openapi3.SchemaRef{Value: &openapi3.Schema{SchemaDialect: "http://json-schema.org/draft-07/schema#"}}},
		{"unresolved external reference", &openapi3.SchemaRef{Ref: "https://example.test/missing.json"}},
		{"resolved external reference", &openapi3.SchemaRef{Ref: "https://example.test/schema.json", Value: openapi3.NewStringSchema()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := tc.ref.ToJSONSchema(nil)
			require.Error(t, err)
			require.Empty(t, data)
		})
	}
}

func TestSchemaRefToJSONSchemaAliasedSiblings(t *testing.T) {
	t.Parallel()
	doc := loadSchemaRefSiblings(t, "3.1.0", `{
  "Base": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string"}}},
  "Closed": {"$ref": "#/components/schemas/Base", "unevaluatedProperties": false},
  "Alias": {"$ref": "#/components/schemas/Closed"},
  "Holder": {"type": "object", "properties": {"item": {"$ref": "#/components/schemas/Closed"}}}
}`)
	schemas := doc.Components.Schemas
	for _, tc := range []struct {
		name string
		ref  *openapi3.SchemaRef
	}{
		{"alias", schemas["Alias"]},
		{"property", schemas["Holder"].Value.Properties["item"]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := tc.ref.ToJSONSchema(schemas)
			require.NoError(t, err)
			compiled := compileExport(t, data)
			require.NoError(t, compiled.Validate(map[string]any{"name": "valid"}))
			require.Error(t, compiled.Validate(map[string]any{"name": "valid", "extra": true}))
			require.Error(t, compiled.Validate(map[string]any{}))
		})
	}
}

func TestSchemaRefToJSONSchemaNestedTarget(t *testing.T) {
	t.Parallel()
	doc := loadSchemaRefSiblings(t, "3.1.0", `{
  "Parent": {"type": "object", "required": ["part"], "properties": {
    "part": {"$anchor": "part", "type": "string", "minLength": 2}
  }},
  "Both": {"type": "object", "required": ["a", "b"], "properties": {
    "a": {"$ref": "#/components/schemas/Parent/properties/part"},
    "b": {"$ref": "#/components/schemas/Parent"}
  }}
}`)
	data, err := doc.Components.Schemas["Both"].ToJSONSchema(doc.Components.Schemas)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"a": "ok", "b": map[string]any{"part": "yes"}}))
	require.Error(t, compiled.Validate(map[string]any{"a": "x", "b": map[string]any{"part": "yes"}}))
	require.Error(t, compiled.Validate(map[string]any{"a": "ok", "b": map[string]any{"part": "x"}}))
}

func TestSchemaRefToJSONSchemaInlineRoot(t *testing.T) {
	t.Parallel()
	doc := loadSchemaRefSiblings(t, "3.1.0", `{
  "Parent": {"type":"object","properties":{"part":{
    "$anchor":"part","type":"object","properties":{"next":{"$ref":"#/components/schemas/Parent"}}
  }}}
}`)
	schemas := doc.Components.Schemas
	data, err := schemas["Parent"].Value.Properties["part"].ToJSONSchema(schemas)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"next": map[string]any{"part": map[string]any{}}}))
	require.Error(t, compiled.Validate(map[string]any{"next": map[string]any{"part": false}}))
}

func requireSchemaEnumerationEncoding(t *testing.T, schema *openapi3.Schema, want string) {
	t.Helper()
	ref := &openapi3.SchemaRef{Value: schema}
	encoded, err := json.Marshal(ref)
	require.NoError(t, err)
	require.JSONEq(t, want, string(encoded))

	encodedYAML, err := yaml.Marshal(ref)
	require.NoError(t, err)
	var decodedYAML map[string]any
	require.NoError(t, yaml.Unmarshal(encodedYAML, &decodedYAML))
	reencoded, err := json.Marshal(decodedYAML)
	require.NoError(t, err)
	require.JSONEq(t, want, string(reencoded))

	data, err := ref.ToJSONSchema(nil)
	require.NoError(t, err)
	var exported map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &exported))
	delete(exported, "$schema")
	keywords, err := json.Marshal(exported)
	require.NoError(t, err)
	require.JSONEq(t, want, string(keywords))
}

func TestSchemaRefToJSONSchemaPreservesEnumerations(t *testing.T) {
	t.Parallel()
	for _, decoder := range []struct {
		name    string
		decode  func([]byte, any) error
		overlay bool
	}{
		{"JSON", json.Unmarshal, false},
		{"YAML", yaml.Unmarshal, true},
	} {
		t.Run(decoder.name, func(t *testing.T) {
			for _, input := range []string{`{}`, `{"enum":[]}`, `{"enum":["sample"]}`} {
				var schema openapi3.Schema
				require.NoError(t, decoder.decode([]byte(input), &schema))
				requireSchemaEnumerationEncoding(t, &schema, input)
			}

			var schema openapi3.Schema
			require.NoError(t, decoder.decode([]byte(`{"title":"original","enum":["sample"]}`), &schema))
			require.NoError(t, decoder.decode([]byte(`{"enum":[]}`), &schema))
			if decoder.overlay {
				requireSchemaEnumerationEncoding(t, &schema, `{"title":"original","enum":[]}`)
			} else {
				requireSchemaEnumerationEncoding(t, &schema, `{"enum":[]}`)
			}
			require.NoError(t, decoder.decode([]byte(`{}`), &schema))
			if decoder.overlay {
				requireSchemaEnumerationEncoding(t, &schema, `{"title":"original","enum":[]}`)
			} else {
				requireSchemaEnumerationEncoding(t, &schema, `{}`)
			}
			schema.Enum = nil
			if decoder.overlay {
				requireSchemaEnumerationEncoding(t, &schema, `{"title":"original"}`)
			} else {
				requireSchemaEnumerationEncoding(t, &schema, `{}`)
			}
		})
	}

	requireSchemaEnumerationEncoding(t, &openapi3.Schema{}, `{}`)
	requireSchemaEnumerationEncoding(t, &openapi3.Schema{Enum: []any{}}, `{"enum":[]}`)
}

func TestSchemaRefToJSONSchemaPreservesComponentEnumeration(t *testing.T) {
	t.Parallel()
	const spec = `
openapi: 3.1.0
info: {title: Choices, version: '1'}
paths: {}
components:
  schemas:
    Box:
      type: object
      properties:
        choices: {$ref: '#/components/schemas/Choices'}
        description: {$ref: '#/components/schemas/Description'}
    Choices: {enum: []}
    Description: {type: string}
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	data, err := doc.Components.Schemas["Box"].ToJSONSchema(doc.Components.Schemas)
	require.NoError(t, err)
	var exported struct {
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(data, &exported))
	require.JSONEq(t, `{"enum":[]}`, string(exported.Defs["Choices"]))
	require.JSONEq(t, `{"type":"string"}`, string(exported.Defs["Description"]))
}
