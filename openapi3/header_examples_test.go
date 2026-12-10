package openapi3_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func loadHeaderDoc(t *testing.T, version, header string) (*openapi3.T, error) {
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
` + header + `
`
	loader := openapi3.NewLoader()
	return loader.LoadFromData([]byte(spec))
}

// The Header Object states both example rules itself, under "Fixed Fields for
// use with schema", and 3.0.4 and 3.1.1 word them identically. Parameter and
// Media Type already apply them; a header used to escape both.
func TestHeaderExampleAndExamplesAreExclusive(t *testing.T) {
	t.Parallel()

	const both = `              schema: { type: string }
              example: aaa
              examples:
                one: { value: bbb }`

	for _, version := range []string{"3.0.0", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			doc, err := loadHeaderDoc(t, version, both)
			require.NoError(t, err)

			err = doc.Validate(t.Context())
			require.ErrorContains(t, err, "header example and examples are mutually exclusive")

			var coded openapi3.CodedError
			require.True(t, errors.As(err, &coded))
			require.Equal(t, "example-examples-mutually-exclusive", coded.Code())

			var mee *openapi3.MutuallyExclusiveFieldsError
			require.True(t, errors.As(err, &mee))
			require.Equal(t, "example", mee.Field1)
			require.Equal(t, "examples", mee.Field2)
		})
	}

	t.Run("the pair stays exclusive with example values not validated", func(t *testing.T) {
		doc, err := loadHeaderDoc(t, "3.0.0", both)
		require.NoError(t, err)

		err = doc.Validate(t.Context(), openapi3.DisableExamplesValidation())
		require.ErrorContains(t, err, "header example and examples are mutually exclusive")
	})
}

func TestHeaderExampleMustMatchItsSchema(t *testing.T) {
	t.Parallel()

	t.Run("a singular example of the wrong type", func(t *testing.T) {
		doc, err := loadHeaderDoc(t, "3.0.0", `              schema: { type: string }
              example: 12345`)
		require.NoError(t, err)

		err = doc.Validate(t.Context())
		require.ErrorContains(t, err, "value must be a string")

		var coded openapi3.CodedError
		require.True(t, errors.As(err, &coded))
		require.Equal(t, "example-violates-schema", coded.Code())
	})

	t.Run("a named example of the wrong type names itself", func(t *testing.T) {
		doc, err := loadHeaderDoc(t, "3.0.0", `              schema: { type: integer }
              examples:
                oops: { value: not-an-integer }`)
		require.NoError(t, err)

		err = doc.Validate(t.Context())
		require.ErrorContains(t, err, "value must be an integer")

		var hev *openapi3.HeaderExampleValidationError
		require.True(t, errors.As(err, &hev))
		require.Equal(t, "oops", hev.ExampleName)
	})

	t.Run("DisableExamplesValidation keeps a mismatching example", func(t *testing.T) {
		doc, err := loadHeaderDoc(t, "3.0.0", `              schema: { type: string }
              example: 12345`)
		require.NoError(t, err)

		require.NoError(t, doc.Validate(t.Context(), openapi3.DisableExamplesValidation()))
	})
}

// Over-rejecting would be the worse bug of the two, so pin what must keep
// validating.
func TestHeaderExamplesThatRemainValid(t *testing.T) {
	t.Parallel()

	for name, header := range map[string]string{
		"neither example nor examples": `              schema: { type: string }`,
		"a matching singular example": `              schema: { type: string }
              example: aaa`,
		"a matching named example": `              schema: { type: integer }
              examples:
                one: { value: 7 }`,
		"examples alongside content rather than schema": `              content:
                application/json:
                  schema: { type: string }
              example: aaa`,
	} {
		t.Run(name, func(t *testing.T) {
			doc, err := loadHeaderDoc(t, "3.0.0", header)
			require.NoError(t, err)
			require.NoError(t, doc.Validate(t.Context()))
		})
	}
}
