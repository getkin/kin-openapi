package openapi3filter_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// A response header ref whose Value was never resolved, as a document built or
// amended in code may hold, must be reported the way ValidateResponse already
// reports an unresolved Response Object ("response has not been resolved") and
// the way (*openapi3.HeaderRef).Validate reports it ("found unresolved ref").
// validateResponseHeader used to dereference headerRef.Value with no nil
// check, panicking on the first response that reached the header.

const unresolvedHeaderRefSpec = `
openapi: 3.0.0
info: {title: t, version: 1.0.0}
paths:
  /a:
    get:
      responses:
        '200':
          description: ok
`

func buildUnresolvedHeaderInput(t *testing.T, headerRef *openapi3.HeaderRef) *openapi3filter.ResponseValidationInput {
	t.Helper()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(unresolvedHeaderRefSpec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(loader.Context))

	doc.Paths.Value("/a").Get.Responses.Status(200).Value.Headers = map[string]*openapi3.HeaderRef{
		"X-Rate-Limit": headerRef,
	}

	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodGet, "/a", nil)
	require.NoError(t, err)
	route, pathParams, err := router.FindRoute(req)
	require.NoError(t, err)

	return &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req, PathParams: pathParams, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		},
		Status: http.StatusOK,
		Header: http.Header{"X-Rate-Limit": []string{"10"}},
		Body:   io.NopCloser(strings.NewReader("")),
	}
}

func TestValidateResponseUnresolvedHeaderRefNoPanic(t *testing.T) {
	t.Parallel()

	input := buildUnresolvedHeaderInput(t, &openapi3.HeaderRef{Ref: "#/components/headers/RateLimit"})

	var respErr error
	panicVal := catchPanicValue(func() {
		respErr = openapi3filter.ValidateResponse(t.Context(), input)
	})
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, respErr, `response header "X-Rate-Limit" has not been resolved`)
}

func TestValidateResponseNilHeaderRefNoPanic(t *testing.T) {
	t.Parallel()

	input := buildUnresolvedHeaderInput(t, nil)

	var respErr error
	panicVal := catchPanicValue(func() {
		respErr = openapi3filter.ValidateResponse(t.Context(), input)
	})
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, respErr, `response header "X-Rate-Limit" has not been resolved`)
}
