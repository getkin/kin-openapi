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

func requireExportedEnumeration(t *testing.T, schema *openapi3.Schema, want string) {
	t.Helper()
	ref := &openapi3.SchemaRef{Value: schema}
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
		name   string
		decode func([]byte, any) error
	}{
		{"JSON", json.Unmarshal},
		{"YAML", yaml.Unmarshal},
	} {
		t.Run(decoder.name, func(t *testing.T) {
			for _, input := range []string{`{}`, `{"enum":[]}`, `{"enum":["sample"]}`} {
				var schema openapi3.Schema
				require.NoError(t, decoder.decode([]byte(input), &schema))
				requireExportedEnumeration(t, &schema, input)
			}
		})
	}

	requireExportedEnumeration(t, &openapi3.Schema{}, `{}`)
	requireExportedEnumeration(t, &openapi3.Schema{Enum: []any{}}, `{"enum":[]}`)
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
        inline: {enum: []}
        sibling: {$ref: '#/components/schemas/Description', enum: []}
        list: {type: array, items: {enum: []}}
        map: {type: object, additionalProperties: {enum: []}}
    Choices: {enum: []}
    Description: {type: string}
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	data, err := doc.Components.Schemas["Box"].ToJSONSchema(doc.Components.Schemas)
	require.NoError(t, err)
	var exported struct {
		Defs       map[string]json.RawMessage `json:"$defs"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(data, &exported))
	require.JSONEq(t, `{"enum":[]}`, string(exported.Defs["Choices"]))
	require.JSONEq(t, `{"type":"string"}`, string(exported.Defs["Description"]))
	require.JSONEq(t, `{"enum":[]}`, string(exported.Properties["inline"]))
	require.JSONEq(t, `{"$ref":"#/$defs/Description","enum":[]}`, string(exported.Properties["sibling"]))
	require.JSONEq(t, `{"type":"array","items":{"enum":[]}}`, string(exported.Properties["list"]))
	require.JSONEq(t, `{"type":"object","additionalProperties":{"enum":[]}}`, string(exported.Properties["map"]))
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"description": "sample", "list": []any{}, "map": map[string]any{}}))
	for _, bad := range []map[string]any{
		{"choices": "sample"}, {"inline": "sample"}, {"sibling": "sample"},
		{"list": []any{"sample"}}, {"map": map[string]any{"key": "sample"}},
	} {
		require.Error(t, compiled.Validate(bad))
	}
}

func TestSchemaRefToJSONSchemaRejectsLegacyKeywords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		schema  string
		keyword string
	}{
		{"nullable", "{type: string, nullable: true}", "nullable"},
		{"exclusive minimum", "{type: number, minimum: 1, exclusiveMinimum: true}", "exclusiveMinimum"},
		{"exclusive maximum false", "{type: number, maximum: 1, exclusiveMaximum: false}", "exclusiveMaximum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := "openapi: 3.0.3\ninfo: {title: Check, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    Old: " + tc.schema + "\n    Root: {type: object, properties: {value: {$ref: '#/components/schemas/Old'}}}\n"
			loader := openapi3.NewLoader()
			doc, err := loader.LoadFromData([]byte(spec))
			require.NoError(t, err)
			for _, name := range []string{"Old", "Root"} {
				t.Run(name, func(t *testing.T) {
					data, err := doc.Components.Schemas[name].ToJSONSchema(doc.Components.Schemas)
					require.ErrorContains(t, err, tc.keyword)
					require.Empty(t, data)
				})
			}
		})
	}
	ref := &openapi3.SchemaRef{Value: &openapi3.Schema{Type: &openapi3.Types{"number", "null"}}}
	ref.Value.WithExclusiveMinValue(1)
	data, err := ref.ToJSONSchema(nil)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(nil))
	require.NoError(t, compiled.Validate(2))
	require.Error(t, compiled.Validate(1))
}

func TestSchemaRefToJSONSchemaOnlyRootDeclaresDialect(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: Check, version: '1'}
paths: {}
components:
  schemas:
    Root:
      $schema: https://spec.openapis.org/oas/3.1/dialect/base
      type: object
      examples: [{$schema: literal annotation}]
      properties:
        value: {$ref: '#/components/schemas/Value'}
        inline:
          $schema: https://json-schema.org/draft/2020-12/schema
          type: string
    Value:
      $schema: https://spec.openapis.org/oas/3.1/dialect/base
      type: string
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	data, err := doc.Components.Schemas["Root"].ToJSONSchema(doc.Components.Schemas)
	require.NoError(t, err)
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &m))
	require.JSONEq(t, `"https://json-schema.org/draft/2020-12/schema"`, string(m["$schema"]))
	require.JSONEq(t, `{"Value":{"type":"string"}}`, string(m["$defs"]))
	var props map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(m["properties"], &props))
	require.JSONEq(t, `{"type":"string"}`, string(props["inline"]))
	require.JSONEq(t, `[{"$schema":"literal annotation"}]`, string(m["examples"]))
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"value": "ok", "inline": "ok"}))
	require.Error(t, compiled.Validate(map[string]any{"value": 42}))
	require.Equal(t, "https://spec.openapis.org/oas/3.1/dialect/base", doc.Components.Schemas["Value"].Value.SchemaDialect)
}

func TestSchemaRefToJSONSchemaEnumDoesNotChangeOrdinaryEncoding(t *testing.T) {
	t.Parallel()
	schema := &openapi3.Schema{Type: &openapi3.Types{"string"}, Enum: []any{}}
	ordinaryJSON, err := json.Marshal(schema)
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"string"}`, string(ordinaryJSON))
	ordinaryYAML, err := yaml.Marshal(schema)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, yaml.Unmarshal(ordinaryYAML, &decoded))
	require.NotContains(t, decoded, "enum")
	require.NoError(t, schema.VisitJSON("sample"))
	require.NoError(t, schema.VisitJSON("sample", openapi3.EnableJSONSchema2020()))
	ref := &openapi3.SchemaRef{Value: schema}
	data, err := ref.ToJSONSchema(nil)
	require.NoError(t, err)
	require.JSONEq(t, `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"string","enum":[]}`, string(data))
	require.Error(t, compileExport(t, data).Validate("sample"))
}

