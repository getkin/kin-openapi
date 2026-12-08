package openapi3_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func loadHeaderWithTrait(t *testing.T, version, field string) *openapi3.T {
	t.Helper()

	spec := `
openapi: ` + version + `
info: { title: t, version: "1" }
paths:
  /x:
    get:
      responses:
        "200":
          description: ok
          headers:
            X-Trace:
              schema: { type: string }
              ` + field + `: true
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(spec))
	require.NoError(t, err)
	return doc
}

// A header's location is fixed, so allowEmptyValue and allowReserved mean
// nothing on it and the spec forbids both. 3.0.4 and 3.1.1 carry the rule in
// the same sentence that pins style to simple, which Validate already applies.
func TestHeaderForbidsLocationOnlyTraits(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"3.0.0", "3.1.0"} {
		for field, code := range map[string]string{
			"allowEmptyValue": "allow-empty-value-forbidden",
			"allowReserved":   "allow-reserved-forbidden",
		} {
			t.Run(version+" "+field, func(t *testing.T) {
				doc := loadHeaderWithTrait(t, version, field)

				err := doc.Validate(t.Context())
				require.ErrorContains(t, err,
					"header '"+field+"' MUST NOT be used, it only applies to query parameters")

				var coded openapi3.CodedError
				require.True(t, errors.As(err, &coded))
				require.Equal(t, code, coded.Code())

				var ffe *openapi3.ForbiddenFieldError
				require.True(t, errors.As(err, &ffe))
				require.Equal(t, field, ffe.Field)
			})
		}
	}

	t.Run("a response header without either trait still validates", func(t *testing.T) {
		loader := openapi3.NewLoader()
		doc, err := loader.LoadFromData([]byte(`
openapi: 3.0.0
info: { title: t, version: "1" }
paths:
  /x:
    get:
      responses:
        "200":
          description: ok
          headers:
            X-Trace:
              schema: { type: string }
`))
		require.NoError(t, err)
		require.NoError(t, doc.Validate(t.Context()))
	})

	t.Run("the same fields stay legal on a query parameter", func(t *testing.T) {
		loader := openapi3.NewLoader()
		doc, err := loader.LoadFromData([]byte(`
openapi: 3.0.0
info: { title: t, version: "1" }
paths:
  /x:
    get:
      parameters:
      - name: q
        in: query
        allowEmptyValue: true
        allowReserved: true
        schema: { type: string }
      responses:
        "200": { description: ok }
`))
		require.NoError(t, err)
		require.NoError(t, doc.Validate(t.Context()))
	})
}
