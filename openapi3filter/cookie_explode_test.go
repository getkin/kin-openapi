package openapi3filter

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// A cookie parameter defaults to style "form" with explode=true. Exploded, an
// array is sent as one cookie per item and an object as one cookie per
// property, as OpenAPI 3.2 defines for style "cookie":
// "ids=1; ids=2" and "R=100; G=200; B=150".
func TestCookieParameterDefaultExplode(t *testing.T) {
	t.Parallel()

	const spec = `
openapi: 3.0.3
info:
  title: exploded cookie parameters
  version: 1.0.0
paths:
  /array:
    get:
      parameters:
        - name: ids
          in: cookie
          schema:
            type: array
            items:
              type: integer
      responses:
        '200':
          description: ok
  /required-array:
    get:
      parameters:
        - name: ids
          in: cookie
          required: true
          schema:
            type: array
            items:
              type: integer
      responses:
        '200':
          description: ok
  /object:
    get:
      parameters:
        - name: color
          in: cookie
          schema:
            type: object
            properties:
              R:
                type: integer
              G:
                type: integer
              B:
                type: integer
      responses:
        '200':
          description: ok
  /required-object:
    get:
      parameters:
        - name: color
          in: cookie
          required: true
          schema:
            type: object
            properties:
              R:
                type: integer
              G:
                type: integer
      responses:
        '200':
          description: ok
  /free-form-object:
    get:
      parameters:
        - name: obj
          in: cookie
          schema:
            type: object
            additionalProperties:
              type: integer
      responses:
        '200':
          description: ok
  /string-object:
    get:
      parameters:
        - name: color
          in: cookie
          schema:
            type: object
            required: [R]
            properties:
              R:
                type: string
                enum: [red, green]
      responses:
        '200':
          description: ok
  /one-of-string-or-array:
    get:
      parameters:
        - name: x
          in: cookie
          schema:
            oneOf:
              - type: string
              - type: array
                items:
                  type: string
                minItems: 2
      responses:
        '200':
          description: ok
  /all-of-objects:
    get:
      parameters:
        - name: c
          in: cookie
          schema:
            allOf:
              - type: object
                properties:
                  R:
                    type: integer
              - type: object
                properties:
                  H:
                    type: integer
      responses:
        '200':
          description: ok
`

	router := setupTestRouter(t, spec)

	for _, tc := range []struct {
		name        string
		path        string
		cookie      string
		errContains string
	}{
		{name: "array cookie absent", path: "/array"},
		{name: "array with another cookie only", path: "/array", cookie: "session=abc"},
		{name: "array of one item", path: "/array", cookie: "ids=1"},
		{name: "array of repeated cookies", path: "/array", cookie: "ids=1; session=abc; ids=2"},
		{name: "array with an invalid item", path: "/array", cookie: "ids=1; ids=x", errContains: `parameter "ids" in cookie has an error: path 1: value x: an invalid integer`},
		{name: "required array cookie absent", path: "/required-array", cookie: "session=abc", errContains: `parameter "ids" in cookie has an error: value is required but missing`},
		{name: "object cookie absent", path: "/object"},
		{name: "object with another cookie only", path: "/object", cookie: "session=abc"},
		{name: "object of one cookie per property", path: "/object", cookie: "R=100; G=200; B=150"},
		{name: "object with an invalid property", path: "/object", cookie: "R=100; G=x", errContains: `parameter "color" in cookie has an error: path G: value x: an invalid integer`},
		{name: "object with a repeated property", path: "/object", cookie: "R=1; R=x"},
		{name: "object with an empty first property cookie", path: "/object", cookie: "R=; R=x", errContains: `parameter "color" in cookie has an error: path R: the cookie is repeated with an empty first value`},
		{name: "string object with an empty first property cookie", path: "/string-object", cookie: "R=; R=red", errContains: `parameter "color" in cookie has an error: path R: the cookie is repeated with an empty first value`},
		{name: "string object with a valid first property cookie", path: "/string-object", cookie: "R=red; R=x"},
		{name: "string object with an invalid property", path: "/string-object", cookie: "R=blue", errContains: `parameter "color" in cookie has an error: Error at "/R": value is not one of the allowed values`},
		{name: "array sent comma-separated", path: "/array", cookie: "ids=1,2", errContains: `parameter "ids" in cookie has an error: path 0: value 1,2: an invalid integer`},
		{name: "required object cookies absent", path: "/required-object", cookie: "session=abc", errContains: `parameter "color" in cookie has an error: value is required but missing`},
		{name: "required object sent as one cookie", path: "/required-object", cookie: "color=R,1,G,2", errContains: `parameter "color" in cookie has an error: value is required but missing`},
		{name: "required object with one property", path: "/required-object", cookie: "G=2"},
		{name: "object without declared properties", path: "/free-form-object", cookie: "a=1", errContains: `parameter "obj" in cookie has an error: invalid serialization method: style="form", explode=true`},
		{name: "oneOf keeps decoding a single string", path: "/one-of-string-or-array", cookie: "x=abc"},
		{name: "allOf of objects is still refused", path: "/all-of-objects", cookie: "R=1", errContains: `parameter "c" in cookie has an error: invalid serialization method: style="form", explode=true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, tc.path, nil)
			require.NoError(t, err)
			if tc.cookie != "" {
				req.Header.Set("Cookie", tc.cookie)
			}

			route, pathParams, err := router.FindRoute(req)
			require.NoError(t, err)

			err = ValidateRequest(t.Context(), &RequestValidationInput{
				Request:    req,
				PathParams: pathParams,
				Route:      route,
			})
			if tc.errContains != "" {
				require.ErrorContains(t, err, tc.errContains)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestCookieDecodeExploded(t *testing.T) {
	t.Parallel()

	sm := &openapi3.SerializationMethod{Style: "form", Explode: true}
	rgb := objectOf("R", integerSchema, "G", integerSchema, "B", integerSchema)

	for _, tc := range []struct {
		name      string
		cookie    string
		schema    *openapi3.SchemaRef
		want      any
		wantFound bool
	}{
		{name: "array", cookie: "ids=1; session=abc; ids=2", schema: integerArraySchema, want: []any{int64(1), int64(2)}, wantFound: true},
		{name: "array cookie absent", cookie: "session=abc", schema: integerArraySchema},
		{name: "object", cookie: "R=100; session=abc; G=200", schema: rgb, want: map[string]any{"R": int64(100), "G": int64(200)}, wantFound: true},
		{name: "object cookies absent", cookie: "session=abc", schema: rgb},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, "/", nil)
			require.NoError(t, err)
			req.Header.Set("Cookie", tc.cookie)

			dec := &cookieParamDecoder{req: req}
			var got any
			var found bool
			if tc.schema.Value.Type.Is("array") {
				var arr []any
				arr, found, err = dec.DecodeArray("ids", sm, tc.schema)
				if arr != nil {
					got = arr
				}
			} else {
				var obj map[string]any
				obj, found, err = dec.DecodeObject("color", sm, tc.schema)
				if obj != nil {
					got = obj
				}
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantFound, found)
			require.Equal(t, tc.want, got)
		})
	}
}