func TestSchemaRefToJSONSchemaRejectsUnsupportedNestedDialect(t *testing.T) {
	t.Parallel()
	ref := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Properties: openapi3.Schemas{
			"nested": {Value: &openapi3.Schema{SchemaDialect: "http://json-schema.org/draft-07/schema#"}},
		},
	}}
	data, err := ref.ToJSONSchema(nil)
	require.ErrorContains(t, err, "cannot export JSON Schema dialect")
	require.Empty(t, data)
}

func TestSchemaRefToJSONSchemaReferenceLocations(t *testing.T) {
	t.Parallel()
	allow := false
	parent := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Properties: openapi3.Schemas{
			"part": {Value: openapi3.NewStringSchema()},
		},
		ReadOnly:             true,
		AdditionalProperties: openapi3.AdditionalProperties{Has: &allow},
	}}
	components := openapi3.Schemas{"Parent": parent}
	for _, path := range []string{"properties", "readOnly"} {
		t.Run(path, func(t *testing.T) {
			ref := &openapi3.SchemaRef{Ref: "#/components/schemas/Parent/" + path}
			data, err := ref.ToJSONSchema(components)
			require.ErrorContains(t, err, "does not point to an exported schema")
			require.Empty(t, data)
		})
	}
	ref := &openapi3.SchemaRef{Ref: "#/components/schemas/Parent/additionalProperties"}
	data, err := ref.ToJSONSchema(components)
	require.NoError(t, err)
	require.Error(t, compileExport(t, data).Validate("anything"))
}

func TestSchemaRefToJSONSchemaCopiedAnchors(t *testing.T) {
	t.Parallel()
	components := openapi3.Schemas{
		"A": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Anchor: "shared"}},
		"B": {Value: &openapi3.Schema{Type: &openapi3.Types{"integer"}, DynamicAnchor: "shared"}},
	}
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type: &openapi3.Types{"object"},
		Properties: openapi3.Schemas{
			"a": {Ref: "#/components/schemas/A"},
			"b": {Ref: "#/components/schemas/B"},
		},
	}}
	data, err := root.ToJSONSchema(components)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"a": "yes", "b": 2}))
	require.Error(t, compiled.Validate(map[string]any{"a": "yes", "b": false}))
	var exported struct {
		Defs map[string]map[string]any `json:"$defs"`
	}
	require.NoError(t, json.Unmarshal(data, &exported))
	require.Equal(t, "shared", exported.Defs["A"]["$anchor"])
	require.NotContains(t, exported.Defs["B"], "$dynamicAnchor")
	require.Equal(t, "shared", components["B"].Value.DynamicAnchor)
	for range 3 {
		again, err := root.ToJSONSchema(components)
		require.NoError(t, err)
		require.Equal(t, data, again)
	}
}

