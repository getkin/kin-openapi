package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestToV3ResponseExamples(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		response string
		produces []string
		want     string
	}{
		{
			name:     "schema and multiple media types",
			response: `{"description":"response","schema":{"type":"object"},"examples":{"application/json":{"status":"ok"},"application/xml":"<status>ok</status>"}}`,
			produces: []string{"application/json", "application/xml", "text/plain"},
			want:     `{"description":"response","content":{"application/json":{"schema":{"type":"object"},"example":{"status":"ok"}},"application/xml":{"schema":{"type":"object"},"example":"<status>ok</status>"},"text/plain":{"schema":{"type":"object"}}}}`,
		},
		{
			name:     "without schema",
			response: `{"description":"response","examples":{"text/plain":"hello"}}`,
			produces: []string{"text/plain"},
			want:     `{"description":"response","content":{"text/plain":{"example":"hello"}}}`,
		},
		{
			name:     "false example",
			response: `{"description":"response","schema":{"type":"boolean"},"examples":{"application/json":false}}`,
			want:     `{"description":"response","content":{"application/json":{"schema":{"type":"boolean"},"example":false}}}`,
		},
		{
			name:     "zero example",
			response: `{"description":"response","schema":{"type":"integer"},"examples":{"application/json":0}}`,
			want:     `{"description":"response","content":{"application/json":{"schema":{"type":"integer"},"example":0}}}`,
		},
		{
			name:     "empty string example",
			response: `{"description":"response","examples":{"text/plain":""}}`,
			produces: []string{"text/plain"},
			want:     `{"description":"response","content":{"text/plain":{"example":""}}}`,
		},
		{
			name:     "schema without examples",
			response: `{"description":"response","schema":{"type":"string"}}`,
			want:     `{"description":"response","content":{"application/json":{"schema":{"type":"string"}}}}`,
		},
		{
			name:     "without schema or examples",
			response: `{"description":"response"}`,
			want:     `{"description":"response"}`,
		},
		{
			name:     "reference",
			response: `{"$ref":"#/responses/Example"}`,
			want:     `{"$ref":"#/components/responses/Example"}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var response openapi2.Response
			require.NoError(t, json.Unmarshal([]byte(tt.response), &response))
			converted, err := openapi2conv.ToV3Response(&response, tt.produces)
			require.NoError(t, err)
			data, err := json.Marshal(converted)
			require.NoError(t, err)
			require.JSONEq(t, tt.want, string(data))
		})
	}
}

func TestFromV3ResponseExamples(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		response string
		want     string
	}{
		{
			name:     "schema and examples in different media types",
			response: `{"description":"response","content":{"application/json":{"schema":{"type":"object"},"example":{"status":"ok","data":[{"tag":null},42]}},"application/xml":{"example":"<status>ok</status>"},"text/plain":{"schema":{"type":"string"}}}}`,
			want:     `{"description":"response","schema":{"type":"object"},"examples":{"application/json":{"status":"ok","data":[{"tag":null},42]},"application/xml":"<status>ok</status>"}}`,
		},
		{
			name:     "falsy examples survive without schemas",
			response: `{"description":"response","content":{"application/json":{"example":false},"text/csv":{"example":0},"text/plain":{"example":""}}}`,
			want:     `{"description":"response","examples":{"application/json":false,"text/csv":0,"text/plain":""}}`,
		},
		{
			name:     "no arbitrary selection from named examples",
			response: `{"description":"response","content":{"application/json":{"schema":{"type":"string"},"examples":{"a":{"value":"first"},"b":{"value":"second"}}}}}`,
			want:     `{"description":"response","schema":{"type":"string"}}`,
		},
		{
			name:     "reference",
			response: `{"$ref":"#/components/responses/Example"}`,
			want:     `{"$ref":"#/responses/Example"}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var response openapi3.ResponseRef
			require.NoError(t, json.Unmarshal([]byte(tt.response), &response))
			converted, err := openapi2conv.FromV3Response(&response, nil)
			require.NoError(t, err)
			data, err := json.Marshal(converted)
			require.NoError(t, err)
			require.JSONEq(t, tt.want, string(data))
		})
	}
}

func TestResponseExamplesRoundTrip(t *testing.T) {
	t.Parallel()

	const doc = `{
		"swagger":"2.0","info":{"title":"Examples","version":"1"},
		"paths":{"/status":{"get":{"produces":["application/json","text/plain"],"responses":{
			"200":{"description":"OK","examples":{"application/json":{"ok":true},"text/plain":"OK"}}
		}}}}
	}`
	var original openapi2.T
	require.NoError(t, json.Unmarshal([]byte(doc), &original))
	v3, err := openapi2conv.ToV3(&original)
	require.NoError(t, err)
	converted, err := openapi2conv.FromV3(v3)
	require.NoError(t, err)
	operation := converted.Paths["/status"].Get
	got := operation.Responses.Value("200")
	require.Equal(t, original.Paths["/status"].Get.Responses.Value("200").Examples, got.Examples)
	require.Equal(t, []string{"application/json", "text/plain"}, operation.Produces)
}

func TestFromV3ResponseExampleProduces(t *testing.T) {
	t.Parallel()

	const doc = `{
		"openapi":"3.0.3","info":{"title":"Examples","version":"1"},
		"components":{"responses":{"Message":{"description":"OK","content":{"text/plain":{"example":"hello"}}}}},
		"paths":{
			"/mixed":{"get":{"responses":{
				"200":{"$ref":"#/components/responses/Message"},
				"422":{"description":"Invalid","content":{"application/json":{"schema":{"type":"object"}}}}
			}}},
			"/example":{"get":{"responses":{
				"200":{"description":"OK","content":{"application/xml":{"example":"<ok/>"}}}
			}}},
			"/schema-only":{"get":{"responses":{
				"200":{"description":"OK","content":{"application/json":{"schema":{"type":"object"}}}}
			}}}
		}
	}`
	// Use a model without a loader-resolved Value on the local reference.
	var v3 openapi3.T
	require.NoError(t, json.Unmarshal([]byte(doc), &v3))
	converted, err := openapi2conv.FromV3(&v3)
	require.NoError(t, err)

	mixed := converted.Paths["/mixed"].Get
	require.Equal(t, []string{"application/json", "text/plain"}, mixed.Produces)
	require.Equal(t, "#/responses/Message", mixed.Responses.Value("200").Ref)
	require.Equal(t, map[string]any{"text/plain": "hello"}, converted.Responses["Message"].Examples)
	require.Equal(t, []string{"application/xml"}, converted.Paths["/example"].Get.Produces)
	require.Empty(t, converted.Paths["/schema-only"].Get.Produces)
}
