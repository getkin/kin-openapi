package openapi3filter_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
)

func TestUrlencodedBodyAdditionalProperties(t *testing.T) {
	t.Parallel()

	const a = `type: object, properties: {a: {type: integer}}`

	for _, tc := range []struct {
		name     string
		schema   string
		encoding string
		body     string
		wantErr  string
	}{
		{name: "not set", schema: `{` + a + `}`, body: "a=1&b=2"},
		{name: "true", schema: `{` + a + `, additionalProperties: true}`, body: "a=1&b=2"},
		{name: "empty schema", schema: `{` + a + `, additionalProperties: {}}`, body: "a=1&b=2"},
		{name: "false", schema: `{` + a + `, additionalProperties: false}`, body: "a=1"},
		{name: "false, undeclared field", schema: `{` + a + `, additionalProperties: false}`, body: "a=1&b=2", wantErr: `property "b" is unsupported`},
		{name: "false, name with brackets", schema: `{type: object, properties: {"a[]": {type: array, items: {type: integer}}}, additionalProperties: false}`, body: "a[]=1&a[]=2"},
		{name: "false, object spread over the form", schema: `{type: object, properties: {d: {allOf: [{type: object, properties: {k: {type: integer}}}]}}, additionalProperties: false}`, body: "k=1"},
		{name: "false, deepObject", schema: `{type: object, properties: {d: {type: object, properties: {k: {type: integer}}}}, additionalProperties: false}`, encoding: `{d: {style: deepObject, explode: true}}`, body: "d[k]=1"},
		{name: "false, deepObject with brackets in its name", schema: `{type: object, properties: {"a[b]": {type: object, properties: {c: {type: integer}}}}, additionalProperties: false}`, encoding: `{"a[b]": {style: deepObject, explode: true}}`, body: "a[b][c]=1"},
		{name: "false, deepObject and undeclared field", schema: `{type: object, properties: {d: {type: object, properties: {k: {type: integer}}}}, additionalProperties: false}`, encoding: `{d: {style: deepObject, explode: true}}`, body: "d[k]=1&e[k]=1", wantErr: `property "e[k]" is unsupported`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			encoding := tc.encoding
			if encoding == "" {
				encoding = "{}"
			}
			sl := openapi3.NewLoader()
			doc, err := sl.LoadFromData([]byte(`
openapi: 3.0.3
info: {title: title, version: 1.0.0}
paths:
  /form:
    post:
      requestBody:
        required: true
        content:
          application/x-www-form-urlencoded:
            schema: ` + tc.schema + `
            encoding: ` + encoding + `
      responses:
        '200': {description: OK}
`))
			require.NoError(t, err)
			err = doc.Validate(sl.Context)
			require.NoError(t, err)

			req, err := http.NewRequest(http.MethodPost, "/form", strings.NewReader(tc.body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			err = openapi3filter.ValidateRequestBody(sl.Context, &openapi3filter.RequestValidationInput{Request: req}, doc.Paths.Value("/form").Post.RequestBody.Value)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
		})
	}
}
