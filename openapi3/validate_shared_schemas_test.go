package openapi3_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestValidateSharedSchemaOnce(t *testing.T) {
	doc := loadDoc(t, `
openapi: 3.0.0
info: { title: t, version: "1" }
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: { $ref: "#/components/schemas/A" }
components:
  schemas:
    A: { type: object, properties: { s: { $ref: "#/components/schemas/Shared" } } }
    B: { type: object, properties: { s: { $ref: "#/components/schemas/Shared" } } }
    C: { type: object, properties: { b: { $ref: "#/components/schemas/B" }, c: { $ref: "#/components/schemas/C" } } }
    Shared: { type: string, pattern: "^shared$" }
`)

	compiled := 0
	compiler := openapi3.SetRegexCompiler(func(expr string) (openapi3.RegexMatcher, error) {
		compiled++
		return regexp.Compile(expr)
	})
	require.NoError(t, doc.Validate(t.Context(), compiler))
	require.Equal(t, 1, compiled)

	// Nothing is kept for the next validation.
	doc.Components.Schemas["Shared"].Value.Pattern = "("
	require.Error(t, doc.Validate(t.Context(), compiler))
}

func TestValidateSharedInvalidSchemaReportedForEachUse(t *testing.T) {
	doc := loadDoc(t, `
openapi: 3.0.0
info: { title: t, version: "1" }
paths: {}
components:
  schemas:
    A: { type: object, properties: { s: { $ref: "#/components/schemas/Shared" } } }
    B: { type: object, properties: { s: { $ref: "#/components/schemas/Shared" } } }
    Shared: { type: array }
`)

	require.Equal(t, 3, countLeaves(doc.Validate(t.Context(), openapi3.EnableMultiError())))
}

func TestValidateSharedSchemaInResponse(t *testing.T) {
	doc := loadDoc(t, `
openapi: 3.0.0
info: { title: t, version: "1" }
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          headers:
            X-A: { schema: { $ref: "#/components/schemas/A" } }
components:
  schemas:
    A:
      type: object
      properties: { id: { type: string, writeOnly: true } }
      example: { id: a }
`)

	// The example is valid for the component but not for the response.
	require.ErrorContains(t, doc.Validate(t.Context()), "writeOnly")
}
