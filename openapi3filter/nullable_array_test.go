package openapi3filter_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3filter"
)

const (
	nullableArraySchema  = `{type: [array, 'null'], items: {type: integer, maximum: 5}}`
	nullFirstArraySchema = `{type: ['null', array], items: {type: integer, maximum: 5}}`
)

// Since OpenAPI 3.1 a nullable array is written as "type: [array, 'null']".
func TestNullableArrayParameters(t *testing.T) {
	t.Parallel()

	type request struct {
		path, header, cookie string
		errContains          string
	}

	testcases := []struct {
		name     string
		param    string
		schemas  []string
		requests []request
	}{{
		name:    "exploded query array",
		param:   `in: query`,
		schemas: []string{nullableArraySchema, nullFirstArraySchema},
		requests: []request{
			{path: "/items?p=1&p=2"},
			{path: "/items?p=1"},
			{path: "/items"},
			{path: "/items?p=1&p=9", errContains: "maximum: got 9, want 5"},
			{path: "/items?p=", errContains: "empty value is not allowed"},
			{path: "/items?p=&p=9", errContains: "an array item has no value"},
		},
	}, {
		name:    "comma separated query array",
		param:   `in: query, explode: false`,
		schemas: []string{nullableArraySchema, nullFirstArraySchema},
		requests: []request{
			{path: "/items?p=1,2"},
			{path: "/items?p=1,9", errContains: "maximum: got 9, want 5"},
			{path: "/items?p=1,,9", errContains: "an array item has no value"},
		},
	}, {
		name:    "path array",
		param:   `in: path, required: true`,
		schemas: []string{nullableArraySchema, nullFirstArraySchema},
		requests: []request{
			{path: "/items/1,2"},
			{path: "/items/1,9", errContains: "maximum: got 9, want 5"},
		},
	}, {
		name:    "header array",
		param:   `in: header`,
		schemas: []string{nullableArraySchema, nullFirstArraySchema},
		requests: []request{
			{path: "/items", header: "1, 2"},
			{path: "/items", header: "1, 9", errContains: "maximum: got 9, want 5"},
		},
	}, {
		name:    "cookie array",
		param:   `in: cookie, explode: false`,
		schemas: []string{nullableArraySchema, nullFirstArraySchema},
		requests: []request{
			{path: "/items", cookie: "p=1,2"},
			{path: "/items", cookie: "p=1,9", errContains: "maximum: got 9, want 5"},
		},
	}, {
		name:     "cookie array that is not sent",
		param:    `in: cookie`,
		schemas:  []string{nullableArraySchema},
		requests: []request{{path: "/items"}},
	}, {
		name:    "array nested in a deepObject",
		param:   `in: query, style: deepObject, explode: true`,
		schemas: []string{`{type: object, properties: {o: ` + nullableArraySchema + `}}`},
		requests: []request{
			{path: "/items?p[o][0]=1&p[o][1]=2"},
			{path: "/items?p[o]="},
			{path: "/items?p[o][0]=9", errContains: "maximum: got 9, want 5"},
		},
	}, {
		name:  "nullable allOf nested in a deepObject",
		param: `in: query, style: deepObject, explode: true`,
		schemas: []string{
			`{type: object, properties: {o: {type: [array, 'null'], allOf: [{type: array, items: {type: integer, maximum: 5}}]}}}`,
		},
		requests: []request{
			{path: "/items?p[o][0]=1"},
			{path: "/items?p[o][0]=9", errContains: "maximum: got 9, want 5"},
		},
	}, {
		name:    "array without items nested in a deepObject",
		param:   `in: query, style: deepObject, explode: true`,
		schemas: []string{`{type: object, properties: {o: {type: [array, 'null']}, x: {type: string}}}`},
		requests: []request{
			{path: "/items?p[x]=1"},
			{path: "/items?p[o]="},
		},
	}, {
		// Not a nullable array: the value is still decoded as a string.
		name:  "union of array and string",
		param: `in: query`,
		schemas: []string{
			`{type: [array, string], items: {type: integer}, enum: ["1"]}`,
			`{type: [array, string, 'null'], items: {type: integer}, enum: ["1"]}`,
		},
		requests: []request{
			{path: "/items?p=1"},
			{path: "/items?p=2", errContains: "value must be '1'"},
		},
	}}
	for _, tc := range testcases {
		for _, schema := range tc.schemas {
			path := "/items"
			if strings.Contains(tc.param, "in: path") {
				path = "/items/{p}"
			}
			router := setupTestRouter(t, fmt.Sprintf(`
openapi: 3.1.0
info:
  title: nullable parameters
  version: 1.0.0
paths:
  %s:
    get:
      parameters:
        - {name: p, %s, schema: %s}
      responses:
        '200':
          description: ok
`, path, tc.param, schema))

			for _, r := range tc.requests {
				t.Run(tc.name+" "+schema+" "+r.path+r.header+r.cookie, func(t *testing.T) {
					req, err := http.NewRequest(http.MethodGet, "http://example.com"+r.path, nil)
					require.NoError(t, err)
					if r.header != "" {
						req.Header.Set("p", r.header)
					}
					if r.cookie != "" {
						req.Header.Set("Cookie", r.cookie)
					}
					route, pathParams, err := router.FindRoute(req)
					require.NoError(t, err)

					err = openapi3filter.ValidateRequest(t.Context(), &openapi3filter.RequestValidationInput{
						Request:    req,
						PathParams: pathParams,
						Route:      route,
					})
					if r.errContains != "" {
						require.ErrorContains(t, err, r.errContains)
					} else {
						require.NoError(t, err)
					}
				})
			}
		}
	}
}

