package openapi3filter

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func TestSetDefaultOfArrayHeaderAndCookieParameters(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.0.3
info: {title: title, version: 1.0.0}
paths:
  /items:
    get:
      parameters:
      - {in: header, name: X-Tags, schema: {type: array, items: {type: string, enum: [a, b]}, default: [a, b]}}
      - {in: cookie, name: ids, schema: {type: array, items: {type: integer}, default: [1, 2]}}
      - {in: cookie, name: sizes, explode: false, schema: {type: array, items: {type: integer}, default: [3, 4]}}
      responses:
        '200': {description: OK}
`

	sl := openapi3.NewLoader()
	doc, err := sl.LoadFromData([]byte(spec))
	require.NoError(t, err)
	err = doc.Validate(sl.Context)
	require.NoError(t, err)
	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	httpReq, err := http.NewRequest(http.MethodGet, "/items", nil)
	require.NoError(t, err)
	route, pathParams, err := router.FindRoute(httpReq)
	require.NoError(t, err)

	validate := func() error {
		return ValidateRequest(sl.Context, &RequestValidationInput{
			Request:    httpReq,
			PathParams: pathParams,
			Route:      route,
		})
	}
	require.NoError(t, validate())

	require.Equal(t, "a,b", httpReq.Header.Get("X-Tags"))

	var ids []string
	for _, cookie := range httpReq.CookiesNamed("ids") {
		ids = append(ids, cookie.Value)
	}
	require.Equal(t, []string{"1", "2"}, ids)

	sizes, err := httpReq.Cookie("sizes")
	require.NoError(t, err)
	require.Equal(t, "3,4", sizes.Value)

	// The request with its defaults set is itself valid
	require.NoError(t, validate())
}
