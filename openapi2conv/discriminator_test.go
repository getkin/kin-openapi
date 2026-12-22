package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

// TestDiscriminatorRoundTrip pins that a discriminator survives the way to
// OpenAPI 3 and back.
func TestDiscriminatorRoundTrip(t *testing.T) {
	t.Parallel()

	var doc2 openapi2.T
	require.NoError(t, json.Unmarshal([]byte(`{
	"swagger": "2.0",
	"info": {"title": "Example", "version": "1"},
	"paths": {},
	"definitions": {
		"Pet": {
			"type": "object",
			"discriminator": "petType",
			"required": ["petType"],
			"properties": {"petType": {"type": "string"}}
		},
		"Cat": {"allOf": [
			{"$ref": "#/definitions/Pet"},
			{"type": "object", "properties": {"lives": {"type": "integer"}}}
		]}
	}
}`), &doc2))
	want, err := json.Marshal(doc2.Definitions)
	require.NoError(t, err)

	doc3, err := openapi2conv.ToV3(&doc2)
	require.NoError(t, err)
	back, err := openapi2conv.FromV3(doc3)
	require.NoError(t, err)

	got, err := json.Marshal(back.Definitions)
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(got))
}

// TestFromV3Discriminator covers which discriminators are kept: not one whose
// mapping renames a schema, nor one that only serves a oneOf or an anyOf.
func TestFromV3Discriminator(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		pet      string
		expected string
	}{
		"property name only": {
			pet:      `"properties": {"petType": {"type": "string"}}, "discriminator": {"propertyName": "petType"}`,
			expected: "petType",
		},
		"mapping to schemas of the same name": {
			pet: `"properties": {"petType": {"type": "string"}},
				"discriminator": {"propertyName": "petType", "mapping": {"Cat": "#/components/schemas/Cat", "Dog": "Dog"}}`,
			expected: "petType",
		},
		"mapping that renames a schema": {
			pet: `"properties": {"petType": {"type": "string"}},
				"discriminator": {"propertyName": "petType", "mapping": {"Dog": "Dog", "kitty": "#/components/schemas/Cat"}}`,
		},
		"oneOf with the property on the schema": {
			pet: `"properties": {"petType": {"type": "string"}}, "discriminator": {"propertyName": "petType"},
				"oneOf": [{"$ref": "#/components/schemas/Cat"}, {"$ref": "#/components/schemas/Dog"}]`,
			expected: "petType",
		},
		"oneOf with the property on its members": {
			pet: `"discriminator": {"propertyName": "petType"},
				"oneOf": [{"$ref": "#/components/schemas/Cat"}, {"$ref": "#/components/schemas/Dog"}]`,
		},
		"anyOf with the property on its members": {
			pet: `"discriminator": {"propertyName": "petType"},
				"anyOf": [{"$ref": "#/components/schemas/Cat"}, {"$ref": "#/components/schemas/Dog"}]`,
		},
		"property that comes from allOf": {
			pet:      `"discriminator": {"propertyName": "petType"}, "allOf": [{"$ref": "#/components/schemas/Cat"}]`,
			expected: "petType",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			loader := openapi3.NewLoader()
			doc3, err := loader.LoadFromData([]byte(`{
	"openapi": "3.0.3",
	"info": {"title": "Example", "version": "1"},
	"paths": {},
	"components": {"schemas": {
		"Cat": {"type": "object", "properties": {"petType": {"type": "string"}}},
		"Dog": {"type": "object", "properties": {"petType": {"type": "string"}}},
		"Pet": {"type": "object", "required": ["petType"], ` + test.pet + `}
	}}
}`))
			require.NoError(t, err)

			doc2, err := openapi2conv.FromV3(doc3)
			require.NoError(t, err)
			require.Equal(t, test.expected, doc2.Definitions["Pet"].Value.Discriminator)
		})
	}
}
