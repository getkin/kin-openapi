package openapi3filter

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateResponseContentTypeHeaderAnyCase(t *testing.T) {
	t.Parallel()

	spec := func(headerName string) string {
		return `
openapi: 3.0.0
info:
  title: 'Validator'
  version: 0.0.1
paths:
  /quota:
    get:
      responses:
        '200':
          description: Ok
          headers:
            ` + headerName + `:
              required: true
              schema:
                type: integer
`
	}

	validate := func(t *testing.T, headerName string, header http.Header) error {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, "/quota", nil)
		require.NoError(t, err)
		router := setupTestRouter(t, spec(headerName))
		route, pathParams, err := router.FindRoute(req)
		require.NoError(t, err)

		return ValidateResponse(t.Context(), &ResponseValidationInput{
			RequestValidationInput: &RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			},
			Status: http.StatusOK,
			Header: header,
			Body:   io.NopCloser(strings.NewReader("")),
		})
	}

	sent := http.Header{"Content-Type": {"application/json"}}

	for _, tt := range []struct {
		name       string
		headerName string
		sent       http.Header
		wantErrMsg string
	}{
		{
			name:       "canonical spelling is ignored",
			headerName: "Content-Type",
			sent:       sent,
		},
		{
			name:       "lower case spells the same header",
			headerName: "content-type",
			sent:       sent,
		},
		{
			name:       "upper case spells the same header",
			headerName: "CONTENT-TYPE",
			sent:       sent,
		},
		{
			name:       "required is ignored with no Content-Type in the response",
			headerName: "content-type",
			sent:       http.Header{},
		},
		{
			name:       "a header that only looks similar is still validated",
			headerName: "x-content-type",
			sent:       http.Header{"X-Content-Type": {"application/json"}},
			wantErrMsg: `unable to decode header "x-content-type" value`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validate(t, tt.headerName, tt.sent)
			if tt.wantErrMsg == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErrMsg)
		})
	}
}
