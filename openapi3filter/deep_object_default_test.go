package openapi3filter

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

const deepObjectDefaultSpec = `{
  "openapi": "3.0.3",
  "info": {"title": "orders", "version": "1.0.0"},
  "paths": {
    "/orders": {
      "get": {
        "parameters": [
          {
            "in": "query",
            "name": "filter",
            "style": "deepObject",
            "explode": true,
            "schema": {
              "type": "object",
              "properties": {
                "status": {"type": "string"},
                "priority": {"type": "integer"}
              },
              "default": {"status": "open", "priority": 2}
            }
          },
          {
            "in": "query",
            "name": "page",
            "schema": {"type": "integer"}
          }
        ],
        "responses": {"200": {"description": "ok"}}
      }
    }
  }
}`

func TestDeepObjectQueryDefaultSerialization(t *testing.T) {
	t.Parallel()

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(deepObjectDefaultSpec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(loader.Context))
	router, err := gorillamux.NewRouter(doc)
	require.NoError(t, err)

	for _, tc := range []struct {
		name    string
		target  string
		options *Options
		want    url.Values
	}{
		{
			name:   "empty query",
			target: "/orders",
			want: url.Values{
				"filter[status]":   {"open"},
				"filter[priority]": {"2"},
			},
		},
		{
			name:   "other query parameter present",
			target: "/orders?page=3",
			want: url.Values{
				"filter[status]":   {"open"},
				"filter[priority]": {"2"},
				"page":             {"3"},
			},
		},
		{
			name:   "explicit filter wins",
			target: "/orders?filter[status]=closed",
			want:   url.Values{"filter[status]": {"closed"}},
		},
		{
			name:    "setting defaults skipped",
			target:  "/orders?page=3",
			options: &Options{SkipSettingDefaults: true},
			want:    url.Values{"page": {"3"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tc.target, nil)
			require.NoError(t, err)
			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)
			input := &RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
				Options:    tc.options,
			}
			require.NoError(t, ValidateRequest(loader.Context, input))
			require.Equal(t, tc.want, req.URL.Query())

			// Defaults written to the request must revalidate unchanged.
			revalidate := &RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
				Options:    tc.options,
			}
			require.NoError(t, ValidateRequest(loader.Context, revalidate))
			require.Equal(t, tc.want, req.URL.Query())
		})
	}
}
