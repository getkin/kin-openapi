//go:build go1.27 && goexperiment.jsonv2

package openapi2_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi2"
)

func TestErrorsLocateValuesWithinMaps(t *testing.T) {
	t.Parallel()

	for _, extension := range []string{"", `"x-display":"catalog",`} {
		var doc openapi2.T
		err := json.Unmarshal([]byte(`{"paths":{`+extension+`"/a":{"get":{"responses":{"200":{"schema":{"items":[1]}}}}}}}`), &doc)
		require.ErrorContains(t, err, `.paths.~1a.get.responses.200.schema.items`)

		err = json.Unmarshal([]byte(`{"securityDefinitions":{"oauth":{"scopes":{`+extension+`"read":42}}}}`), &doc)
		require.ErrorContains(t, err, `.securityDefinitions.oauth.scopes.read`)
	}
}
