package routers_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/getkin/kin-openapi/routers/legacy"
)

// A server variable whose value contains a dot must match on both routers.
// gorillamux handed host variables gorilla/mux's default [^.]+ pattern, so
// the request matched only on the legacy router, which takes a variable up
// to the next literal character or '/'.
func TestServerVariableWithDot(t *testing.T) {
	const spec = `
openapi: 3.0.0
info: {title: t, version: "1"}
servers:
- url: http://example.{v}
  variables: {v: {default: com}}
paths:
  /items: {get: {responses: {"200": {description: ok}}}}
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	req, err := http.NewRequest("GET", "http://example.a.b/items", nil)
	require.NoError(t, err)

	mux, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)
	_, muxParams, muxErr := mux.FindRoute(req)
	require.NoError(t, muxErr)

	leg, err := legacy.NewRouter(doc)
	require.NoError(t, err)
	_, legParams, legErr := leg.FindRoute(req)
	require.NoError(t, legErr)

	require.Equal(t, legParams, muxParams)
	require.Equal(t, `a.b`, muxParams[`v`])
}
