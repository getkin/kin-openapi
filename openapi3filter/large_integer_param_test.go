package openapi3filter_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3filter"
)

// Integers outside the int64 range used to be rejected in parameters, whatever
// the format of the schema, although a JSON body accepts them.
func TestLargeIntegerParameters(t *testing.T) {
	t.Parallel()

	const (
		maxInt64      = "9223372036854775807"
		maxInt64Plus1 = "9223372036854775808"
		maxUint64     = "18446744073709551615"
		belowMinInt64 = "-9223372036854775809"
	)

	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, tc := range []struct {
			name        string
			schema      string
			value       string
			errContains string
		}{
			{name: "uint64 max int64", schema: `{type: integer, format: uint64}`, value: maxInt64},
			{name: "uint64 above max int64", schema: `{type: integer, format: uint64}`, value: maxInt64Plus1},
			{name: "uint64 max uint64", schema: `{type: integer, format: uint64}`, value: maxUint64},
			{name: "uint64 leading zeros", schema: `{type: integer, format: uint64}`, value: "00" + maxUint64},
			{name: "no format above max int64", schema: `{type: integer}`, value: maxInt64Plus1},
			{name: "no format below min int64", schema: `{type: integer}`, value: belowMinInt64},
			{name: "enum", schema: `{type: integer, enum: [` + maxUint64 + `]}`, value: maxUint64},
			{name: "above maximum", schema: `{type: integer, maximum: 10}`, value: maxUint64, errContains: "10"},
			{name: "below minimum", schema: `{type: integer, minimum: 0}`, value: belowMinInt64, errContains: "0"},
			{name: "int64 above max int64", schema: `{type: integer, format: int64}`, value: maxInt64Plus1, errContains: "value out of range"},
			{name: "int64 below min int64", schema: `{type: integer, format: int64}`, value: belowMinInt64, errContains: "value out of range"},
			{name: "int32 above max int64", schema: `{type: integer, format: int32}`, value: maxInt64Plus1, errContains: "value out of range"},
			// strconv reports these as out of range too: it stops reading at the overflow.
			{name: "trailing letters", schema: `{type: integer}`, value: maxUint64 + "00abc", errContains: "an invalid integer"},
			{name: "fraction", schema: `{type: integer}`, value: maxUint64 + "00.5", errContains: "an invalid integer"},
			{name: "exponent", schema: `{type: integer}`, value: maxUint64 + "00e1", errContains: "an invalid integer"},
		} {
			router := setupTestRouter(t, `
openapi: `+version+`
info: {title: large integers, version: "1"}
paths:
  /query:
    get:
      parameters: [{name: id, in: query, schema: `+tc.schema+`}]
      responses: {"200": {description: ok}}
  /array:
    get:
      parameters: [{name: id, in: query, explode: false, schema: {type: array, items: `+tc.schema+`}}]
      responses: {"200": {description: ok}}
  /path/{id}:
    get:
      parameters: [{name: id, in: path, required: true, schema: `+tc.schema+`}]
      responses: {"200": {description: ok}}
  /header:
    get:
      parameters: [{name: X-Id, in: header, schema: `+tc.schema+`}]
      responses: {"200": {description: ok}}
  /cookie:
    get:
      parameters: [{name: id, in: cookie, schema: `+tc.schema+`}]
      responses: {"200": {description: ok}}
  /form:
    post:
      requestBody: {content: {application/x-www-form-urlencoded: {schema: {type: object, properties: {id: `+tc.schema+`}}}}}
      responses: {"200": {description: ok}}
`)

			newRequest := func(method, url, body string) *http.Request {
				req, err := http.NewRequest(method, url, strings.NewReader(body))
				require.NoError(t, err)
				return req
			}
			header := newRequest(http.MethodGet, "/header", "")
			header.Header.Set("X-Id", tc.value)
			cookie := newRequest(http.MethodGet, "/cookie", "")
			cookie.AddCookie(&http.Cookie{Name: "id", Value: tc.value})
			form := newRequest(http.MethodPost, "/form", "id="+tc.value)
			form.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			for in, req := range map[string]*http.Request{
				"query":  newRequest(http.MethodGet, "/query?id="+tc.value, ""),
				"array":  newRequest(http.MethodGet, "/array?id=1,"+tc.value, ""),
				"path":   newRequest(http.MethodGet, "/path/"+tc.value, ""),
				"header": header,
				"cookie": cookie,
				"form":   form,
			} {
				if tc.name == "enum" && (in == "array" || version == "3.1.0") {
					// 1 is not in the enum, and OpenAPI 3.1 validation compares with
					// the enum value rounded to a float64, for a JSON body too.
					continue
				}
				t.Run(version+"/"+tc.name+"/"+in, func(t *testing.T) {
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
	}
}
