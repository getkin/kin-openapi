package openapi2conv_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
)

// HTTP authentication scheme names are case-insensitive (RFC 7235), so "Basic",
// as the IANA registry spells it, is the same scheme as "basic".
func TestFromV3BasicSchemeIgnoresCase(t *testing.T) {
	for _, scheme := range []string{"basic", "Basic", "BASIC"} {
		t.Run(scheme, func(t *testing.T) {
			doc3 := &openapi3.T{
				OpenAPI: "3.0.3",
				Info:    &openapi3.Info{Title: "API", Version: "1"},
				Paths:   openapi3.NewPaths(),
				Components: &openapi3.Components{
					SecuritySchemes: openapi3.SecuritySchemes{
						"auth": {Value: openapi3.NewSecurityScheme().WithType("http").WithScheme(scheme)},
					},
				},
			}
			require.NoError(t, doc3.Validate(t.Context()))

			doc2, err := openapi2conv.FromV3(doc3)
			require.NoError(t, err)

			auth := doc2.SecurityDefinitions["auth"]
			require.Equal(t, "basic", auth.Type)
			require.Empty(t, auth.In)
			require.Empty(t, auth.Name)
		})
	}
}
