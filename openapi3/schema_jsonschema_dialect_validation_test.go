package openapi3_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

const (
	dialectDraft07     = "http://json-schema.org/draft-07/schema#"
	dialect202012      = "https://json-schema.org/draft/2020-12/schema"
	dialectOAS31Base   = "https://spec.openapis.org/oas/3.1/dialect/base"
	dialectUnknown     = "https://example.com/my-dialect"
	dialectLatestHTTP  = "http://json-schema.org/schema"
	dialectLatestHTTPS = "https://json-schema.org/schema"
)

func loadDocument(t *testing.T, spec string) *openapi3.T {
	t.Helper()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	return doc
}

func visitJSON2020(schema *openapi3.Schema, value any) error {
	return schema.VisitJSON(value, openapi3.EnableJSONSchema2020())
}

func TestJSONSchemaDialectIssue1472Table(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.1.0
info: {title: t, version: "1"}
%s
paths: {}
components:
  schemas:
    Tuple: {%s prefixItems: [{type: string}]}
`

	for _, c := range []struct {
		name    string
		top     string
		schema  string
		wantErr bool
		errHas  string
	}{
		{name: "none", wantErr: true},
		{name: "2020-12", schema: `$schema: "` + dialect202012 + `",`, wantErr: true},
		{name: "OAS base", schema: `$schema: "` + dialectOAS31Base + `",`, wantErr: true},
		{name: "unknown", schema: `$schema: "` + dialectUnknown + `",`, wantErr: true, errHas: "dialect"},
		{name: "draft-07 $schema", schema: `$schema: "` + dialectDraft07 + `",`},
		{name: "jsonSchemaDialect draft-07", top: `jsonSchemaDialect: "` + dialectDraft07 + `"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			doc := loadDocument(t, fmt.Sprintf(spec, c.top, c.schema))
			err := visitJSON2020(doc.Components.Schemas["Tuple"].Value, []any{1.0})
			if c.wantErr {
				require.Error(t, err)
				if c.errHas != "" {
					require.ErrorContains(t, err, c.errHas)
					require.ErrorContains(t, err, dialectUnknown)
				}
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestJSONSchemaUnknownDialectRejected(t *testing.T) {
	t.Parallel()

	t.Run("only type", func(t *testing.T) {
		doc := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A: {$schema: "`+dialectUnknown+`", type: string}
`)
		err := visitJSON2020(doc.Components.Schemas["A"].Value, "ok")
		require.Error(t, err)
		require.ErrorContains(t, err, "dialect")
		require.ErrorContains(t, err, dialectUnknown)
	})

	t.Run("$ref target", func(t *testing.T) {
		doc := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A: {$ref: '#/components/schemas/B'}
    B: {$schema: "`+dialectUnknown+`", type: string}
`)
		err := visitJSON2020(doc.Components.Schemas["A"].Value, "ok")
		require.Error(t, err)
		require.ErrorContains(t, err, "dialect")
		require.ErrorContains(t, err, dialectUnknown)

		parent := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Wrap:
      type: object
      properties:
        b: {$ref: '#/components/schemas/B'}
    B: {$schema: "`+dialectUnknown+`", type: string}
`)
		err = visitJSON2020(parent.Components.Schemas["Wrap"].Value, map[string]any{"b": "ok"})
		require.Error(t, err)
		require.ErrorContains(t, err, "dialect")
		require.ErrorContains(t, err, dialectUnknown)
	})
}

func TestJSONSchemaNestedPropertyInheritsDocumentDialect(t *testing.T) {
	t.Parallel()

	doc := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: `+dialectDraft07+`
paths: {}
components:
  schemas:
    A:
      properties:
        p:
          prefixItems: [{type: string}]
`)
	nested := doc.Components.Schemas["A"].Value.Properties["p"].Value
	require.Equal(t, dialectDraft07, nested.Dialect())
	require.NoError(t, visitJSON2020(nested, []any{1.0}))
}

func TestJSONSchemaRefToComponentOfAnotherDialect(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name   string
		id     string
		schema string
		top    string
		value  []any
		wantOK bool
	}{
		{name: "explicit draft-07 without $id", schema: `$schema: "` + dialectDraft07 + `",`, value: []any{1.0}, wantOK: true},
		{name: "explicit draft-07 with $id", id: `$id: "https://example.com/b",`, schema: `$schema: "` + dialectDraft07 + `",`, value: []any{1.0}, wantOK: true},
		{name: "inherited draft-07 without $id", top: `jsonSchemaDialect: "` + dialectDraft07 + `"`, value: []any{1.0}, wantOK: true},
		{name: "inherited draft-07 with $id", top: `jsonSchemaDialect: "` + dialectDraft07 + `"`, id: `$id: "https://example.com/b",`, value: []any{1.0}, wantOK: true},
		{name: "explicit 2020-12 without $id", schema: `$schema: "` + dialect202012 + `",`, value: []any{1.0}},
		{name: "explicit 2020-12 with $id", id: `$id: "https://example.com/b",`, schema: `$schema: "` + dialect202012 + `",`, value: []any{1.0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			doc := loadDocument(t, fmt.Sprintf(`
openapi: 3.1.0
info: {title: t, version: "1"}
%s
paths: {}
components:
  schemas:
    Wrap:
      type: object
      required: [b]
      properties:
        b: {$ref: '#/components/schemas/B'}
    B: {%s %s prefixItems: [{type: string}]}
`, c.top, c.id, c.schema))
			err := visitJSON2020(doc.Components.Schemas["Wrap"].Value, map[string]any{"b": c.value})
			if c.wantOK {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
		})
	}
}

func TestJSONSchemaDialectResourceChain(t *testing.T) {
	t.Parallel()

	doc := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: `+dialectDraft07+`
paths: {}
components:
  schemas:
    Root:
      $id: https://example.com/root
      type: object
      properties:
        head:
          prefixItems: [{type: string}]
        mid:
          $id: https://example.com/mid
          prefixItems: [{type: string}]
          properties:
            inner:
              $id: https://example.com/inner
              $schema: `+dialect202012+`
              prefixItems: [{type: string}]
`)
	root := doc.Components.Schemas["Root"].Value
	mid := root.Properties["mid"].Value
	inner := mid.Properties["inner"].Value

	require.Equal(t, dialectDraft07, root.Dialect())
	require.Equal(t, dialectDraft07, mid.Dialect())
	require.Equal(t, dialect202012, inner.Dialect())

	require.NoError(t, visitJSON2020(root.Properties["head"].Value, []any{1.0}))
	require.NoError(t, visitJSON2020(mid, []any{1.0}))
	require.Error(t, visitJSON2020(inner, []any{1.0}))
	require.NoError(t, visitJSON2020(root, map[string]any{
		"head": []any{1.0},
		"mid":  []any{1.0},
	}))
	require.Error(t, visitJSON2020(root, map[string]any{
		"mid": map[string]any{"inner": []any{1.0}},
	}))
}

func TestJSONSchemaRefSiblingStillAppliedIn31(t *testing.T) {
	t.Parallel()

	doc := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Base:
      type: string
      maxLength: 5
    Use:
      $ref: '#/components/schemas/Base'
      minLength: 3
`)
	use := doc.Components.Schemas["Use"].Value
	require.Error(t, visitJSON2020(use, "xx"))
	require.Error(t, visitJSON2020(use, "xxxxxx"))
	require.NoError(t, visitJSON2020(use, "xxxx"))
}

func TestJSONSchemaStandaloneWithoutSchemaKeeps202012(t *testing.T) {
	t.Parallel()

	schema := &openapi3.Schema{
		PrefixItems: openapi3.SchemaRefs{{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}}},
	}
	require.Empty(t, schema.Dialect())
	require.Error(t, visitJSON2020(schema, []any{1.0}))
	require.NoError(t, visitJSON2020(schema, []any{"a"}))
}

