package openapi3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// Documents are UTF-8. One starting with a UTF-16 byte order mark was read
// as UTF-16 by the YAML parser, where bytes "( " are a U+2028 line break, so
// its origins counted lines the input bytes do not have.
func TestUTF16DocumentIsRejected(t *testing.T) {
	for name, data := range map[string]string{
		"little endian": "\xff\xfe\x28\x20\x30\x30\x3a\x00",
		"big endian":    "\xfe\xff\x20\x28\x30\x30\x00\x3a",
	} {
		t.Run(name, func(t *testing.T) {
			for _, includeOrigin := range []bool{false, true} {
				loader := openapi3.NewLoader()
				loader.IncludeOrigin = includeOrigin
				_, err := loader.LoadFromData([]byte(data))
				require.ErrorContains(t, err, "only UTF-8 documents are supported, not UTF-16")
			}
		})
	}
}
