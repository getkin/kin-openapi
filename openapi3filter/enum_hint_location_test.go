package openapi3filter_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// The "perhaps you intended '?name=a&name=b'" hint spells a query string, so it
// makes no sense for a parameter that is sent anywhere else.
func TestConvertErrorsNoQueryHintOutsideQuery(t *testing.T) {
	const spec = `
openapi: 3.0.3
info: {title: API, version: "1"}
paths:
  /pets:
    get:
      parameters:
        - {name: x-color, in: header, schema: {type: string, enum: [red, blue]}}
      responses:
        "200": {description: ok}
  /colors/{color}:
    get:
      parameters:
        - {name: color, in: path, required: true, schema: {type: string, enum: [red, blue]}}
      responses:
        "200": {description: ok}
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(loader.Context))

	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	for _, test := range []struct {
		in     string
		target string
		header http.Header
	}{
		{in: "header", target: "/pets", header: http.Header{"X-Color": {"red,blue"}}},
		{in: "path", target: "/colors/red,blue"},
	} {
		t.Run(test.in, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, test.target, nil)
			require.NoError(t, err)
			if test.header != nil {
				req.Header = test.header
			}

			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)

			err = openapi3filter.ValidateRequest(t.Context(), &openapi3filter.RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			})

			var validationErr *openapi3filter.ValidationError
			require.ErrorAs(t, openapi3filter.ConvertErrors(err), &validationErr)
			require.Equal(t, "value red,blue at / must be one of: red, blue", validationErr.Detail)
		})
	}
}
