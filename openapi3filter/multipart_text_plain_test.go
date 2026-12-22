package openapi3filter_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func TestMultipartTextPlainMediaTypeNormalization(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.0.3
info:
  title: Multipart test
  version: "1.0"
paths:
  /upload:
    post:
      requestBody:
        required: true
        content:
          multipart/form-data:
            schema:
              type: object
              required: [count, ratio, active]
              properties:
                count:
                  type: integer
                ratio:
                  type: number
                active:
                  type: boolean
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
		name        string
		contentType string
		countVal    string
		wantStatus  int
		wantSubstr  string
	}{
		{name: "omitted content type", contentType: "", countVal: "42", wantStatus: http.StatusOK},
		{name: "lowercase text/plain", contentType: "text/plain", countVal: "42", wantStatus: http.StatusOK},
		{name: "charset parameter", contentType: "text/plain; charset=utf-8", countVal: "42", wantStatus: http.StatusOK},
		{name: "uppercase media type", contentType: "TEXT/PLAIN", countVal: "42", wantStatus: http.StatusOK},
		{name: "mixed case with charset", contentType: "Text/Plain; charset=UTF-8", countVal: "42", wantStatus: http.StatusOK},
		{name: "invalid integer with charset", contentType: "text/plain; charset=utf-8", countVal: "abc", wantStatus: http.StatusBadRequest, wantSubstr: "an invalid integer"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)
			for _, field := range []struct{ name, val string }{
				{"count", tc.countVal},
				{"ratio", "3.5"},
				{"active", "true"},
			} {
				h := make(textproto.MIMEHeader)
				h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q`, field.name))
				if tc.contentType != "" {
					h.Set("Content-Type", tc.contentType)
				}
				part, err := mw.CreatePart(h)
				require.NoError(t, err)
				_, err = part.Write([]byte(field.val))
				require.NoError(t, err)
			}
			require.NoError(t, mw.Close())

			req, err := http.NewRequest(http.MethodPost, srv.URL+"/upload", &body)
			require.NoError(t, err)
			req.Header.Set("Content-Type", mw.FormDataContentType())

			resp, err := srv.Client().Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			var respBuf bytes.Buffer
			_, err = respBuf.ReadFrom(resp.Body)
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, resp.StatusCode, "response body: %s", respBuf.String())
			if tc.wantSubstr != "" {
				require.Contains(t, respBuf.String(), tc.wantSubstr)
			}
		})
	}
}
