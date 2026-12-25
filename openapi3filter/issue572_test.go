package openapi3filter_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// A parameter whose type stands next to anyOf, oneOf or allOf, and not in all of
// their subschemas, used to be refused whatever its value was.
func TestIssue572(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.0.3
info: {title: t, version: '1'}
paths:
  /items/{id}:
    get:
      parameters:
        - {name: id, in: path, required: true, schema: {$ref: '#/components/schemas/Level'}}
        - {name: level, in: query, schema: {$ref: '#/components/schemas/Level'}}
        - {name: levels, in: query, schema: {type: array, items: {$ref: '#/components/schemas/Level'}}}
        - name: filter
          in: query
          style: deepObject
          schema: {type: object, properties: {level: {$ref: '#/components/schemas/Level'}}}
        - name: time
          in: query
          schema: {type: string, anyOf: [{format: date}, {pattern: '^[1-9][0-9]*$'}]}
        - name: code
          in: query
          schema: {type: string, allOf: [{minLength: 2}, {maxLength: 3}]}
        - name: size
          in: query
          schema: {type: number, oneOf: [{type: integer}, {minimum: 100}]}
        - {name: X-Level, in: header, schema: {$ref: '#/components/schemas/Level'}}
        - {name: level, in: cookie, schema: {$ref: '#/components/schemas/Level'}}
      responses:
        '200': {description: ok}
components:
  schemas:
    Level: {type: integer, oneOf: [{maximum: 3}, {minimum: 9}]}
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	err = doc.Validate(loader.Context)
	require.NoError(t, err)
	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	for _, tc := range []struct {
		url    string
		header http.Header
		errStr string
	}{
		{url: "/items/3"},
		{url: "/items/5", errStr: `parameter "id" in path has an error: doesn't match schema due to: number must be at most 3`},
		{url: "/items/x", errStr: `parameter "id" in path has an error: value x: an invalid integer`},
		{url: "/items/3?level=9"},
		{url: "/items/3?level=5", errStr: `parameter "level" in query has an error: doesn't match schema`},
		{url: "/items/3?levels=1&levels=9"},
		{url: "/items/3?levels=1&levels=5", errStr: `parameter "levels" in query has an error: Error at "/1"`},
		{url: "/items/3?filter[level]=9"},
		{url: "/items/3?filter[level]=5", errStr: `parameter "filter" in query has an error: Error at "/level"`},
		{url: "/items/3?time=2026-12-24"},
		{url: "/items/3?time=1766534400"},
		{url: "/items/3?time=today", errStr: `parameter "time" in query has an error: doesn't match any schema from "anyOf"`},
		{url: "/items/3?code=ab"},
		{url: "/items/3?code=abcd", errStr: `parameter "code" in query has an error: doesn't match schema due to: maximum string length is 3`},
		{url: "/items/3?size=2"},
		{url: "/items/3?size=100.5"},
		{url: "/items/3?size=2.5", errStr: `parameter "size" in query has an error: doesn't match schema`},
		{url: "/items/3", header: http.Header{"X-Level": {"9"}}},
		{url: "/items/3", header: http.Header{"X-Level": {"5"}}, errStr: `parameter "X-Level" in header has an error: doesn't match schema`},
		{url: "/items/3", header: http.Header{"Cookie": {"level=9"}}},
		{url: "/items/3", header: http.Header{"Cookie": {"level=5"}}, errStr: `parameter "level" in cookie has an error: doesn't match schema`},
	} {
		name := tc.url
		for k, v := range tc.header {
			name += " " + k + ": " + strings.Join(v, ",")
		}
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tc.url, nil)
			require.NoError(t, err)
			for k, v := range tc.header {
				req.Header[k] = v
			}
			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)

			err = openapi3filter.ValidateRequest(t.Context(), &openapi3filter.RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			})
			if tc.errStr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.errStr)
		})
	}
}
