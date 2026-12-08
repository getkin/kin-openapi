package openapi3filter_test

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func TestIssue1127(t *testing.T) {
	t.Parallel()

	// The request body is optional (`required` is not set, so it defaults to
	// false) but the documented `application/json` content has a schema that
	// requires a property.
	spec := `
openapi: 3.0.0
info:
  version: 1.0.0
  title: Sample API
components:
  schemas:
    TestRequest:
      type: object
      required: [field]
      properties:
        field:
          type: string
paths:
  /test:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/TestRequest'
      responses:
        '200':
          description: Successful response
`[1:]

	loader := openapi3.NewLoader()
	ctx := loader.Context
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(ctx))

	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	for _, testcase := range []struct {
		name        string
		body        io.Reader
		contentType string
		shouldFail  bool
	}{
		{
			name:        "empty JSON object with a documented content type fails schema validation",
			body:        bytes.NewReader([]byte("{}")),
			contentType: "application/json",
			shouldFail:  true,
		},
		{
			name:        "empty body with a documented content type fails validation",
			body:        bytes.NewReader([]byte("")),
			contentType: "application/json",
			shouldFail:  true,
		},
		{
			name:        "empty body without a content type is still accepted",
			body:        bytes.NewReader([]byte("")),
			contentType: "",
			shouldFail:  false,
		},
		{
			name:        "omitted body without a content type is still accepted",
			body:        nil,
			contentType: "",
			shouldFail:  false,
		},
	} {
		t.Run(testcase.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, "/test", testcase.body)
			require.NoError(t, err)
			if testcase.contentType != "" {
				req.Header.Set("Content-Type", testcase.contentType)
			}

			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)

			validationInput := &openapi3filter.RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			}
			err = openapi3filter.ValidateRequest(ctx, validationInput)
			if testcase.shouldFail {
				require.Error(t, err, "this request must not validate: "+testcase.name)
			} else {
				require.NoError(t, err, "this request must validate: "+testcase.name)
			}
		})
	}
}
