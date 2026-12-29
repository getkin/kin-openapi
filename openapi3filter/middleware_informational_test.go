package openapi3filter_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func TestValidatorInformationalStatus(t *testing.T) {
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(`
openapi: 3.0.3
info: {title: title, version: 1.0.0}
paths:
  /items:
    get:
      responses:
        '404': {description: Not found}
`))
	require.NoError(t, err)
	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("missing"))
	})

	for name, strict := range map[string]bool{"warn": false, "strict": true} {
		t.Run(name, func(t *testing.T) {
			validator := openapi3filter.NewValidator(router, openapi3filter.Strict(strict))
			server := httptest.NewServer(validator.Middleware(handler))
			defer server.Close()

			resp, err := server.Client().Get(server.URL + "/items")
			require.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)

			require.Equal(t, http.StatusNotFound, resp.StatusCode)
			require.Equal(t, "missing", string(body))
		})
	}
}
