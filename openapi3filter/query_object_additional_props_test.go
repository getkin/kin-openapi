package openapi3filter_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func TestRequiredQueryObjectAdditionalProperties(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.0.3
info:
  title: Query object test
  version: "1.0"
paths:
  /form:
    get:
      parameters:
        - name: labels
          in: query
          required: true
          style: form
          explode: false
          schema:
            type: object
            additionalProperties:
              type: string
      responses:
        "200":
          description: ok
  /space:
    get:
      parameters:
        - name: labels
          in: query
          required: true
          style: spaceDelimited
          explode: false
          schema:
            type: object
            additionalProperties:
              type: string
      responses:
        "200":
          description: ok
  /pipe:
    get:
      parameters:
        - name: labels
          in: query
          required: true
          style: pipeDelimited
          explode: false
          schema:
            type: object
            additionalProperties:
              type: string
      responses:
        "200":
          description: ok
  /deep:
    get:
      parameters:
        - name: labels
          in: query
          required: true
          style: deepObject
          explode: true
          schema:
            type: object
            additionalProperties:
              type: string
      responses:
        "200":
          description: ok
  /form-explode:
    get:
      parameters:
        - name: labels
          in: query
          required: true
          style: form
          explode: true
          schema:
            type: object
            additionalProperties:
              type: string
      responses:
        "200":
          description: ok
`

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, pathParams, err := router.FindRoute(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		err = openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{
			Request:    r,
			PathParams: pathParams,
			Route:      route,
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	testCases := []struct {
		name       string
		target     string
		wantStatus int
		wantSubstr string
	}{
		{name: "form non-explode present", target: "/form?labels=env,prod,team,core", wantStatus: http.StatusOK},
		{name: "form non-explode missing", target: "/form", wantStatus: http.StatusBadRequest, wantSubstr: "value is required but missing"},
		{name: "spaceDelimited present", target: "/space?labels=env%20prod%20team%20core", wantStatus: http.StatusOK},
		{name: "spaceDelimited missing", target: "/space", wantStatus: http.StatusBadRequest, wantSubstr: "value is required but missing"},
		{name: "pipeDelimited present", target: "/pipe?labels=env|prod|team|core", wantStatus: http.StatusOK},
		{name: "pipeDelimited missing", target: "/pipe", wantStatus: http.StatusBadRequest, wantSubstr: "value is required but missing"},
		{name: "deepObject present", target: "/deep?labels[env]=prod", wantStatus: http.StatusOK},
		{name: "deepObject missing", target: "/deep?other=1", wantStatus: http.StatusBadRequest, wantSubstr: "value is required but missing"},
		{name: "form explode unrelated param stays missing", target: "/form-explode?other=1", wantStatus: http.StatusBadRequest, wantSubstr: "value is required but missing"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := srv.Client().Get(srv.URL + tc.target)
			require.NoError(t, err)
			defer resp.Body.Close()

			var body bytes.Buffer
			_, err = body.ReadFrom(resp.Body)
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, resp.StatusCode, "response body: %s", body.String())
			if tc.wantSubstr != "" {
				require.Contains(t, body.String(), tc.wantSubstr)
			}
		})
	}
}
