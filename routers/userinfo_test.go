package routers_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/getkin/kin-openapi/routers/legacy"
)

// The userinfo of a request URL is not part of its host: it must not match
// a server URL template variable.
func TestRoutersIgnoreURLUserinfo(t *testing.T) {
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(`
openapi: 3.0.0
info: {title: t, version: "1"}
servers:
- url: http://example.{v}
  variables: {v: {default: v1, enum: [v1, v2]}}
paths:
  /items: {get: {responses: {"200": {description: ok}}}}
`))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))
	mux, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)
	leg, err := legacy.NewRouter(doc)
	require.NoError(t, err)

	req, err := http.NewRequest("GET", "http://example.@v3/items", nil)
	require.NoError(t, err)
	_, _, err = mux.FindRoute(req)
	require.EqualError(t, err, "no matching operation was found")
	_, _, err = leg.FindRoute(req)
	require.EqualError(t, err, "no matching operation was found")

	req, err = http.NewRequest("GET", "http://user@example.v2/items", nil)
	require.NoError(t, err)
	_, muxParams, err := mux.FindRoute(req)
	require.NoError(t, err)
	_, legParams, err := leg.FindRoute(req)
	require.NoError(t, err)
	require.Equal(t, "v2", legParams["v"])
	require.Equal(t, legParams["v"], muxParams["v"])
}
