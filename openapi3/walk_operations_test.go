package openapi3_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// walkOperationsSpec holds operations under paths (one of them an additional
// operation), in a webhook, in a callback declared under an operation, and in
// a callback in components that two operations reference.
var walkOperationsSpec = []byte(`
openapi: 3.2.0
info: {title: t, version: "1"}
paths:
  /pets:
    get:
      callbacks:
        onShared: {$ref: '#/components/callbacks/Shared'}
      responses:
        "200": {description: ok}
    post:
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              responses:
                "200": {description: ok}
        onShared: {$ref: '#/components/callbacks/Shared'}
      responses:
        "201": {description: created}
    additionalOperations:
      COPY:
        responses:
          "200": {description: ok}
webhooks:
  newPet:
    post:
      responses:
        "200": {description: ok}
components:
  callbacks:
    Shared:
      '{$request.body#/shared}':
        put:
          responses:
            "200": {description: ok}
`)

func TestWalkOperations(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkOperationsSpec)
	require.NoError(t, err)

	type visited struct {
		pointer   string
		container openapi3.OperationContainer
		key       string
		method    string
	}
	var got []visited
	require.NoError(t, doc.WalkOperations(func(jsonPointer string, visit openapi3.OperationVisit) error {
		require.NotNil(t, visit.Operation)
		require.NotNil(t, visit.PathItem)
		got = append(got, visited{jsonPointer, visit.Container, visit.Key, visit.Method})
		return nil
	}))

	require.Equal(t, []visited{
		{"/components/callbacks/Shared/{$request.body#~1shared}/put", openapi3.OperationInCallbacks, "{$request.body#/shared}", "PUT"},
		{"/paths/~1pets/get", openapi3.OperationInPaths, "/pets", "GET"},
		{"/paths/~1pets/post", openapi3.OperationInPaths, "/pets", "POST"},
		{"/paths/~1pets/post/callbacks/onEvent/{$request.body#~1url}/post", openapi3.OperationInCallbacks, "{$request.body#/url}", "POST"},
		{"/paths/~1pets/additionalOperations/COPY", openapi3.OperationInPaths, "/pets", "COPY"},
		{"/webhooks/newPet/post", openapi3.OperationInWebhooks, "newPet", "POST"},
	}, got)
}

func TestWalkOperations_VisitHoldsTheOperation(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkOperationsSpec)
	require.NoError(t, err)

	pets := doc.Paths.Value("/pets")
	require.NoError(t, doc.WalkOperations(func(jsonPointer string, visit openapi3.OperationVisit) error {
		if jsonPointer == "/paths/~1pets/get" {
			require.Same(t, pets, visit.PathItem)
			require.Same(t, pets.Get, visit.Operation)
		}
		return nil
	}))
}

func TestWalkOperations_ErrorAborts(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkOperationsSpec)
	require.NoError(t, err)

	stop := errors.New("stop")
	calls := 0
	err = doc.WalkOperations(func(string, openapi3.OperationVisit) error {
		calls++
		return stop
	})
	require.ErrorIs(t, err, stop)
	require.Equal(t, 1, calls)
}

func TestWalkOperations_NilDoc(t *testing.T) {
	t.Parallel()

	var doc *openapi3.T
	require.NoError(t, doc.WalkOperations(func(string, openapi3.OperationVisit) error {
		t.Fatal("callback called for a nil document")
		return nil
	}))
}

func TestWalkOperations_CallbackCycle(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(callbackCycleSpec)
	require.NoError(t, err)

	var visited []string
	require.NoError(t, doc.WalkOperations(func(jsonPointer string, _ openapi3.OperationVisit) error {
		visited = append(visited, jsonPointer)
		return nil
	}))
	require.Equal(t, []string{
		"/components/callbacks/cb/{$request.body#~1u}/post",
		"/paths/~1x/post",
	}, visited)
}