func TestNullableArrayFormProperties(t *testing.T) {
	t.Parallel()

	testcases := []struct {
		name        string
		schema      string
		encoding    string
		body        string
		errContains string
	}{{
		name:   "array property",
		schema: `{type: object, properties: {l: ` + nullableArraySchema + `}}`,
		body:   "l=1&l=2",
	}, {
		name:        "array property with a bad item",
		schema:      `{type: object, properties: {l: ` + nullableArraySchema + `}}`,
		body:        "l=1&l=9",
		errContains: "maximum: got 9, want 5",
	}, {
		name:   "array property that is null",
		schema: `{type: object, properties: {l: ` + nullableArraySchema + `}}`,
		body:   "l=",
	}, {
		name:        "an empty item does not hide a bad one",
		schema:      `{type: object, properties: {l: ` + nullableArraySchema + `}}`,
		body:        "l=&l=9",
		errContains: "an array item has no value",
	}, {
		name:     "pipe delimited array property that is null",
		schema:   `{type: object, properties: {l: ` + nullableArraySchema + `}}`,
		encoding: `{l: {style: pipeDelimited, explode: false}}`,
		body:     "l=",
	}, {
		name:        "pipe delimited array property with a bad item",
		schema:      `{type: object, properties: {l: ` + nullableArraySchema + `}}`,
		encoding:    `{l: {style: pipeDelimited, explode: false}}`,
		body:        "l=1|9",
		errContains: "maximum: got 9, want 5",
	}, {
		name:        "array property whose items match no schema",
		schema:      `{type: object, properties: {l: {type: [array, 'null'], items: {oneOf: [{type: integer}, {type: boolean}]}}}}`,
		body:        "l=abc",
		errContains: "decoding oneOf failed",
	}, {
		name:   "nullable array property described by allOf",
		schema: `{type: object, properties: {l: {type: [array, 'null'], allOf: [{type: array, items: {type: integer}}]}}}`,
		body:   "l=1&l=2",
	}, {
		name:   "array without items that is not sent",
		schema: `{type: object, properties: {l: {type: [array, 'null']}, z: {type: string}}}`,
		body:   "z=1",
	}, {
		name:        "array without items",
		schema:      `{type: object, properties: {l: {type: [array, 'null']}}}`,
		body:        "l=1",
		errContains: "failed to decode request body",
	}}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			encoding := tc.encoding
			if encoding == "" {
				encoding = "{}"
			}
			router := setupTestRouter(t, fmt.Sprintf(`
openapi: 3.1.0
info:
  title: nullable form properties
  version: 1.0.0
paths:
  /items:
    post:
      requestBody:
        required: true
        content:
          application/x-www-form-urlencoded:
            schema: %s
            encoding: %s
      responses:
        '200':
          description: ok
`, tc.schema, encoding))

			req, err := http.NewRequest(http.MethodPost, "http://example.com/items", strings.NewReader(tc.body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)

			err = openapi3filter.ValidateRequest(t.Context(), &openapi3filter.RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			})
			if tc.errContains != "" {
				require.ErrorContains(t, err, tc.errContains)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestNullableArrayResponseHeader(t *testing.T) {
	t.Parallel()

	router := setupTestRouter(t, `
openapi: 3.1.0
info:
  title: nullable response header
  version: 1.0.0
paths:
  /items:
    get:
      responses:
        '200':
          description: ok
          headers:
            X-Ids:
              schema: `+nullableArraySchema+`
`)
	req, err := http.NewRequest(http.MethodGet, "http://example.com/items", nil)
	require.NoError(t, err)
	route, pathParams, err := router.FindRoute(req)
	require.NoError(t, err)

	validate := func(ids string) error {
		return openapi3filter.ValidateResponse(t.Context(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: pathParams, Route: route},
			Status:                 http.StatusOK,
			Header:                 http.Header{"X-Ids": {ids}},
		})
	}
	require.NoError(t, validate("1,2"))
	require.ErrorContains(t, validate("1,9"), "maximum: got 9, want 5")
}
