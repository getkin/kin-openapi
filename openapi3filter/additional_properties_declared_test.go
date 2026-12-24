package openapi3filter_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3filter"
)

// A property that is declared under properties is decoded with its own schema:
// additionalProperties must not decode it again.
func TestDecodeDeclaredPropertiesNextToAdditionalProperties(t *testing.T) {
	const spec = `
openapi: 3.0.3
info:
  title: title
  version: 0.0.0
paths:
  /query:
    get:
      parameters:
        - name: filter
          in: query
          style: deepObject
          explode: true
          schema: &filter
            type: object
            properties:
              name:
                type: string
              nested:
                type: object
                properties:
                  id:
                    type: string
                additionalProperties:
                  type: boolean
            additionalProperties:
              type: integer
      responses:
        '200':
          description: ok
  /untyped:
    get:
      parameters:
        - name: filter
          in: query
          style: deepObject
          explode: true
          schema:
            type: object
            required: [any]
            properties:
              any: {}
            additionalProperties:
              type: string
      responses:
        '200':
          description: ok
  /header:
    get:
      parameters:
        - name: X-Filter
          in: header
          schema: *filter
      responses:
        '200':
          description: ok
  /path/{filter}:
    get:
      parameters:
        - name: filter
          in: path
          required: true
          schema: *filter
      responses:
        '200':
          description: ok
`

	router := setupTestRouter(t, spec)

	for _, tc := range []struct {
		name        string
		path        string
		header      string
		errContains string
	}{
		{name: "query: value the additionalProperties schema cannot parse", path: "/query?filter[name]=abc&filter[age]=1"},
		{name: "query: value the additionalProperties schema can parse", path: "/query?filter[name]=123&filter[age]=1"},
		{name: "query: nested object", path: "/query?filter[nested][id]=abc&filter[nested][on]=true"},
		{name: "query: other properties still use additionalProperties", path: "/query?filter[name]=abc&filter[age]=x", errContains: "path age: value x: an invalid integer"},
		{name: "query: declared without a type", path: "/untyped?filter[any]=abc"},
		{name: "header", path: "/header", header: "name,abc,age,1"},
		{name: "header: other properties still use additionalProperties", path: "/header", header: "name,abc,age,x", errContains: "path age: value x: an invalid integer"},
		{name: "path", path: "/path/name,abc,age,1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tc.path, nil)
			require.NoError(t, err)
			if tc.header != "" {
				req.Header.Set("X-Filter", tc.header)
			}

			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)

			err = openapi3filter.ValidateRequest(t.Context(), &openapi3filter.RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			})
			if tc.errContains == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.errContains)
			}
		})
	}
}
