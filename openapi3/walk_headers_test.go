package openapi3_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// walkHeadersSpec holds headers in components (one referenced from two
// responses), in a response of an operation, of a callback and of a webhook,
// in a response in components, and in an encoding of a request body.
var walkHeadersSpec = []byte(`
openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /pets:
    get:
      responses:
        "200":
          description: ok
          headers:
            X-Rate-Limit: {$ref: '#/components/headers/RateLimit'}
            X-Inline: {schema: {type: string}}
        "404": {$ref: '#/components/responses/NotFound'}
    post:
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                photo: {type: string}
            encoding:
              photo:
                headers:
                  X-Photo: {schema: {type: string}}
      callbacks:
        onEvent:
          '{$request.body#/url}':
            post:
              responses:
                "200":
                  description: ok
                  headers:
                    X-Callback: {schema: {type: string}}
      responses:
        "201":
          description: created
          headers:
            X-Rate-Limit: {$ref: '#/components/headers/RateLimit'}
webhooks:
  newPet:
    post:
      responses:
        "200":
          description: ok
          headers:
            X-Webhook: {schema: {type: string}}
components:
  headers:
    RateLimit: {schema: {type: integer}}
  responses:
    NotFound:
      description: not found
      headers:
        X-Reason: {schema: {type: string}}
`)

func TestWalkHeaders(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkHeadersSpec)
	require.NoError(t, err)

	type visited struct {
		pointer   string
		container openapi3.HeaderContainer
		name      string
	}
	var got []visited
	require.NoError(t, doc.WalkHeaders(func(jsonPointer string, visit openapi3.HeaderVisit) error {
		require.NotNil(t, visit.Header)
		require.NotNil(t, visit.Header.Value)
		got = append(got, visited{jsonPointer, visit.Container, visit.Name})
		return nil
	}))

	// RateLimit and the headers of NotFound are visited once, in components,
	// though responses of operations reference them.
	require.Equal(t, []visited{
		{"/components/headers/RateLimit", openapi3.HeaderInComponents, "RateLimit"},
		{"/components/responses/NotFound/headers/X-Reason", openapi3.HeaderInResponses, "X-Reason"},
		{"/paths/~1pets/get/responses/200/headers/X-Inline", openapi3.HeaderInResponses, "X-Inline"},
		{"/paths/~1pets/post/requestBody/content/multipart~1form-data/encoding/photo/headers/X-Photo", openapi3.HeaderInEncodings, "X-Photo"},
		{"/paths/~1pets/post/callbacks/onEvent/{$request.body#~1url}/post/responses/200/headers/X-Callback", openapi3.HeaderInResponses, "X-Callback"},
		{"/webhooks/newPet/post/responses/200/headers/X-Webhook", openapi3.HeaderInResponses, "X-Webhook"},
	}, got)
}

func TestWalkHeaders_ErrorAborts(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(walkHeadersSpec)
	require.NoError(t, err)

	stop := errors.New("stop")
	calls := 0
	err = doc.WalkHeaders(func(string, openapi3.HeaderVisit) error {
		calls++
		return stop
	})
	require.ErrorIs(t, err, stop)
	require.Equal(t, 1, calls)
}

func TestWalkHeaders_NilDoc(t *testing.T) {
	t.Parallel()

	var doc *openapi3.T
	require.NoError(t, doc.WalkHeaders(func(string, openapi3.HeaderVisit) error {
		t.Fatal("callback called for a nil document")
		return nil
	}))
}
