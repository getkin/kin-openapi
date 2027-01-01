package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
)

func TestToV3LocalPathItemRef(t *testing.T) {
	t.Parallel()

	var swagger openapi2.T
	require.NoError(t, json.Unmarshal([]byte(`{
		"swagger": "2.0",
		"info": {"title": "Examples", "version": "1"},
		"paths": {
			"/current/items": {
				"get": {
					"responses": {"200": {"description": "Items"}}
				}
			},
			"/legacy/items": {"$ref": "#/paths/~1current~1items"}
		}
	}`), &swagger))

	converted, err := openapi2conv.ToV3(&swagger)
	require.NoError(t, err)
	path := converted.Paths.Value("/legacy/items")
	require.NotNil(t, path)
	require.Equal(t, "#/paths/~1current~1items", path.Ref)
	require.NotNil(t, path.Get)
	require.Equal(t, "Items", *path.Get.Responses.Status(200).Value.Description)

	pathJSON, err := json.Marshal(path)
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/paths/~1current~1items"}`, string(pathJSON))
}
