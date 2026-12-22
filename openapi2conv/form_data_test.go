package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

const formDataSpecV2 = `{
	"swagger": "2.0",
	"info": {"title": "Example", "version": "1"},
	"paths": {
		"/upload": {
			"post": {
				"consumes": ["multipart/form-data"],
				"parameters": [
					{"name": "file", "in": "formData", "type": "file", "required": true},
					{"name": "taken", "in": "formData", "type": "string", "format": "date"},
					{"name": "note", "in": "formData", "type": "string"}
				],
				"responses": {"200": {"description": "OK"}}
			}
		}
	}
}`

func formDataParams(t *testing.T, doc2 *openapi2.T) map[string]*openapi2.Parameter {
	t.Helper()

	byName := map[string]*openapi2.Parameter{}
	for _, parameter := range doc2.Paths["/upload"].Post.Parameters {
		require.Equal(t, "formData", parameter.In)
		byName[parameter.Name] = parameter
	}
	return byName
}

// TestFormDataRoundTrip covers the fields of a form field that the conversion
// back from OpenAPI 3 used to drop: whether the field is required, which is
// recorded on the object holding the properties, and its format.
func TestFormDataRoundTrip(t *testing.T) {
	t.Parallel()

	var doc2 openapi2.T
	require.NoError(t, json.Unmarshal([]byte(formDataSpecV2), &doc2))

	doc3, err := openapi2conv.ToV3(&doc2)
	require.NoError(t, err)

	// The required field is named on the object, as OpenAPI 3 requires.
	body := doc3.Paths.Value("/upload").Post.RequestBody.Value
	require.Equal(t, []string{"file"}, body.Content["multipart/form-data"].Schema.Value.Required)

	back, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)
	params := formDataParams(t, back)
	require.Len(t, params, 3)

	require.True(t, params["file"].Required, "a required upload stays required")
	require.Equal(t, &openapi3.Types{"file"}, params["file"].Type)
	require.Empty(t, params["file"].Format, "type file spends the format naming the type")

	require.Equal(t, "date", params["taken"].Format, "a format on a form field survives")
	require.Equal(t, &openapi3.Types{"string"}, params["taken"].Type)
	require.False(t, params["taken"].Required)

	require.Empty(t, params["note"].Format)
	require.False(t, params["note"].Required)
}

// TestFormDataRequiredOnTheObject pins that required is read from the object
// holding the properties, which is where a document not written by this
// package records it.
func TestFormDataRequiredOnTheObject(t *testing.T) {
	t.Parallel()

	mediaType := &openapi3.MediaType{Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:     &openapi3.Types{"object"},
		Required: []string{"file"},
		Properties: openapi3.Schemas{
			"file": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Format: "binary"}},
			"note": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
		},
	}}}

	byName := map[string]*openapi2.Parameter{}
	for _, parameter := range openapi2conv.FromV3RequestBodyFormData(mediaType) {
		byName[parameter.Name] = parameter
	}
	require.True(t, byName["file"].Required)
	require.False(t, byName["note"].Required)
}

// TestFormDataNameMarkerStaysInternal pins that x-formData-name, which carries
// the field name into OpenAPI 3 where it has nowhere else to live, does not
// come back out in the converted document, and that converting leaves the
// schema it was read from as it was.
func TestFormDataNameMarkerStaysInternal(t *testing.T) {
	t.Parallel()

	extensions := map[string]any{"x-formData-name": "file", "x-mimetype": "text/plain", "unknown": true}
	schema := &openapi3.Schema{
		Type:       &openapi3.Types{"string"},
		Format:     "binary",
		Extensions: extensions,
	}
	mediaType := &openapi3.MediaType{Schema: &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type:       &openapi3.Types{"object"},
		Properties: openapi3.Schemas{"file": {Value: schema}},
	}}}

	params := openapi2conv.FromV3RequestBodyFormData(mediaType)
	require.Len(t, params, 1)
	require.Equal(t, map[string]any{"x-mimetype": "text/plain"}, params[0].Extensions)

	require.Equal(t, extensions, schema.Extensions, "the schema keeps its own extensions")
}

