package openapi2conv_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestQueryAllowEmptyValue(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"", "binary"} {
		t.Run("format="+format, func(t *testing.T) {
			t.Parallel()
			param := &openapi2.Parameter{
				Name:            "q",
				In:              "query",
				Type:            &openapi3.Types{"string"},
				Format:          format,
				AllowEmptyValue: true,
			}
			ref, _, _, err := openapi2conv.ToV3Parameter(nil, param, nil)
			require.NoError(t, err)
			require.True(t, ref.Value.AllowEmptyValue)
			require.False(t, ref.Value.Schema.Value.AllowEmptyValue)

			back, err := openapi2conv.FromV3Parameter(ref, nil)
			require.NoError(t, err)
			require.Equal(t, param, back)
		})
	}
}
