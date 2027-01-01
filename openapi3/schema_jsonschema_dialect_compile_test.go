package openapi3

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompileJSONSchema2020KeepsNonDefaultDialectWithInternalRef(t *testing.T) {
	t.Parallel()

	loader := NewLoader()
	doc, err := loader.LoadFromData([]byte(`
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: http://json-schema.org/draft-07/schema#
paths: {}
components:
  schemas:
    S: {type: string}
    T:
      type: object
      required: [s]
      properties:
        s: {$ref: '#/components/schemas/S'}
`))
	require.NoError(t, err)

	schema := doc.Components.Schemas["T"].Value
	require.False(t, schemaUsesJSONSchema2020Features(schema))

	validator, err := schema.compileJSONSchema2020(newSchemaValidationSettings(EnableJSONSchema2020()))
	require.NoError(t, err)
	require.NotNil(t, validator)
}

func TestCopiedDefKeepsLocalRefWhenGeneratedIDCollides(t *testing.T) {
	t.Parallel()

	local := &Schema{Type: &Types{"string"}, MinLength: 2}
	box := &Schema{
		Type:     &Types{"object"},
		Required: []string{"name"},
		Defs: Schemas{
			"ref0": {Value: local},
		},
		Properties: Schemas{
			"name": {Ref: "#/$defs/ref0", Value: local},
		},
	}
	box.inheritDialect(draft07)
	local.inheritDialect(draft07)

	wrap := &Schema{
		Type:     &Types{"object"},
		Required: []string{"box"},
		Properties: Schemas{
			"box": {Ref: "#/components/schemas/Box", Value: box},
		},
	}
	wrap.inheritDialect(draft07)

	require.NoError(t, wrap.VisitJSON(map[string]any{"box": map[string]any{"name": "ab"}}, EnableJSONSchema2020()))
	require.Error(t, wrap.VisitJSON(map[string]any{"box": map[string]any{"name": "a"}}, EnableJSONSchema2020()))
}

func TestCompilationDoesNotRewriteRefLiteralsInConst(t *testing.T) {
	t.Parallel()

	var literal any = map[string]any{"$ref": "#/$defs/ref0"}
	target := &Schema{Const: &literal}
	wrap := &Schema{
		Type: &Types{"object"},
		Properties: Schemas{
			"s": {Ref: "#/components/schemas/S", Value: target},
		},
	}
	wrap.inheritDialect(draft07)
	target.inheritDialect(draft07)

	require.NoError(t, wrap.VisitJSON(map[string]any{"s": literal}, EnableJSONSchema2020()))
	require.Error(t, wrap.VisitJSON(map[string]any{"s": map[string]any{"$ref": jsonSchemaCompilationURL + "#/$defs/ref0"}}, EnableJSONSchema2020()))
}

func TestCopiedDraft04ComponentKeepsItsDialect(t *testing.T) {
	t.Parallel()

	target := &Schema{
		SchemaDialect: "http://json-schema.org/draft-04/schema#",
		PrefixItems:   SchemaRefs{{Value: &Schema{Type: &Types{"string"}}}},
	}
	wrap := &Schema{
		Type: &Types{"object"},
		Properties: Schemas{
			"v": {Ref: "#/components/schemas/V", Value: target},
		},
	}

	require.NoError(t, wrap.VisitJSON(map[string]any{"v": []any{1.0}}, EnableJSONSchema2020()))
	require.NoError(t, target.VisitJSON([]any{1.0}, EnableJSONSchema2020()))
}

func TestCompilationDoesNotRewriteComponentRefLiteralsInConst(t *testing.T) {
	t.Parallel()

	var literal any = map[string]any{"$ref": "#/components/schemas/S"}
	target := &Schema{Type: &Types{"string"}}
	holder := &Schema{
		Const: &literal,
		Properties: Schemas{
			"s": {Ref: "#/components/schemas/S", Value: target},
		},
	}
	wrap := &Schema{
		Type: &Types{"object"},
		Properties: Schemas{
			"h": {Ref: "#/components/schemas/H", Value: holder},
		},
	}

	require.NoError(t, wrap.VisitJSON(map[string]any{"h": literal}, EnableJSONSchema2020()))
	require.Error(t, wrap.VisitJSON(map[string]any{"h": map[string]any{"$ref": "#/$defs/ref0"}}, EnableJSONSchema2020()))
}