func TestSchemaRefToJSONSchemaEmptySchemas(t *testing.T) {
	t.Parallel()
	for _, empty := range []*openapi3.SchemaRef{nil, {}} {
		for _, root := range []*openapi3.SchemaRef{
			empty,
			{Value: &openapi3.Schema{Properties: openapi3.Schemas{"part": empty}}},
			{Value: &openapi3.Schema{AllOf: openapi3.SchemaRefs{empty}}},
		} {
			data, err := root.ToJSONSchema(nil)
			require.ErrorContains(t, err, "an OpenAPI schema is required")
			require.Empty(t, data)
		}
	}
	for _, root := range []*openapi3.SchemaRef{
		{Value: &openapi3.Schema{Items: &openapi3.SchemaRef{}}},
		{Value: &openapi3.Schema{AdditionalProperties: openapi3.AdditionalProperties{Schema: &openapi3.SchemaRef{}}}},
	} {
		data, err := root.ToJSONSchema(nil)
		require.ErrorContains(t, err, "an OpenAPI schema is required")
		require.Empty(t, data)
	}
}

func TestSchemaRefToJSONSchemaMalformedSiblings(t *testing.T) {
	t.Parallel()
	components := openapi3.Schemas{"Base": {Value: openapi3.NewStringSchema()}}
	for _, source := range []string{
		`{"$ref":"#/components/schemas/Base","minLength":"bad"}`,
		`{"$ref":"#/components/schemas/Base","$schema":123}`,
		`{"$ref":"#/components/schemas/Base","$defs":"bad"}`,
	} {
		var ref openapi3.SchemaRef
		require.NoError(t, json.Unmarshal([]byte(source), &ref))
		for _, root := range []*openapi3.SchemaRef{
			&ref,
			{Value: &openapi3.Schema{Properties: openapi3.Schemas{"part": &ref}}},
		} {
			data, err := root.ToJSONSchema(components)
			require.Error(t, err)
			require.Empty(t, data)
		}
	}
}

func TestSchemaRefToJSONSchemaResourceIdentifiers(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"relative.json", "https://example.test/root.json#part"} {
		root := &openapi3.SchemaRef{Value: &openapi3.Schema{SchemaID: id}}
		data, err := root.ToJSONSchema(nil)
		require.ErrorContains(t, err, "root schema $id must be an absolute URI without a fragment")
		require.Empty(t, data)
	}
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{
		SchemaID: "https://example.test/root.json",
		Type:     &openapi3.Types{"string"},
	}}
	data, err := root.ToJSONSchema(nil)
	require.NoError(t, err)
	require.JSONEq(t, `{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"https://example.test/root.json","type":"string"}`, string(data))
	nested := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Properties: openapi3.Schemas{"part": root},
	}}
	data, err = nested.ToJSONSchema(nil)
	require.ErrorContains(t, err, "cannot relocate a nested schema resource")
	require.Empty(t, data)
	dynamic := &openapi3.SchemaRef{Value: &openapi3.Schema{DynamicRef: "#node"}}
	data, err = dynamic.ToJSONSchema(nil)
	require.ErrorContains(t, err, "cannot relocate a schema with $dynamicRef")
	require.Empty(t, data)
	for _, local := range []string{"#", "#/$defs/Local"} {
		ref := &openapi3.SchemaRef{Ref: local}
		data, err := ref.ToJSONSchema(nil)
		require.ErrorContains(t, err, "cannot bundle non-component schema reference")
		require.Empty(t, data)
	}
}

