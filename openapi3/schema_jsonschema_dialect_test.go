package openapi3

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsOASDialect(t *testing.T) {
	t.Parallel()

	for url, want := range map[string]bool{
		"https://spec.openapis.org/oas/3.1/dialect/base":       true,
		"https://spec.openapis.org/oas/3.1/dialect/2024-11-10": true,
		"https://spec.openapis.org/oas/3.2/dialect/2025-09-17": true,

		"": false,
		"https://json-schema.org/draft/2020-12/schema":                        false,
		"https://json-schema.org/draft-07/schema":                             false,
		"https://spec.openapis.org/oas/3.1/schema/2022-10-07":                 false,
		"https://spec.openapis.org/oas/3.1/meta/base":                         false,
		"https://spec.openapis.org/oas/dialect/base":                          false,
		"http://spec.openapis.org/oas/3.1/dialect/base":                       false,
		"https://example.com/oas/3.1/dialect/base":                            false,
		"https://example.com/?https://spec.openapis.org/oas/3.1/dialect/base": false,
	} {
		t.Run(url, func(t *testing.T) {
			require.Equal(t, want, isOASDialect(url))
		})
	}
}

func TestOASDialectLoader(t *testing.T) {
	t.Parallel()

	t.Run("an OAS dialect is served as JSON Schema 2020-12", func(t *testing.T) {
		const url = "https://spec.openapis.org/oas/3.1/dialect/base"

		doc, err := oasDialectLoader{}.Load(url)
		require.NoError(t, err)
		require.Equal(t, map[string]any{"$schema": jsonSchema2020URL, "$id": url}, doc)
	})

	t.Run("any other URL is not served", func(t *testing.T) {
		for _, url := range []string{
			"https://example.com/oas/3.1/dialect/base",
			"https://spec.openapis.org/oas/3.1/schema/2022-10-07",
		} {
			doc, err := oasDialectLoader{}.Load(url)
			require.ErrorContains(t, err, "invalid file url")
			require.Nil(t, doc)
		}
	})
}