// TestFormDataFieldReferences covers form fields that refer to a component
// schema. Only a binary schema becomes a shared parameter in Swagger 2.0, and
// only a field of the same name, as required as it is, can point at it. The
// others used to get a reference to a parameter that does not exist, or to one
// of another name.
func TestFormDataFieldReferences(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(`{
	"openapi": "3.0.3",
	"info": {"title": "Example", "version": "1"},
	"paths": {"/upload": {"post": {
		"requestBody": {"content": {"multipart/form-data": {"schema": {
			"type": "object",
			"required": ["status", "avatar", "Photo"],
			"properties": {
				"status": {"$ref": "#/components/schemas/Status"},
				"previous": {"$ref": "#/components/schemas/Status"},
				"avatar": {"$ref": "#/components/schemas/File"},
				"backup": {"$ref": "#/components/schemas/File"},
				"Photo": {"$ref": "#/components/schemas/Photo"},
				"File": {"$ref": "#/components/schemas/File"}
			}
		}}}},
		"responses": {"200": {"description": "OK"}}
	}}},
	"components": {"schemas": {
		"Status": {"type": "string", "enum": ["on", "off"]},
		"File": {"type": "string", "format": "binary"},
		"Photo": {"type": "string", "format": "binary"}
	}}
}`))
	require.NoError(t, err)
	require.NoError(t, doc3.Validate(t.Context()))

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)

	file := &openapi3.Types{"file"}
	require.ElementsMatch(t, openapi2.Parameters{
		{In: "formData", Name: "status", Type: &openapi3.Types{"string"}, Enum: []any{"on", "off"}, Required: true, Extensions: map[string]any{}},
		{In: "formData", Name: "previous", Type: &openapi3.Types{"string"}, Enum: []any{"on", "off"}, Extensions: map[string]any{}},
		{In: "formData", Name: "avatar", Type: file, Required: true, Extensions: map[string]any{}},
		{In: "formData", Name: "backup", Type: file, Extensions: map[string]any{}},
		// The shared parameter is not required, this field is.
		{In: "formData", Name: "Photo", Type: file, Required: true, Extensions: map[string]any{}},
		{Ref: "#/parameters/File"},
	}, doc2.Paths["/upload"].Post.Parameters)
	require.Contains(t, doc2.Parameters, "File")

	// ToV3 fails on a reference to a parameter that does not exist.
	back, err := openapi2conv.ToV3(doc2)
	require.NoError(t, err)
	body := back.Paths.Value("/upload").Post.RequestBody.Value.Content["multipart/form-data"].Schema.Value
	require.Len(t, body.Properties, 6)
	require.Equal(t, []string{"Photo", "avatar", "status"}, body.Required)
}

// TestSharedFormDataParameterRoundTrip pins that a shared form parameter that
// is not a file survives the way to OpenAPI 3 and back.
func TestSharedFormDataParameterRoundTrip(t *testing.T) {
	t.Parallel()

	var doc2 openapi2.T
	require.NoError(t, json.Unmarshal([]byte(`{
	"swagger": "2.0",
	"info": {"title": "Example", "version": "1"},
	"paths": {"/upload": {"post": {
		"consumes": ["multipart/form-data"],
		"parameters": [{"$ref": "#/parameters/state"}, {"$ref": "#/parameters/upload"}],
		"responses": {"200": {"description": "OK"}}
	}}},
	"parameters": {
		"state": {"in": "formData", "name": "status", "type": "string", "required": true},
		"upload": {"in": "formData", "name": "file", "type": "file", "required": true}
	}
}`), &doc2))

	doc3, err := openapi2conv.ToV3(&doc2)
	require.NoError(t, err)
	back, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)
	require.ElementsMatch(t, openapi2.Parameters{
		{In: "formData", Name: "status", Type: &openapi3.Types{"string"}, Required: true, Extensions: map[string]any{}},
		{Ref: "#/parameters/upload"},
	}, back.Paths["/upload"].Post.Parameters)

	_, err = openapi2conv.ToV3(back)
	require.NoError(t, err)
}

// TestSharedFormBodyKeepsSharedParameters pins that the fields of a form body
// kept in components do not take the place of shared parameters, which
// operations refer to by name.
func TestSharedFormBodyKeepsSharedParameters(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(`{
	"openapi": "3.0.3",
	"info": {"title": "Example", "version": "1"},
	"paths": {"/upload": {"get": {
		"parameters": [{"$ref": "#/components/parameters/status"}],
		"responses": {"200": {"description": "OK"}}
	}}},
	"components": {
		"parameters": {"status": {"in": "header", "name": "status", "schema": {"type": "string"}}},
		"requestBodies": {"Form": {"content": {"multipart/form-data": {"schema": {
			"type": "object",
			"required": ["File"],
			"properties": {
				"status": {"$ref": "#/components/schemas/Status"},
				"File": {"$ref": "#/components/schemas/File"},
				"Photo": {"$ref": "#/components/schemas/Photo"},
				"note": {"type": "string"}
			}
		}}}}},
		"schemas": {
			"Status": {"type": "string", "enum": ["on", "off"]},
			"File": {"type": "string", "format": "binary"},
			"Photo": {"type": "string", "format": "binary"}
		}
	}
}`))
	require.NoError(t, err)

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)

	require.Len(t, doc2.Parameters, 4)
	require.Equal(t, "header", doc2.Parameters["status"].In)
	require.False(t, doc2.Parameters["File"].Required)
	require.Equal(t, "Photo", doc2.Parameters["Photo"].Name)
	require.Equal(t, "formData", doc2.Parameters["note"].In)
}