func TestSchemaRefToJSONSchemaInheritedDialect(t *testing.T) {
	t.Parallel()
	const spec = `
openapi: 3.1.0
info: {title: Check, version: '1'}
paths: {}
jsonSchemaDialect: http://json-schema.org/draft-07/schema#
components:
  schemas:
    Old: {type: string}
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	old := doc.Components.Schemas["Old"]
	require.Empty(t, old.Value.SchemaDialect)
	require.Equal(t, "http://json-schema.org/draft-07/schema#", old.Value.Dialect())
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Properties: openapi3.Schemas{"part": old},
	}}
	data, err := root.ToJSONSchema(nil)
	require.ErrorContains(t, err, "cannot export JSON Schema dialect")
	require.Empty(t, data)
}

func TestSchemaRefToJSONSchemaAbsoluteRootWithComponent(t *testing.T) {
	t.Parallel()
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{
		SchemaID: "https://example.test/root.json",
		Type:     &openapi3.Types{"object"},
		Properties: openapi3.Schemas{
			"part": {Ref: "#/components/schemas/Part"},
		},
	}}
	components := openapi3.Schemas{"Part": {Value: openapi3.NewStringSchema()}}
	data, err := root.ToJSONSchema(components)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(map[string]any{"part": "yes"}))
	require.Error(t, compiled.Validate(map[string]any{"part": 2}))
}

func TestSchemaRefToJSONSchemaDuplicateRootAnchors(t *testing.T) {
	t.Parallel()
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{
		Properties: openapi3.Schemas{
			"a": {Value: &openapi3.Schema{Anchor: "shared"}},
			"b": {Value: &openapi3.Schema{Anchor: "shared"}},
		},
	}}
	data, err := root.ToJSONSchema(nil)
	require.ErrorContains(t, err, "duplicate schema anchor")
	require.Empty(t, data)
}

func TestSchemaRefToJSONSchemaMalformedSchemaContainers(t *testing.T) {
	t.Parallel()
	components := openapi3.Schemas{"Base": {Value: openapi3.NewStringSchema()}}
	for _, source := range []string{
		`{"$ref":"#/components/schemas/Base","properties":null}`,
		`{"$ref":"#/components/schemas/Base","allOf":null}`,
		`{"$ref":"#/components/schemas/Base","items":null}`,
	} {
		var ref openapi3.SchemaRef
		require.NoError(t, json.Unmarshal([]byte(source), &ref))
		data, err := ref.ToJSONSchema(components)
		require.Error(t, err)
		require.Empty(t, data)
	}
}

func TestSchemaRefToJSONSchemaDuplicateCopiedComponentAnchors(t *testing.T) {
	t.Parallel()
	for _, bad := range []*openapi3.SchemaRef{
		{Value: &openapi3.Schema{Properties: openapi3.Schemas{
			"a": {Value: &openapi3.Schema{Anchor: "same"}},
			"b": {Value: &openapi3.Schema{Anchor: "same"}},
		}}},
		{Value: &openapi3.Schema{Anchor: "same", DynamicAnchor: "same"}},
	} {
		components := openapi3.Schemas{"Bad": bad}
		for _, root := range []*openapi3.SchemaRef{bad, {Ref: "#/components/schemas/Bad"}} {
			data, err := root.ToJSONSchema(components)
			require.ErrorContains(t, err, "duplicate schema anchor")
			require.Empty(t, data)
		}
	}
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{Anchor: "invalid name"}}
	_, err := root.ToJSONSchema(nil)
	require.ErrorContains(t, err, "invalid schema anchor")
}

func TestSchemaRefToJSONSchemaMalformedSiblingKeywordValues(t *testing.T) {
	t.Parallel()
	components := openapi3.Schemas{"Base": {Value: openapi3.NewStringSchema()}}
	for _, item := range []struct{ keyword, value string }{
		{"allOf", "[]"}, {"anyOf", "[]"}, {"oneOf", "[]"}, {"prefixItems", "[]"}, {"type", "[]"},
		{"type", "null"}, {"enum", "null"}, {"required", "null"},
		{"minimum", "null"}, {"maximum", "null"}, {"exclusiveMinimum", "null"}, {"exclusiveMaximum", "null"},
		{"multipleOf", "null"}, {"minLength", "null"}, {"maxLength", "null"}, {"pattern", "null"}, {"format", "null"},
		{"minItems", "null"}, {"maxItems", "null"}, {"uniqueItems", "null"}, {"minProperties", "null"}, {"maxProperties", "null"},
		{"dependentRequired", "null"}, {"minContains", "null"}, {"maxContains", "null"},
		{"title", "null"}, {"description", "null"}, {"readOnly", "null"}, {"writeOnly", "null"},
		{"deprecated", "null"}, {"examples", "null"}, {"$comment", "null"}, {"contentEncoding", "null"}, {"contentMediaType", "null"},
	} {
		t.Run(item.keyword+"/"+item.value, func(t *testing.T) {
			source := fmt.Sprintf(`{"$ref":"#/components/schemas/Base",%q:%s}`, item.keyword, item.value)
			var ref openapi3.SchemaRef
			require.NoError(t, json.Unmarshal([]byte(source), &ref))
			data, err := ref.ToJSONSchema(components)
			require.Error(t, err)
			require.Empty(t, data)
			spec := fmt.Sprintf(`{"openapi":"3.1.0","info":{"title":"Check","version":"1"},"paths":{},"components":{"schemas":{"Base":{"type":"string"},"Root":%s}}}`, source)
			loader := openapi3.NewLoader()
			doc, err := loader.LoadFromData([]byte(spec))
			require.NoError(t, err)
			data, err = doc.Components.Schemas["Root"].ToJSONSchema(doc.Components.Schemas)
			require.Error(t, err)
			require.Empty(t, data)
		})
	}
}

func TestSchemaRefToJSONSchemaLegalSiblingLiteralValues(t *testing.T) {
	t.Parallel()
	var ref openapi3.SchemaRef
	require.NoError(t, json.Unmarshal([]byte(`{"$ref":"#/components/schemas/Base","const":null,"default":null,"example":null,"required":[],"examples":[],"dependentRequired":{"a":[]},"x-null":null}`), &ref))
	components := openapi3.Schemas{"Base": {Value: &openapi3.Schema{}}}
	data, err := ref.ToJSONSchema(components)
	require.NoError(t, err)
	compiled := compileExport(t, data)
	require.NoError(t, compiled.Validate(nil))
	require.Error(t, compiled.Validate("not null"))
	var out map[string]any
	require.NoError(t, json.Unmarshal(data, &out))
	for _, key := range []string{"const", "default", "example", "x-null"} {
		require.Contains(t, out, key)
		require.Nil(t, out[key])
	}
	for _, key := range []string{"required", "examples", "dependentRequired"} {
		require.Contains(t, out, key)
	}
}

func TestSchemaRefToJSONSchemaPlainConstNull(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info:
  title: Const Null
  version: "1"
paths: {}
components:
  schemas:
    NullOnly:
      const: null
    NotNull:
      not:
        const: null
    RefNullOnly:
      $ref: '#/components/schemas/NullOnly'
    EnumNull:
      enum: [null]
    ConstFalse:
      const: false
    NoConst:
      type: string
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	schemas := doc.Components.Schemas

	nullData, err := schemas["NullOnly"].ToJSONSchema(schemas)
	require.NoError(t, err)
	var nullObj map[string]any
	require.NoError(t, json.Unmarshal(nullData, &nullObj))
	require.Contains(t, nullObj, "const")
	require.Nil(t, nullObj["const"])
	nullCompiled := compileExport(t, nullData)
	require.NoError(t, nullCompiled.Validate(nil))
	require.Error(t, nullCompiled.Validate("s"))
	require.Error(t, nullCompiled.Validate(false))

	notNullData, err := schemas["NotNull"].ToJSONSchema(schemas)
	require.NoError(t, err)
	var notNullObj map[string]any
	require.NoError(t, json.Unmarshal(notNullData, &notNullObj))
	notSub, ok := notNullObj["not"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, notSub, "const")
	require.Nil(t, notSub["const"])
	notNullCompiled := compileExport(t, notNullData)
	require.NoError(t, notNullCompiled.Validate("s"))
	require.Error(t, notNullCompiled.Validate(nil))

	refNullData, err := schemas["RefNullOnly"].ToJSONSchema(schemas)
	require.NoError(t, err)
	refNullCompiled := compileExport(t, refNullData)
	require.NoError(t, refNullCompiled.Validate(nil))
	require.Error(t, refNullCompiled.Validate("s"))

	enumNullData, err := schemas["EnumNull"].ToJSONSchema(schemas)
	require.NoError(t, err)
	enumNullCompiled := compileExport(t, enumNullData)
	require.NoError(t, enumNullCompiled.Validate(nil))
	require.Error(t, enumNullCompiled.Validate("s"))

	constFalseData, err := schemas["ConstFalse"].ToJSONSchema(schemas)
	require.NoError(t, err)
	constFalseCompiled := compileExport(t, constFalseData)
	require.NoError(t, constFalseCompiled.Validate(false))
	require.Error(t, constFalseCompiled.Validate("s"))
	require.Error(t, constFalseCompiled.Validate(nil))

	noConstData, err := schemas["NoConst"].ToJSONSchema(schemas)
	require.NoError(t, err)
	var noConstObj map[string]any
	require.NoError(t, json.Unmarshal(noConstData, &noConstObj))
	require.NotContains(t, noConstObj, "const")
}

func TestSchemaRefToJSONSchemaNonStringReferenceKeyword(t *testing.T) {
	t.Parallel()
	for _, value := range []any{123, nil, true, map[string]any{}, []any{}} {
		root := &openapi3.SchemaRef{Value: &openapi3.Schema{Extensions: map[string]any{"$ref": value}}}
		data, err := root.ToJSONSchema(nil)
		require.ErrorContains(t, err, "$ref must be a string")
		require.Empty(t, data)
	}
	root := &openapi3.SchemaRef{Value: &openapi3.Schema{DependentRequired: map[string][]string{"a": nil}}}
	data, err := root.ToJSONSchema(nil)
	require.ErrorContains(t, err, "dependentRequired entry")
	require.Empty(t, data)
}
