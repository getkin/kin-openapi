package openapi2conv_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

type responseSchemaMediaTypeCase struct {
	name     string
	content  string
	schema   string
	produces []string
}

var responseSchemaMediaTypeCases = []responseSchemaMediaTypeCase{
	{
		name:     "only xml",
		content:  `{"application/xml":{"schema":{"type":"object"}}}`,
		schema:   `{"type":"object"}`,
		produces: []string{"application/xml"},
	},
	{
		name:     "only text",
		content:  `{"text/plain":{"schema":{"type":"string"}}}`,
		schema:   `{"type":"string"}`,
		produces: []string{"text/plain"},
	},
	{
		name:     "json wins over xml",
		content:  `{"application/json":{"schema":{"type":"object"}},"application/xml":{"schema":{"type":"string"}}}`,
		schema:   `{"type":"object"}`,
		produces: []string{"application/json", "application/xml"},
	},
	{
		name:     "json without a schema does not win",
		content:  `{"application/json":{"example":"ignored"},"application/xml":{"schema":{"type":"boolean"}}}`,
		schema:   `{"type":"boolean"}`,
		produces: []string{"application/json", "application/xml"},
	},
	{
		name:     "the first media type with a schema is picked",
		content:  `{"text/plain":{"example":"ignored"},"application/xml":{"schema":{"type":"integer"}},"text/csv":{"schema":{"type":"number"}}}`,
		schema:   `{"type":"integer"}`,
		produces: []string{"application/xml", "text/csv", "text/plain"},
	},
	{
		name:    "no schema anywhere",
		content: `{"application/xml":{"example":"<ok/>"}}`,
		// The examples already name the media type.
		produces: []string{"application/xml"},
	},
}

func (tt responseSchemaMediaTypeCase) convert(t *testing.T) *openapi2.Operation {
	t.Helper()

	doc := `{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{"/x":{"get":{"responses":{` +
		`"200":{"description":"OK","content":` + tt.content + `}}}}}}`
	var v3 openapi3.T
	require.NoError(t, json.Unmarshal([]byte(doc), &v3))

	v2, err := openapi2conv.FromV3(&v3)
	require.NoError(t, err)
	return v2.Paths["/x"].Get
}

func TestFromV3ResponseSchemaOfANonJSONMediaType(t *testing.T) {
	t.Parallel()

	for _, tt := range responseSchemaMediaTypeCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			schema := tt.convert(t).Responses.Value("200").Schema
			if tt.schema == "" {
				require.Nil(t, schema)
				return
			}
			require.NotNil(t, schema)
			got, err := json.Marshal(schema)
			require.NoError(t, err)
			require.JSONEq(t, tt.schema, string(got))
		})
	}
}

func TestFromV3ProducesNamesTheMediaTypeOfTheResponseSchema(t *testing.T) {
	t.Parallel()

	for _, tt := range responseSchemaMediaTypeCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.produces, tt.convert(t).Produces)
		})
	}
}

// A request body already converts the schema of whatever media type it
// documents, so both sides of the same document agree.
func TestFromV3NonJSONRequestBodyAndResponseAgree(t *testing.T) {
	t.Parallel()

	const doc = `{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{"/x":{"post":{
		"requestBody":{"content":{"application/xml":{"schema":{"type":"object"}}}},
		"responses":{"200":{"description":"OK","content":{"application/xml":{"schema":{"type":"array","items":{"type":"string"}}}}}}
	}}}}`
	var v3 openapi3.T
	require.NoError(t, json.Unmarshal([]byte(doc), &v3))

	v2, err := openapi2conv.FromV3(&v3)
	require.NoError(t, err)

	operation := v2.Paths["/x"].Post
	require.Equal(t, []string{"application/xml"}, operation.Consumes)

	var body *openapi2.Parameter
	for _, parameter := range operation.Parameters {
		if parameter.In == "body" {
			body = parameter
		}
	}
	require.NotNil(t, body)
	require.NotNil(t, body.Schema)

	response := operation.Responses.Value("200")
	require.NotNil(t, response.Schema)
	got, err := json.Marshal(response.Schema)
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"array","items":{"type":"string"}}`, string(got))
}
