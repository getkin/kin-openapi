package openapi3

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoaderSchemaID(t *testing.T) {
	t.Parallel()

	const spec = `openapi: 3.1.1
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Pet:
      $id: https://example.com/schemas/pet
      type: object
      properties:
        tag: {$ref: tag}
    Tag:
      $id: https://example.com/schemas/tag
      type: object
      required: [label]
`
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tag"), []byte("type: object\nrequired: [colour]\n"), 0o600))
	location := &url.URL{Path: filepath.ToSlash(filepath.Join(dir, "openapi.yaml"))}
	loader := NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = ReadFromFile
	doc, err := loader.LoadFromDataWithPath([]byte(spec), location)
	require.NoError(t, err)
	require.NoError(t, doc.Validate(loader.Context))
	pet := doc.Components.Schemas["Pet"].Value
	tag := pet.Properties["tag"]
	require.Same(t, doc.Components.Schemas["Tag"].Value, tag.Value)
	require.Equal(t, "tag", tag.Ref)
	require.Equal(t, "https://example.com/schemas/tag", tag.RefPath().String())
	require.NoError(t, pet.VisitJSON(map[string]any{"tag": map[string]any{"label": "good"}}, EnableJSONSchema2020()))
	require.Error(t, pet.VisitJSON(map[string]any{"tag": map[string]any{"colour": "red"}}, EnableJSONSchema2020()))

	// A 3.0 document still resolves against its file, ignoring $id.
	legacy := NewLoader()
	legacy.ReadFromURIFunc = ReadFromFile
	doc, err = legacy.LoadFromDataWithPath([]byte(strings.Replace(spec, "3.1.1", "3.0.3", 1)), location)
	require.NoError(t, err)
	require.Equal(t, []string{"colour"}, doc.Components.Schemas["Pet"].Value.Properties["tag"].Value.Required)
}

func TestLoaderSchemaIDDialect(t *testing.T) {
	t.Parallel()

	loader := NewLoader()
	doc, err := loader.LoadFromData([]byte(`openapi: 3.1.1
jsonSchemaDialect: ` + draft19 + `
components:
  schemas:
    Parent:
      $id: https://example.com/parent
      $schema: ` + draft07 + `
      properties:
        child: {$ref: child}
    Target:
      $id: https://example.com/child
      type: string
`))
	require.NoError(t, err)
	parent := doc.Components.Schemas["Parent"].Value
	require.Equal(t, draft07, parent.Dialect())
	require.Equal(t, draft19, parent.Properties["child"].Value.Dialect())
}

func TestLoaderSchemaIDScope(t *testing.T) {
	t.Parallel()

	loader := NewLoader()
	doc, err := loader.LoadFromData([]byte(`openapi: 3.1.1
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Alias: {$ref: '#/components/schemas/Parent/properties/child/properties/tag'}
    Parent:
      $id: https://example.com/parent
      properties:
        child:
          $id: nested/child
          properties:
            tag: {$ref: tag}
            self: {$ref: '#'}
        sibling: {$ref: tag}
        alias: {$id: nested/alias, $ref: 'tag#/$defs/code'}
    Tag:
      $id: https://example.com/tag
      type: string
    NestedTag:
      $id: https://example.com/nested/tag
      $defs:
        code: {type: integer}
`))
	require.NoError(t, err)
	schemas := doc.Components.Schemas
	props := schemas["Parent"].Value.Properties
	child := props["child"].Value
	require.Same(t, child, child.Properties["self"].Value)
	require.Same(t, schemas["NestedTag"].Value, schemas["Alias"].Value)
	require.Same(t, schemas["NestedTag"].Value, child.Properties["tag"].Value)
	require.Same(t, schemas["Tag"].Value, props["sibling"].Value)
	require.Equal(t, &Types{"integer"}, props["alias"].Value.Type)
}

func TestLoaderSchemaIDExternal(t *testing.T) {
	t.Parallel()

	const spec = `openapi: 3.1.1
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Pet:
      $id: schemas/pet
      properties:
        tag: {$ref: tag}
`
	loader := NewLoader()
	_, err := loader.LoadFromData([]byte(spec))
	var refused *DisallowedExternalRefError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, "tag", refused.Ref)

	loader.ReadFromURIFunc = (&multipleSourceLoaderExample{Sources: map[string][]byte{
		"spec/schemas/tag": []byte(`type: string`),
		"spec/external": []byte(`$id: schemas/external
properties:
  label: {$ref: tag}
`),
	}}).LoadFromURI
	doc, err := loader.LoadFromDataWithPath([]byte(spec), &url.URL{Path: "spec/openapi.yaml"})
	require.NoError(t, err)
	require.Equal(t, &Types{"string"}, doc.Components.Schemas["Pet"].Value.Properties["tag"].Value.Type)

	// A whole-file schema gets its own scope relative to the file's location.
	doc, err = loader.LoadFromDataWithPath([]byte(`openapi: 3.1.1
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    External: {$ref: external}
`), &url.URL{Path: "spec/other.yaml"})
	require.NoError(t, err)
	require.Equal(t, &Types{"string"}, doc.Components.Schemas["External"].Value.Properties["label"].Value.Type)

	// A remote $id alone must not turn a relative file read into a request.
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = func(*Loader, *url.URL) ([]byte, error) {
		t.Fatal("unexpected external read")
		return nil, nil
	}
	_, err = loader.LoadFromData([]byte(strings.Replace(spec, "schemas/pet", "https://example.com/schemas/pet", 1)))
	require.ErrorAs(t, err, &refused)
}
