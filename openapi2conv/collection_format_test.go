package openapi2conv_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestQueryCollectionFormat(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		collectionFormat string
		style            string
		explode          *bool
		back             string
	}{
		// collectionFormat defaults to csv in Swagger 2.0.
		{collectionFormat: "", style: openapi3.SerializationForm, explode: new(false), back: "csv"},
		{collectionFormat: "csv", style: openapi3.SerializationForm, explode: new(false), back: "csv"},
		{collectionFormat: "ssv", style: openapi3.SerializationSpaceDelimited, explode: new(false), back: "ssv"},
		{collectionFormat: "pipes", style: openapi3.SerializationPipeDelimited, explode: new(false), back: "pipes"},
		{collectionFormat: "multi", style: openapi3.SerializationForm, explode: new(true), back: "multi"},
		// tsv has no OpenAPI 3 equivalent: it is left to the OpenAPI 3 default, form with explode.
		{collectionFormat: "tsv", style: "", explode: nil, back: "multi"},
	} {
		t.Run("collectionFormat="+tc.collectionFormat, func(t *testing.T) {
			t.Parallel()
			spec := fmt.Sprintf(`{
	"swagger": "2.0",
	"info": {"title": "Example", "version": "1"},
	"paths": {
		"/pets": {
			"get": {
				"parameters": [{
					"in": "query",
					"name": "ids",
					"type": "array",
					"items": {"type": "integer"},
					"collectionFormat": %q
				}],
				"responses": {"200": {"description": "OK"}}
			}
		}
	}
}`, tc.collectionFormat)

			var doc2 openapi2.T
			err := json.Unmarshal([]byte(spec), &doc2)
			require.NoError(t, err)

			doc3, err := openapi2conv.ToV3(&doc2)
			require.NoError(t, err)
			err = doc3.Validate(t.Context())
			require.NoError(t, err)

			parameter := doc3.Paths.Value("/pets").Get.Parameters[0].Value
			require.Equal(t, tc.style, parameter.Style)
			require.Equal(t, tc.explode, parameter.Explode)

			back, err := openapi2conv.FromV3(doc3)
			require.NoError(t, err)

			require.Equal(t, tc.back, back.Paths["/pets"].Get.Parameters[0].CollectionFormat)
		})
	}
}

func TestQueryCollectionFormatFromV3Default(t *testing.T) {
	t.Parallel()

	// An array query parameter without style or explode is style form with
	// explode in OpenAPI 3, i.e. ?ids=1&ids=2: Swagger 2.0 calls it multi.
	spec := `{
	"openapi": "3.0.3",
	"info": {"title": "Example", "version": "1"},
	"paths": {
		"/pets": {
			"get": {
				"parameters": [{
					"in": "query",
					"name": "ids",
					"schema": {"type": "array", "items": {"type": "integer"}}
				}],
				"responses": {"200": {"description": "OK"}}
			}
		}
	}
}`
	loader := openapi3.NewLoader()
	doc3, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)

	doc2, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)
	require.Equal(t, "multi", doc2.Paths["/pets"].Get.Parameters[0].CollectionFormat)
}
