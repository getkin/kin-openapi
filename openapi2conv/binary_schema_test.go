package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

// A binary schema that is not the one of a form field used to be dropped by
// FromV3, leaving e.g. an array without items or a body without a schema.
func TestBinarySchemaOutsideFormData(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(`{
	"openapi": "3.0.3",
	"info": {"title": "t", "version": "1"},
	"paths": {"/f": {"post": {
		"requestBody": {"content": {"application/octet-stream": {"schema": {"type": "string", "format": "binary", "maxLength": 9}}}},
		"responses": {
			"200": {"description": "inline", "content": {"application/pdf": {"schema": {"type": "string", "format": "binary"}}}},
			"201": {"description": "ref", "content": {"application/pdf": {"schema": {"$ref": "#/components/schemas/File"}}}},
			"202": {"description": "ref", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Item"}}}}
		}
	}}},
	"components": {"schemas": {
		"File": {"type": "string", "format": "binary", "description": "a file"},
		"Item": {
			"type": "object",
			"required": ["data"],
			"properties": {
				"data": {"type": "string", "format": "binary"},
				"file": {"$ref": "#/components/schemas/File"},
				"list": {"type": "array", "items": {"type": "string", "format": "binary"}},
				"all": {"allOf": [{"type": "string", "format": "binary"}]},
				"shared": {"$ref": "#/components/responses/PDF/content/application~1pdf/schema"}
			}
		}
	}, "responses": {
		"PDF": {"description": "shared", "content": {"application/pdf": {"schema": {"type": "string", "format": "binary"}}}}
	}}
}`))
	require.NoError(t, err)
	err = doc3.Validate(loader.Context)
	require.NoError(t, err)

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)

	requireJSON := func(want string, got any) {
		t.Helper()
		data, err := json.Marshal(got)
		require.NoError(t, err)
		require.JSONEq(t, want, string(data))
	}
	op := doc2.Paths["/f"].Post
	require.Len(t, op.Parameters, 1)
	requireJSON(`{"type": "string", "format": "binary", "maxLength": 9}`, op.Parameters[0].Schema)
	requireJSON(`{"type": "file"}`, op.Responses.Value("200").Schema)
	requireJSON(`{"type": "file", "description": "a file"}`, op.Responses.Value("201").Schema)
	requireJSON(`{"$ref": "#/definitions/Item"}`, op.Responses.Value("202").Schema)
	requireJSON(`{
		"type": "object",
		"required": ["data"],
		"properties": {
			"data": {"type": "string", "format": "binary"},
			"file": {"type": "string", "format": "binary", "description": "a file"},
			"list": {"type": "array", "items": {"type": "string", "format": "binary"}},
			"all": {"allOf": [{"type": "string", "format": "binary"}]},
			"shared": {"type": "string", "format": "binary"}
		}
	}`, doc2.Definitions["Item"])
}

func TestFileResponseRoundTrip(t *testing.T) {
	t.Parallel()

	var doc2 openapi2.T
	err := json.Unmarshal([]byte(`{
	"swagger": "2.0",
	"info": {"title": "t", "version": "1"},
	"paths": {"/f": {"get": {
		"produces": ["application/pdf"],
		"responses": {"200": {"description": "ok", "schema": {"type": "file"}}}
	}}}
}`), &doc2)
	require.NoError(t, err)

	doc3, err := openapi2conv.ToV3(&doc2)
	require.NoError(t, err)
	back, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)
	schema := back.Paths["/f"].Get.Responses.Value("200").Schema
	require.NotNil(t, schema)
	require.Equal(t, &openapi3.Types{"file"}, schema.Value.Type)
	require.Empty(t, schema.Value.Format)
}
