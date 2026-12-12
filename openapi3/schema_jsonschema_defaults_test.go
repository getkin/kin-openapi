package openapi3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestJSONSchema2020SetsDefaults(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Job:
      type: object
      properties:
        name: {type: string}
        timeout: {type: integer, default: 30}
        note: {type: [string, "null"], default: none}
        id: {type: string, readOnly: true, default: generated}
        options:
          type: object
          default: {}
          properties:
            retries: {type: integer, default: 3}
        steps:
          type: array
          items:
            type: object
            properties:
              kind: {type: string, default: run}
        pair:
          type: array
          prefixItems:
            - {type: object, properties: {first: {type: boolean, default: true}}}
          items: {type: object, properties: {rest: {type: boolean, default: false}}}
        labels:
          type: object
          patternProperties:
            "^x-": {type: object, properties: {vendor: {type: boolean, default: true}}}
          additionalProperties:
            type: object
            properties:
              shown: {type: boolean, default: true}
        base:
          allOf:
            - {type: object, properties: {inherited: {type: integer, default: 1}}}
        pet:
          oneOf:
            - $ref: "#/components/schemas/Cat"
            - $ref: "#/components/schemas/Dog"
          discriminator:
            propertyName: kind
            mapping:
              cat: "#/components/schemas/Cat"
              dog: "#/components/schemas/Dog"
        shape:
          oneOf:
            - {type: object, required: [radius], properties: {radius: {type: number}, unit: {type: string, default: cm}}}
            - {type: object, required: [side], properties: {side: {type: number}, unit: {type: string, default: mm}}}
        either:
          anyOf:
            - {type: object, required: [a], properties: {a: {type: string}, from: {type: string, default: a}}}
            - {type: object, properties: {from: {type: string, default: b}}}
        mode:
          type: object
          if: {properties: {fast: {const: true}}, required: [fast]}
          then: {properties: {level: {type: integer, default: 1}}}
          else: {properties: {level: {type: integer, default: 9}}}
    Cat:
      type: object
      required: [kind]
      properties:
        kind: {const: cat}
        lives: {type: integer, default: 9}
    Dog:
      type: object
      required: [kind]
      properties:
        kind: {const: dog}
        barks: {type: boolean, default: true}
`

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(loader.Context))
	job := doc.Components.Schemas["Job"].Value

	for _, tc := range []struct {
		name     string
		value    map[string]any
		expected map[string]any
	}{
		{
			name:  "top level, nested in a default, and a present null kept",
			value: map[string]any{"note": nil},
			expected: map[string]any{"timeout": float64(30), "note": nil,
				"options": map[string]any{"retries": float64(3)}},
		},
		{
			name: "items, prefixItems, patternProperties and additionalProperties",
			value: map[string]any{
				"steps":  []any{map[string]any{}, map[string]any{"kind": "stop"}},
				"pair":   []any{map[string]any{}, map[string]any{}},
				"labels": map[string]any{"x-a": map[string]any{}, "b": map[string]any{}},
			},
			expected: map[string]any{"timeout": float64(30), "note": "none",
				"options": map[string]any{"retries": float64(3)},
				"steps":   []any{map[string]any{"kind": "run"}, map[string]any{"kind": "stop"}},
				"pair":    []any{map[string]any{"first": true}, map[string]any{"rest": false}},
				"labels":  map[string]any{"x-a": map[string]any{"vendor": true}, "b": map[string]any{"shown": true}},
			},
		},
		{
			name: "allOf, the matching oneOf members and the first matching anyOf member",
			value: map[string]any{
				"base":   map[string]any{},
				"pet":    map[string]any{"kind": "dog"},
				"shape":  map[string]any{"side": float64(2)},
				"either": map[string]any{"a": "x"},
			},
			expected: map[string]any{"timeout": float64(30), "note": "none",
				"options": map[string]any{"retries": float64(3)},
				"base":    map[string]any{"inherited": float64(1)},
				"pet":     map[string]any{"kind": "dog", "barks": true},
				"shape":   map[string]any{"side": float64(2), "unit": "mm"},
				"either":  map[string]any{"a": "x", "from": "a"},
			},
		},
		{
			name:  "then",
			value: map[string]any{"mode": map[string]any{"fast": true}},
			expected: map[string]any{"timeout": float64(30), "note": "none",
				"options": map[string]any{"retries": float64(3)},
				"mode":    map[string]any{"fast": true, "level": float64(1)}},
		},
		{
			name:  "else",
			value: map[string]any{"mode": map[string]any{}},
			expected: map[string]any{"timeout": float64(30), "note": "none",
				"options": map[string]any{"retries": float64(3)},
				"mode":    map[string]any{"level": float64(9)}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defaultsSet := false
			err := job.VisitJSON(tc.value, openapi3.EnableJSONSchema2020(), openapi3.VisitAsRequest(),
				openapi3.DefaultsSet(func() { defaultsSet = true }))
			require.NoError(t, err)
			require.True(t, defaultsSet)
			require.Equal(t, tc.expected, tc.value)
		})
	}

	t.Run("not on a value that fails validation", func(t *testing.T) {
		value := map[string]any{"timeout": "soon"}
		err := job.VisitJSON(value, openapi3.EnableJSONSchema2020(), openapi3.VisitAsRequest(),
			openapi3.DefaultsSet(func() {}))
		require.ErrorContains(t, err, "timeout")
		require.Equal(t, map[string]any{"timeout": "soon"}, value)
	})

	t.Run("not without DefaultsSet", func(t *testing.T) {
		value := map[string]any{}
		require.NoError(t, job.VisitJSON(value, openapi3.EnableJSONSchema2020(), openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{}, value)
	})

	t.Run("readOnly skipped in a request, set in a response", func(t *testing.T) {
		value := map[string]any{}
		require.NoError(t, job.VisitJSON(value, openapi3.EnableJSONSchema2020(), openapi3.VisitAsResponse(),
			openapi3.DefaultsSet(func() {})))
		require.Equal(t, "generated", value["id"])
	})

	t.Run("through the validator cache", func(t *testing.T) {
		cache := &openapi3.JSONSchema2020Cache{}
		for range 2 {
			value := map[string]any{"pet": map[string]any{"kind": "cat"}}
			require.NoError(t, job.VisitJSON(value, openapi3.EnableJSONSchema2020(), openapi3.VisitAsRequest(),
				openapi3.WithJSONSchema2020Cache(cache), openapi3.DefaultsSet(func() {})))
			require.Equal(t, map[string]any{"kind": "cat", "lives": float64(9)}, value["pet"])
		}
	})
}

func TestJSONSchema2020SetsDefaultsSafely(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Node:
      type: object
      properties:
        kind: {const: node}
        next: {$ref: "#/components/schemas/Node", default: {}}
    Tree:
      type: object
      properties:
        kind: {const: tree}
        children: {type: array, default: [{}], items: {$ref: "#/components/schemas/Tree"}}
    Either:
      type: object
      oneOf:
        - {required: [a], properties: {b: {default: 1}}}
        - {required: [b]}
    Generated: {type: string, readOnly: true, default: gen}
    Referred:
      type: object
      properties:
        kind: {const: referred}
        r: {$ref: "#/components/schemas/Generated"}
    Patterned:
      type: object
      patternProperties:
        "^x": {properties: {k: {default: one}}}
        "^xy": {properties: {k: {default: two}}}
        "^xyz": {properties: {k: {default: three}}}
    Precedence:
      type: object
      allOf:
        - {properties: {k: {default: fromAllOf}}}
      oneOf:
        - {properties: {k: {default: fromOneOf}}}
    Branch:
      type: object
      allOf:
        - {properties: {a: {type: integer, default: 1}}}
      oneOf:
        - {required: [a], properties: {x: {type: string, default: A}}}
        - {not: {required: [a]}, properties: {x: {type: string, default: B}}}
    Bounded:
      type: object
      maxProperties: 1
      properties:
        a: {type: string}
        b: {type: string, default: z}
    Hidden:
      type: object
      properties:
        secret: {type: string, writeOnly: true, default: s}
        shown: {type: [string, "null"], default: v}
    Dependent:
      type: object
      properties:
        a: {type: integer}
      dependentSchemas:
        a: {properties: {b: {type: integer, default: 2}}}
    Referring:
      type: object
      properties:
        note: {type: string, default: none}
        other: {$ref: "#/components/schemas/Bounded"}
`

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	schema := func(name string) *openapi3.Schema { return doc.Components.Schemas[name].Value }
	visit := func(name string, value map[string]any, opts ...openapi3.SchemaValidationOption) error {
		opts = append([]openapi3.SchemaValidationOption{openapi3.EnableJSONSchema2020(), openapi3.DefaultsSet(func() {})}, opts...)
		return schema(name).VisitJSON(value, opts...)
	}

	t.Run("a default that refers back to its schema", func(t *testing.T) {
		value := map[string]any{}
		require.NoError(t, visit("Node", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"next": map[string]any{"next": map[string]any{}}}, value)

		value = map[string]any{}
		require.NoError(t, visit("Tree", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"children": []any{map[string]any{"children": []any{map[string]any{}}}}}, value)
	})

	t.Run("oneOf before allOf, as visitJSON", func(t *testing.T) {
		value := map[string]any{}
		require.NoError(t, visit("Precedence", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"k": "fromOneOf"}, value)
	})

	t.Run("the branch the value as sent matches", func(t *testing.T) {
		value := map[string]any{}
		require.NoError(t, visit("Branch", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"a": float64(1), "x": "B"}, value)
	})

	t.Run("a value valid as sent is accepted without the defaults that would break it", func(t *testing.T) {
		value := map[string]any{"a": "x"}
		require.NoError(t, visit("Bounded", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"a": "x"}, value)

		value = map[string]any{"a": float64(1)}
		require.NoError(t, visit("Either", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"a": float64(1)}, value)
	})

	t.Run("readOnly on a $ref target", func(t *testing.T) {
		value := map[string]any{}
		require.NoError(t, visit("Referred", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{}, value)
	})

	t.Run("overlapping patternProperties in pattern order", func(t *testing.T) {
		for range 10 {
			value := map[string]any{"xyz": map[string]any{}}
			require.NoError(t, visit("Patterned", value, openapi3.VisitAsRequest()))
			require.Equal(t, map[string]any{"xyz": map[string]any{"k": "one"}}, value)
		}
	})

	t.Run("writeOnly skipped in a response, and only with a direction", func(t *testing.T) {
		value := map[string]any{}
		require.NoError(t, visit("Hidden", value, openapi3.VisitAsResponse()))
		require.Equal(t, map[string]any{"shown": "v"}, value)

		value = map[string]any{}
		require.NoError(t, visit("Hidden", value))
		require.Equal(t, map[string]any{}, value)
	})

	t.Run("dependentSchemas", func(t *testing.T) {
		value := map[string]any{"a": float64(1)}
		require.NoError(t, visit("Dependent", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"a": float64(1), "b": float64(2)}, value)
	})

	t.Run("a schema left to the built-in validator sets them as for OpenAPI 3.0", func(t *testing.T) {
		value := map[string]any{"other": map[string]any{}}
		require.NoError(t, visit("Referring", value, openapi3.VisitAsRequest()))
		require.Equal(t, map[string]any{"note": "none", "other": map[string]any{"b": "z"}}, value)
	})
}
