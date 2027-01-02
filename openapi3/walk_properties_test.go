package openapi3_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// walkPropertiesSpec holds properties in a component schema, in a nested
// object, in an inline request schema, and two properties that reference the
// same component schema.
var walkPropertiesSpec = []byte(`
openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                pet: {$ref: '#/components/schemas/Pet'}
                note: {type: string}
      responses:
        "200": {description: ok}
components:
  schemas:
    Pet:
      type: object
      required: [name]
      properties:
        name: {type: string}
        owner:
          type: object
          properties:
            a/b: {type: string}
        friend: {$ref: '#/components/schemas/Pet'}
`)

func TestWalkProperties(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkPropertiesSpec)
	require.NoError(t, err)

	var got []string
	require.NoError(t, doc.WalkProperties(func(jsonPointer string, visit openapi3.PropertyVisit) error {
		require.NotNil(t, visit.Parent)
		require.Same(t, visit.Parent.Properties[visit.Name], visit.Property)
		got = append(got, jsonPointer)
		return nil
	}))

	// Pet is visited once, in components, so its properties are too. The
	// two properties that reference Pet are each visited.
	require.Equal(t, []string{
		"/components/schemas/Pet/properties/friend",
		"/components/schemas/Pet/properties/name",
		"/components/schemas/Pet/properties/owner",
		"/components/schemas/Pet/properties/owner/properties/a~1b",
		"/paths/~1pets/post/requestBody/content/application~1json/schema/properties/note",
		"/paths/~1pets/post/requestBody/content/application~1json/schema/properties/pet",
	}, got)
}

func TestWalkProperties_ParentTellsRequired(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkPropertiesSpec)
	require.NoError(t, err)

	var required []string
	require.NoError(t, doc.WalkProperties(func(jsonPointer string, visit openapi3.PropertyVisit) error {
		for _, name := range visit.Parent.Required {
			if name == visit.Name {
				required = append(required, jsonPointer)
			}
		}
		return nil
	}))
	require.Equal(t, []string{"/components/schemas/Pet/properties/name"}, required)
}

func TestWalkProperties_ErrorAborts(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkPropertiesSpec)
	require.NoError(t, err)

	stop := errors.New("stop")
	calls := 0
	err = doc.WalkProperties(func(string, openapi3.PropertyVisit) error {
		calls++
		return stop
	})
	require.ErrorIs(t, err, stop)
	require.Equal(t, 1, calls)
}

func TestWalkProperties_NilDoc(t *testing.T) {
	t.Parallel()

	var doc *openapi3.T
	require.NoError(t, doc.WalkProperties(func(string, openapi3.PropertyVisit) error {
		t.Fatal("callback called for a nil document")
		return nil
	}))
}
