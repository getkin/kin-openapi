package openapi3_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// A float64 outside the int64 range comes back inside it when converted, so both
// validators have to reject it before an integer format validator sees it. The
// JSON Schema 2020-12 one is the validator openapi3filter uses on an OpenAPI 3.1+
// document.
func TestIntegerFormatOutOfInt64RangeWithJSONSchema2020(t *testing.T) {
	openapi3.KeepGlobalFormats(t)
	openapi3.DefineIntegerFormatValidator("anyInt64", openapi3.NewCallbackValidator(func(int64) error {
		return nil
	}))

	validators := []struct {
		name string
		opts []openapi3.SchemaValidationOption
	}{
		{"built-in", nil},
		{"2020-12", []openapi3.SchemaValidationOption{openapi3.EnableJSONSchema2020()}},
	}

	for _, format := range []string{"int64", "anyInt64"} {
		schema := &openapi3.Schema{
			Type:   &openapi3.Types{"integer"},
			Format: format,
		}

		for _, validator := range validators {
			t.Run(format+" "+validator.name, func(t *testing.T) {
				require.NoError(t, schema.VisitJSON(float64(42), validator.opts...))
				// math.MaxInt64 rounds up to 2^63 as a float64 and math.MinInt64 is exact,
				// so both bounds stay in range.
				require.NoError(t, schema.VisitJSON(float64(math.MaxInt64), validator.opts...))
				require.NoError(t, schema.VisitJSON(float64(math.MinInt64), validator.opts...))

				for _, value := range []float64{1e19, -1e19, 1e30, 1 << 64} {
					err := schema.VisitJSON(value, validator.opts...)
					require.ErrorContains(t, err, "value should be between -9223372036854775808 and 9223372036854775807")
				}
			})
		}
	}
}
