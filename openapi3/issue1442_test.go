package openapi3

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const issue1442NestedIDComponentRefSpec = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Inner:
      $id: inner
      $dynamicAnchor: foo
      title: inner
      additionalProperties:
        $dynamicRef: "#foo"
    Case:
      $id: https://test.json-schema.org/dynamic-ref-with-multiple-paths/main
      $defs:
        inner:
          $ref: "#/components/schemas/Inner"
      if:
        propertyNames:
          pattern: "^[a-m]"
      then:
        title: any type of node
        $id: anyLeafNode
        $dynamicAnchor: foo
        $ref: "#/components/schemas/Inner"
      else:
        title: integer node
        $id: integerNode
        $dynamicAnchor: foo
        type: [object, integer]
        $ref: "#/components/schemas/Inner"
`

func loadIssue1442Schema(t *testing.T, spec, name string) *Schema {
	t.Helper()
	loader := NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	ref := doc.Components.Schemas[name]
	require.NotNil(t, ref)
	require.NotNil(t, ref.Value)
	return ref.Value
}

func requireValidationError(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	msg := err.Error()
	require.NotContains(t, msg, "failed to compile")
	require.NotContains(t, msg, "json-pointer")
}

func TestIssue1442NestedIDComponentRefVisitJSON(t *testing.T) {
	t.Parallel()

	schema := loadIssue1442Schema(t, issue1442NestedIDComponentRefSpec, "Case")
	opt := EnableJSONSchema2020()

	require.NoError(t, schema.VisitJSON(map[string]any{"alpha": 1.1}, opt))
	require.NoError(t, schema.VisitJSON(map[string]any{"alpha": map[string]any{"beta": 2.2}}, opt))

	requireValidationError(t, schema.VisitJSON(map[string]any{"november": 1.1}, opt))
	requireValidationError(t, schema.VisitJSON(map[string]any{"november": map[string]any{"oscar": 2.2}}, opt))
}

func TestIssue1442NestedIDComponentRefCompiles(t *testing.T) {
	t.Parallel()

	schema := loadIssue1442Schema(t, issue1442NestedIDComponentRefSpec, "Case")
	validator, err := schema.compileJSONSchema2020(newSchemaValidationSettings(EnableJSONSchema2020()))
	require.NoError(t, err)
	require.NotNil(t, validator)
}

func TestIssue1442NestedIDLocalDefsRef0StillApplies(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Inner:
      type: string
      minLength: 2
    Wrap:
      type: object
      $defs:
        ref0:
          type: integer
          minimum: 10
      properties:
        local:
          type: integer
          minimum: 10
        nested:
          $id: nestedValue
          $ref: "#/components/schemas/Inner"
`
	schema := loadIssue1442Schema(t, spec, "Wrap")
	require.Contains(t, schema.Defs, "ref0")
	require.NotNil(t, schema.Defs["ref0"].Value)
	// The OpenAPI loader resolves fragments from the document root, so a
	// schema-local "#/$defs/ref0" is attached after load. Compilation still
	// sees that fragment next to the copied component $defs.
	schema.Properties["local"] = &SchemaRef{Ref: "#/$defs/ref0", Value: schema.Defs["ref0"].Value}
	opt := EnableJSONSchema2020()

	require.NoError(t, schema.VisitJSON(map[string]any{"local": 10, "nested": "ok"}, opt))

	localErr := schema.VisitJSON(map[string]any{"local": "hello", "nested": "ok"}, opt)
	requireValidationError(t, localErr)
	var schemaErr *SchemaError
	require.ErrorAs(t, localErr, &schemaErr)
	require.NotNil(t, schemaErr.Schema)
	require.Equal(t, schema.Defs["ref0"].Value, schemaErr.Schema)

	requireValidationError(t, schema.VisitJSON(map[string]any{"local": 10, "nested": "x"}, opt))
}

func TestIssue1442LocalDefsEscapedPointerKey(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Inner:
      type: string
    Wrap:
      type: object
      $defs:
        a/b:
          type: integer
          minimum: 10
      properties:
        local:
          type: integer
        nested:
          $id: nestedValue
          $ref: "#/components/schemas/Inner"
`
	schema := loadIssue1442Schema(t, spec, "Wrap")
	require.Contains(t, schema.Defs, "a/b")
	schema.Properties["local"] = &SchemaRef{Ref: "#/$defs/a~1b", Value: schema.Defs["a/b"].Value}

	err := schema.VisitJSON(map[string]any{"local": "hello", "nested": "ok"}, EnableJSONSchema2020())
	requireValidationError(t, err)
	var schemaErr *SchemaError
	require.ErrorAs(t, err, &schemaErr)
	require.Equal(t, schema.Defs["a/b"].Value, schemaErr.Schema)
}

func TestIssue1442DynamicRefSameDocument(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Strings:
      type: array
      items:
        $dynamicRef: "#items"
      $defs:
        str:
          $dynamicAnchor: items
          type: string
`
	schema := loadIssue1442Schema(t, spec, "Strings")
	opt := EnableJSONSchema2020()

	require.NoError(t, schema.VisitJSON([]any{"a", "b"}, opt))
	requireValidationError(t, schema.VisitJSON(42, opt))
}

func TestIssue1442OAS30VisitJSONUnchanged(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Name:
      type: string
      minLength: 2
`
	schema := loadIssue1442Schema(t, spec, "Name")
	require.NoError(t, schema.VisitJSON("ok"))
	require.Error(t, schema.VisitJSON("x"))
	require.Error(t, schema.VisitJSON(42))
}
