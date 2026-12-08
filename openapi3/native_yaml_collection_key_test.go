package openapi3

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A mapping or sequence used as a mapping key is rejected next to a $ref as
// it is anywhere else. It decoded as the key "", which made the siblings of
// the $ref decode differently once written back.
func TestNativeYAMLCollectionKeyNextToRefIsRejected(t *testing.T) {
	for name, key := range map[string]string{
		"mapping":  "? dog: {}",
		"sequence": "? [dog]",
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte(`
openapi: 3.1.0
info:
  title: t
  version: '1'
paths: {}
components:
  schemas:
    Cat:
      type: object
    Pet:
      $ref: '#/components/schemas/Cat'
      discriminator:
        propertyName: petType
        mapping:
      ` + key + `
`)
			var doc T
			_, err := unmarshal(data, &doc, false, nil)
			require.ErrorContains(t, err, "into string")
		})
	}
}
