package openapi3filter_test

import (
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// An exploded query object of oneOf must be validated as the subschema that
// actually decoded a value. A later object subschema decodes to an empty map
// when none of its properties are present, and that map used to replace the match.
func TestIssue1554(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.0.3
info: {title: repro, version: "1"}
paths:
  /optional-limit-first:
    get:
      parameters:
        - name: query
          in: query
          style: form
          explode: true
          schema:
            oneOf:
              - {$ref: "#/components/schemas/OptionalLimit"}
              - {$ref: "#/components/schemas/Token"}
      responses: {"200": {description: OK}}
  /limit-first:
    get:
      parameters:
        - name: query
          in: query
          style: form
          explode: true
          schema:
            oneOf:
              - {$ref: "#/components/schemas/Limit"}
              - {$ref: "#/components/schemas/Token"}
      responses: {"200": {description: OK}}
  /limit-last:
    get:
      parameters:
        - name: query
          in: query
          style: form
          explode: true
          schema:
            oneOf:
              - {$ref: "#/components/schemas/Token"}
              - {$ref: "#/components/schemas/Limit"}
      responses: {"200": {description: OK}}
  /any-token-last:
    get:
      parameters:
        - name: query
          in: query
          style: form
          explode: true
          schema:
            anyOf:
              - {$ref: "#/components/schemas/Limit"}
              - {$ref: "#/components/schemas/Token"}
      responses: {"200": {description: OK}}
components:
  schemas:
    OptionalLimit:
      type: object
      additionalProperties: false
      properties:
        limit: {type: integer, maximum: 100}
    Limit:
      type: object
      additionalProperties: false
      required: [limit]
      properties:
        limit: {type: integer, maximum: 100}
    Token:
      type: object
      additionalProperties: false
      required: [token]
      properties:
        token: {type: string}
`

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(loader.Context); err != nil {
		t.Fatal(err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		url   string
		valid bool
	}{
		{"/optional-limit-first?limit=500", false},
		{"/limit-first?limit=5", true},
		{"/limit-last?limit=5", true},
		{"/any-token-last?token=a", true},
	} {
		t.Run(tc.url, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.url, nil)
			route, pathParams, err := router.FindRoute(req)
			if err != nil {
				t.Fatal(err)
			}
			err = openapi3filter.ValidateRequest(t.Context(), &openapi3filter.RequestValidationInput{
				Request: req, PathParams: pathParams, Route: route,
			})
			if (err == nil) != tc.valid {
				t.Errorf("want valid=%v, got err: %v", tc.valid, err)
			}
		})
	}
}
