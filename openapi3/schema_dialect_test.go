package openapi3

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	draft07 = "http://json-schema.org/draft-07/schema#"
	draft19 = "https://json-schema.org/draft/2019-09/schema"
)

func TestSchemaDialect(t *testing.T) {
	t.Parallel()

	load := func(t *testing.T, spec string) Schemas {
		t.Helper()
		loader := NewLoader()
		doc, err := loader.LoadFromData([]byte(spec))
		require.NoError(t, err)
		return doc.Components.Schemas
	}

	t.Run("no dialect is declared", func(t *testing.T) {
		schemas := load(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A: {type: object, properties: {p: {type: string}}}
`)
		require.Empty(t, schemas["A"].Value.Dialect())
		require.Empty(t, schemas["A"].Value.Properties["p"].Value.Dialect())
	})

	t.Run("a schema inside another is in its dialect", func(t *testing.T) {
		schemas := load(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A:
      $schema: `+draft07+`
      properties:
        p:
          items: {type: string}
        q:
          $schema: `+draft19+`
          items: {type: string}
`)
		a := schemas["A"].Value
		require.Equal(t, draft07, a.Dialect())
		require.Equal(t, draft07, a.Properties["p"].Value.Dialect())
		require.Equal(t, draft07, a.Properties["p"].Value.Items.Value.Dialect())
		require.Equal(t, draft19, a.Properties["q"].Value.Dialect())
		require.Equal(t, draft19, a.Properties["q"].Value.Items.Value.Dialect())
	})

	t.Run("the document declares the dialect of its schemas", func(t *testing.T) {
		schemas := load(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: `+draft07+`
paths: {}
components:
  schemas:
    A: {properties: {p: {type: string}}}
    B: {$schema: `+draft19+`}
`)
		require.Equal(t, draft07, schemas["A"].Value.Dialect())
		require.Equal(t, draft07, schemas["A"].Value.Properties["p"].Value.Dialect())
		require.Equal(t, draft19, schemas["B"].Value.Dialect())
	})

	t.Run("a referenced schema is in the dialect of where it is written", func(t *testing.T) {
		schemas := load(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A:
      $schema: `+draft07+`
      properties:
        p: {$ref: '#/components/schemas/B'}
    B: {type: string}
`)
		require.Equal(t, draft07, schemas["A"].Value.Dialect())
		require.Empty(t, schemas["A"].Value.Properties["p"].Value.Dialect())
		require.Empty(t, schemas["B"].Value.Dialect())
	})

	t.Run("the keywords next to a $ref are in the dialect of the referring place", func(t *testing.T) {
		schemas := load(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A:
      $schema: `+draft07+`
      properties:
        p:
          $ref: '#/components/schemas/B'
          maxLength: 3
          properties:
            q: {type: string}
    B: {$schema: `+draft19+`, type: string}
`)
		p := schemas["A"].Value.Properties["p"].Value
		require.Equal(t, draft19, p.Dialect(), "the keywords of the referenced schema")

		require.Len(t, p.AllOf, 1)
		siblings := p.AllOf[0].Value
		require.Equal(t, draft07, siblings.Dialect())
		require.Equal(t, draft07, siblings.Properties["q"].Value.Dialect())

		require.Equal(t, draft19, schemas["B"].Value.Dialect())
	})

	// A $ref into the middle of a schema reaches the inner schema on its own.
	// The inner schema is in the dialect of the schema it is written inside,
	// whichever of the two the loader resolves first.
	for _, referrer := range []string{"0-before", "Z-after"} {
		t.Run("a $ref into the middle of a schema, from "+referrer, func(t *testing.T) {
			schemas := load(t, `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    `+referrer+`: {$ref: '#/components/schemas/A/properties/p'}
    A:
      $schema: `+draft07+`
      properties:
        p: {items: {type: string}}
`)
			require.Equal(t, draft07, schemas[referrer].Value.Dialect())
			require.Equal(t, draft07, schemas[referrer].Value.Items.Value.Dialect())
			require.Equal(t, draft07, schemas["A"].Value.Properties["p"].Value.Dialect())
		})
	}

	t.Run("a schema in another document is in the dialect of that document", func(t *testing.T) {
		files := map[string]string{
			"root.yaml": `
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: ` + draft07 + `
paths: {}
components:
  schemas:
    A: {$ref: 'other.yaml#/components/schemas/B'}
    C: {type: string}
`,
			"other.yaml": `
openapi: 3.1.0
info: {title: t, version: "1"}
jsonSchemaDialect: ` + draft19 + `
paths: {}
components:
  schemas:
    B: {properties: {p: {type: string}}}
`,
		}
		loader := NewLoader()
		loader.IsExternalRefsAllowed = true
		loader.ReadFromURIFunc = func(_ *Loader, uri *url.URL) ([]byte, error) {
			return []byte(files[uri.Path]), nil
		}
		doc, err := loader.LoadFromURI(&url.URL{Path: "root.yaml"})
		require.NoError(t, err)

		schemas := doc.Components.Schemas
		require.Equal(t, draft19, schemas["A"].Value.Dialect())
		require.Equal(t, draft19, schemas["A"].Value.Properties["p"].Value.Dialect())
		require.Equal(t, draft07, schemas["C"].Value.Dialect())
	})

	t.Run("a schema that no loader resolved has its own dialect", func(t *testing.T) {
		require.Empty(t, NewStringSchema().Dialect())
		require.Equal(t, draft07, (&Schema{SchemaDialect: draft07}).Dialect())
	})
}
