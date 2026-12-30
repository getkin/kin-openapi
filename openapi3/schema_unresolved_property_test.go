package openapi3_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

// A property whose ref was never resolved, as a schema built or amended in code
// may hold, must be reported the way visiting that property already reports it,
// whichever options the value is visited with.
func TestVisitJSONUnresolvedPropertyRef(t *testing.T) {
	t.Parallel()

	schema := &openapi3.Schema{
		Type: &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{
			"owner": {Ref: "#/components/schemas/Owner"},
		},
	}
	value := map[string]any{"owner": map[string]any{"name": "x"}}

	for name, opts := range map[string][]openapi3.SchemaValidationOption{
		"no option":   nil,
		"as request":  {openapi3.VisitAsRequest()},
		"as response": {openapi3.VisitAsResponse()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var unresolved *openapi3.UnresolvedRefError
			require.ErrorAs(t, schema.VisitJSON(value, opts...), &unresolved)
			require.Equal(t, "#/components/schemas/Owner", unresolved.Ref)
		})
	}
}

func TestVisitJSONMissingUnresolvedRequiredProperty(t *testing.T) {
	t.Parallel()

	schema := &openapi3.Schema{
		Type:     &openapi3.Types{openapi3.TypeObject},
		Required: []string{"owner"},
		Properties: openapi3.Schemas{
			"owner": {Ref: "#/components/schemas/Owner"},
		},
	}

	require.ErrorContains(t, schema.VisitJSON(map[string]any{}), `property "owner" is missing`)
	require.ErrorContains(t, schema.VisitJSON(map[string]any{}, openapi3.VisitAsRequest()), "found unresolved ref")
	require.ErrorContains(t, schema.VisitJSON(map[string]any{}, openapi3.VisitAsResponse()), "found unresolved ref")
}

func TestVisitJSONNilPropertyRef(t *testing.T) {
	t.Parallel()

	schema := &openapi3.Schema{
		Type:       &openapi3.Types{openapi3.TypeObject},
		Properties: openapi3.Schemas{"owner": nil},
	}
	value := map[string]any{"owner": "x"}

	require.NoError(t, schema.VisitJSON(value))
	require.NoError(t, schema.VisitJSON(value, openapi3.VisitAsRequest()))
	require.NoError(t, schema.VisitJSON(value, openapi3.VisitAsResponse()))
}
