package openapi2conv_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

// TestFormBodyWithoutSchema pins that a form body that leaves out its schema,
// which is optional, converts to an operation without form fields.
func TestFormBodyWithoutSchema(t *testing.T) {
	t.Parallel()

	for name, content := range map[string]string{
		"multipart":    `{"multipart/form-data": {}}`,
		"urlencoded":   `{"application/x-www-form-urlencoded": {}}`,
		"null":         `{"multipart/form-data": null}`,
		"example only": `{"multipart/form-data": {"example": {"status": "on"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc2 := convertRequestBody(t, content, `{}`)
			require.Empty(t, doc2.Paths["/upload"].Post.Parameters)
			require.Len(t, doc2.Paths["/upload"].Post.Consumes, 1)
		})
		t.Run(name+" in components", func(t *testing.T) {
			t.Parallel()

			doc2 := convertRequestBody(t, `{"text/plain": {}}`, `{"Form": {"content": `+content+`}}`)
			require.Empty(t, doc2.Parameters)
			require.Len(t, doc2.Consumes, 1)
		})
	}

	t.Run("next to a JSON body", func(t *testing.T) {
		t.Parallel()

		doc2 := convertRequestBody(t, `{"multipart/form-data": {}, "application/json": {"schema": {"type": "object"}}}`, `{}`)
		operation := doc2.Paths["/upload"].Post
		require.Len(t, operation.Parameters, 1)
		require.Equal(t, "body", operation.Parameters[0].In)
		require.Equal(t, []string{"application/json", "multipart/form-data"}, operation.Consumes)
	})
}

// convertRequestBody converts a valid document whose only operation has a
// request body with the given content.
func convertRequestBody(t *testing.T, content, sharedBodies string) *openapi2.T {
	t.Helper()

	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(`{
	"openapi": "3.0.3",
	"info": {"title": "Example", "version": "1"},
	"paths": {"/upload": {"post": {
		"requestBody": {"content": ` + content + `},
		"responses": {"200": {"description": "OK"}}
	}}},
	"components": {"requestBodies": ` + sharedBodies + `}
}`))
	require.NoError(t, err)
	require.NoError(t, doc3.Validate(t.Context()))

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)
	return doc2
}

// TestFromV3RequestBodyFormDataWithoutSchema covers each missing value on its
// own, the unresolved reference of a document built in code included.
func TestFromV3RequestBodyFormDataWithoutSchema(t *testing.T) {
	t.Parallel()

	for name, mediaType := range map[string]*openapi3.MediaType{
		"no media type":        nil,
		"no schema":            {},
		"unresolved reference": {Schema: &openapi3.SchemaRef{Ref: "#/components/schemas/Form"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			require.Empty(t, openapi2conv.FromV3RequestBodyFormData(mediaType))
		})
	}
}