func TestJSONSchemaLatestMetaSchemaDialectIs202012(t *testing.T) {
	t.Parallel()

	for _, dialect := range []string{dialectLatestHTTP, dialectLatestHTTPS} {
		t.Run(dialect, func(t *testing.T) {
			schema := &openapi3.Schema{
				SchemaDialect: dialect,
				PrefixItems:   openapi3.SchemaRefs{{Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}}},
			}
			require.Error(t, visitJSON2020(schema, []any{1.0}))
			require.NoError(t, visitJSON2020(schema, []any{"a"}))
		})
	}
}

func TestJSONSchemaOAS30VisitJSONUnchangedWithout2020(t *testing.T) {
	t.Parallel()

	doc := loadDocument(t, `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Arr:
      type: array
      prefixItems:
        - type: string
`)
	schema := doc.Components.Schemas["Arr"].Value
	require.NoError(t, schema.VisitJSON([]any{1.0}))
	require.Error(t, visitJSON2020(schema, []any{1.0}))
}

func TestJSONSchemaNonDefaultDialectKeepsCompiledValidatorWithInternalRef(t *testing.T) {
	t.Parallel()

	doc := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: `+dialectDraft07+`
paths: {}
components:
  schemas:
    S: {type: string}
    T:
      prefixItems:
        - $ref: '#/components/schemas/S'
`)
	target := doc.Components.Schemas["T"].Value
	require.Equal(t, dialectDraft07, target.Dialect())
	require.NoError(t, visitJSON2020(target, []any{1.0}))
	require.NoError(t, visitJSON2020(target, []any{"ok"}))
}

func TestJSONSchemaSupportedDraftsAreAccepted(t *testing.T) {
	t.Parallel()

	for _, dialect := range []string{
		"http://json-schema.org/draft-04/schema",
		"https://json-schema.org/draft-04/schema#",
		"http://json-schema.org/draft-06/schema#",
		"https://json-schema.org/draft-07/schema",
		"http://json-schema.org/draft/2019-09/schema",
		"https://json-schema.org/draft/2019-09/schema#",
		dialect202012 + "#",
		dialectOAS31Base + "#",
	} {
		t.Run(dialect, func(t *testing.T) {
			schema := &openapi3.Schema{
				SchemaDialect: dialect,
				Type:          &openapi3.Types{"string"},
			}
			require.NoError(t, visitJSON2020(schema, "ok"))
			require.Error(t, visitJSON2020(schema, 1.0))
		})
	}
}

func TestJSONSchemaCopiedDefKeepsInternalRelativeRef(t *testing.T) {
	t.Parallel()

	doc := loadDocument(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: `+dialectDraft07+`
paths: {}
components:
  schemas:
    Wrap:
      type: object
      required: [box]
      properties:
        box: {$ref: '#/components/schemas/Box'}
    Box:
      type: object
      required: [name]
      properties:
        name: {$ref: '#/components/schemas/Name'}
        alias: {$ref: '#/components/schemas/Name'}
    Name:
      type: string
      minLength: 2
`)
	wrap := doc.Components.Schemas["Wrap"].Value
	require.NoError(t, visitJSON2020(wrap, map[string]any{"box": map[string]any{"name": "ab"}}))
	require.Error(t, visitJSON2020(wrap, map[string]any{"box": map[string]any{"name": "a"}}))
	require.NoError(t, visitJSON2020(wrap, map[string]any{"box": map[string]any{"name": "ab", "alias": "xy"}}))
	require.Error(t, visitJSON2020(wrap, map[string]any{"box": map[string]any{"name": "ab", "alias": "z"}}))
}
