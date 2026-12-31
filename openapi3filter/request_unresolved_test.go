package openapi3filter_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

const unresolvedRequestSpec = `
openapi: 3.0.0
info: {title: t, version: 1.0.0}
paths:
  /a:
    get:
      responses:
        '200':
          description: ok
`

func buildUnresolvedRequestInput(t *testing.T, mutate func(op *openapi3.Operation, pi *openapi3.PathItem)) *openapi3filter.RequestValidationInput {
	t.Helper()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(unresolvedRequestSpec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(loader.Context))
	pi := doc.Paths.Value("/a")
	mutate(pi.Get, pi)
	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodGet, "/a", nil)
	require.NoError(t, err)
	route, pathParams, err := router.FindRoute(req)
	require.NoError(t, err)
	return &openapi3filter.RequestValidationInput{
		Request: req, PathParams: pathParams, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
}

func TestValidateRequestUnresolvedOperationParameterRefNoPanic(t *testing.T) {
	t.Parallel()
	input := buildUnresolvedRequestInput(t, func(op *openapi3.Operation, pi *openapi3.PathItem) {
		op.Parameters = openapi3.Parameters{{Ref: "#/components/parameters/Limit"}}
	})
	var err error
	panicVal := catchPanicValue(func() { err = openapi3filter.ValidateRequest(t.Context(), input) })
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, err, "has not been resolved")
}

func TestValidateRequestUnresolvedPathItemParameterRefNoPanic(t *testing.T) {
	t.Parallel()
	input := buildUnresolvedRequestInput(t, func(op *openapi3.Operation, pi *openapi3.PathItem) {
		pi.Parameters = openapi3.Parameters{{Ref: "#/components/parameters/Limit"}}
	})
	var err error
	panicVal := catchPanicValue(func() { err = openapi3filter.ValidateRequest(t.Context(), input) })
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, err, "has not been resolved")
}

func TestValidateRequestNilParameterRefNoPanic(t *testing.T) {
	t.Parallel()
	input := buildUnresolvedRequestInput(t, func(op *openapi3.Operation, pi *openapi3.PathItem) {
		op.Parameters = openapi3.Parameters{nil}
	})
	var err error
	panicVal := catchPanicValue(func() { err = openapi3filter.ValidateRequest(t.Context(), input) })
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, err, "has not been resolved")
}

func TestValidateRequestUnresolvedRequestBodyRefNoPanic(t *testing.T) {
	t.Parallel()
	input := buildUnresolvedRequestInput(t, func(op *openapi3.Operation, pi *openapi3.PathItem) {
		op.RequestBody = &openapi3.RequestBodyRef{Ref: "#/components/requestBodies/Body"}
	})
	var err error
	panicVal := catchPanicValue(func() { err = openapi3filter.ValidateRequest(t.Context(), input) })
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, err, "request body has not been resolved")
}

func TestValidateRequestUnresolvedRefsMultiError(t *testing.T) {
	t.Parallel()
	input := buildUnresolvedRequestInput(t, func(op *openapi3.Operation, pi *openapi3.PathItem) {
		op.Parameters = openapi3.Parameters{{Ref: "#/components/parameters/Limit"}}
		op.RequestBody = &openapi3.RequestBodyRef{Ref: "#/components/requestBodies/Body"}
	})
	input.Options.MultiError = true
	var err error
	panicVal := catchPanicValue(func() { err = openapi3filter.ValidateRequest(t.Context(), input) })
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, err, `parameter "#/components/parameters/Limit" has not been resolved`)
	require.ErrorContains(t, err, "request body has not been resolved")
}

func TestValidateParameterAndRequestBodyNilNoPanic(t *testing.T) {
	t.Parallel()
	input := buildUnresolvedRequestInput(t, func(op *openapi3.Operation, pi *openapi3.PathItem) {})
	var err error
	panicVal := catchPanicValue(func() { err = openapi3filter.ValidateParameter(t.Context(), input, nil) })
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, err, "parameter has not been resolved")
	panicVal = catchPanicValue(func() { err = openapi3filter.ValidateRequestBody(t.Context(), input, nil) })
	require.Nil(t, panicVal, "must not panic")
	require.ErrorContains(t, err, "request body has not been resolved")
}
