package openapi3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestIssue1499(t *testing.T) {
	t.Parallel()

	for _, f := range []func(string) (any, error){openapi3.Parameters{nil}.JSONLookup, openapi3.SchemaRefs{nil}.JSONLookup} {
		v, err := f("0")
		require.NoError(t, err)
		require.Nil(t, v)
	}
}
