package openapi3_test

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// Siblings of a 3.1 $ref that constrain nothing, here a property whose schema
// lives in another file and has no keyword known, are still applied: they
// hold schemas to validate and to internalize. They were left out of the
// value, so the document validated without its external schema, which
// InternalizeRefs then added as a component nothing referred to.
func TestSchemaRefSiblingsThatConstrainNothingAreKept(t *testing.T) {
	root := []byte(`
openapi: 3.1.0
info:
  title: t
  version: '1'
paths: {}
components:
  schemas:
    A:
      $ref: '#/components/schemas/B'
      properties:
        kind:
          $ref: './other.yml'
    B:
      type: object
`)
	for name, tc := range map[string]struct {
		other   string
		invalid string
	}{
		"valid": {
			other: `
description: d
`,
		},
		"invalid": {
			other: `
openapi: 3.1.0
x: 1
`,
			invalid: `invalid components: schema "A": invalid allOf element: extra sibling fields: [openapi x]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			loader := openapi3.NewLoader()
			loader.IsExternalRefsAllowed = true
			loader.ReadFromURIFunc = func(*openapi3.Loader, *url.URL) ([]byte, error) { return []byte(tc.other), nil }
			doc, err := loader.LoadFromDataWithPath(root, &url.URL{Path: "/spec/root.yml"})
			require.NoError(t, err)

			err = doc.Validate(t.Context())
			if tc.invalid != "" {
				require.EqualError(t, err, tc.invalid)
				return
			}
			require.NoError(t, err)

			doc.InternalizeRefs(t.Context(), nil)
			allOf := doc.Components.Schemas["A"].Value.AllOf
			require.Len(t, allOf, 1)
			require.Equal(t, "#/components/schemas/other", allOf[0].Value.Properties["kind"].Ref)
			require.Contains(t, doc.Components.Schemas, "other")
		})
	}
}
