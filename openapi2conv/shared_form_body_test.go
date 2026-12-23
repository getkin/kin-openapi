package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

// TestSharedFormBody pins that an operation using a form body from components
// gets the form's fields, as there is no single parameter to refer to, and that
// the result converts back.
func TestSharedFormBody(t *testing.T) {
	t.Parallel()

	const form = `{"schema": {
		"type": "object",
		"required": ["note"],
		"properties": {"note": {"type": "string"}, "size": {"type": "integer"}}
	}}`
	for name, test := range map[string]struct {
		bodies   string
		consumes []string
	}{
		"multipart": {
			bodies:   `{"Upload": {"content": {"multipart/form-data": ` + form + `}}}`,
			consumes: []string{"multipart/form-data"},
		},
		"urlencoded": {
			bodies:   `{"Upload": {"content": {"application/x-www-form-urlencoded": ` + form + `}}}`,
			consumes: []string{"application/x-www-form-urlencoded"},
		},
		"next to a JSON body": {
			bodies:   `{"Upload": {"content": {"application/json": {}, "multipart/form-data": ` + form + `}}}`,
			consumes: []string{"application/json", "multipart/form-data"},
		},
		"through another reference": {
			bodies: `{
				"Form": {"content": {"multipart/form-data": ` + form + `}},
				"Upload": {"$ref": "#/components/requestBodies/Form"}
			}`,
			consumes: []string{"multipart/form-data"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc2 := fromV3WithSharedBodies(t, test.bodies)
			operation := doc2.Paths["/upload"].Post
			require.Equal(t, openapi2.Parameters{
				{In: "formData", Name: "note", Type: &openapi3.Types{"string"}, Required: true, Extensions: map[string]any{}},
				{In: "formData", Name: "size", Type: &openapi3.Types{"integer"}, Extensions: map[string]any{}},
			}, operation.Parameters)
			require.Equal(t, test.consumes, operation.Consumes)

			// Through JSON, as a user of the converted document reads it.
			data, err := json.Marshal(doc2)
			require.NoError(t, err)
			var reread openapi2.T
			require.NoError(t, json.Unmarshal(data, &reread))
			doc3, err := openapi2conv.ToV3(&reread)
			require.NoError(t, err)
			for _, contentType := range test.consumes {
				schema := doc3.Paths.Value("/upload").Post.RequestBody.Value.Content[contentType].Schema.Value
				require.Len(t, schema.Properties, 2)
				require.Equal(t, []string{"note"}, schema.Required)
			}
		})
	}
}

// TestSharedFormBodyWithoutFields pins that a shared form without fields leaves
// no reference behind, as nothing is kept under its name.
func TestSharedFormBodyWithoutFields(t *testing.T) {
	t.Parallel()

	for name, mediaType := range map[string]string{
		"no properties": `{"schema": {"type": "object"}}`,
		"no schema":     `{}`,
		"null":          `null`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc2 := fromV3WithSharedBodies(t, `{"Upload": {"content": {"multipart/form-data": `+mediaType+`}}}`)
			require.Empty(t, doc2.Parameters)
			require.Empty(t, doc2.Paths["/upload"].Post.Parameters)
			require.Equal(t, []string{"multipart/form-data"}, doc2.Paths["/upload"].Post.Consumes)
		})
	}
}

// TestSharedBodyParameterKeepsReference pins that a shared body that is kept as
// one parameter is still referred to.
func TestSharedBodyParameterKeepsReference(t *testing.T) {
	t.Parallel()

	for name, content := range map[string]string{
		"JSON": `{"application/json": {"schema": {"type": "object"}}}`,
		"JSON next to a form without fields": `{
			"application/json": {"schema": {"type": "object"}},
			"multipart/form-data": {"schema": {"type": "object"}}
		}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc2 := fromV3WithSharedBodies(t, `{"Upload": {"content": `+content+`}}`)
			require.Equal(t, openapi2.Parameters{{Ref: "#/parameters/Upload"}}, doc2.Paths["/upload"].Post.Parameters)
			require.Equal(t, "body", doc2.Parameters["Upload"].In)
		})
	}
}

// TestUnresolvedBodyReferenceIsKept covers an operation built in code, whose
// reference has not been resolved.
func TestUnresolvedBodyReferenceIsKept(t *testing.T) {
	t.Parallel()

	operation, err := openapi2conv.FromV3Operation(&openapi3.T{}, &openapi3.Operation{
		RequestBody: &openapi3.RequestBodyRef{Ref: "#/components/requestBodies/Upload"},
	})
	require.NoError(t, err)
	require.Equal(t, openapi2.Parameters{{Ref: "#/parameters/Upload"}}, operation.Parameters)
}

// fromV3WithSharedBodies converts a document whose only operation uses the
// request body Upload of the given ones.
func fromV3WithSharedBodies(t *testing.T, bodies string) *openapi2.T {
	t.Helper()

	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(`{
	"openapi": "3.0.3",
	"info": {"title": "Example", "version": "1"},
	"paths": {"/upload": {"post": {
		"requestBody": {"$ref": "#/components/requestBodies/Upload"},
		"responses": {"200": {"description": "OK"}}
	}}},
	"components": {"requestBodies": ` + bodies + `}
}`))
	require.NoError(t, err)
	require.NoError(t, doc3.Validate(t.Context()))

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)
	return doc2
}
