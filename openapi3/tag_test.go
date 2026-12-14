package openapi3_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestOpenAPI32TagsRoundTrip(t *testing.T) {
	const input = `openapi: 3.2.0
info: {title: Tags, version: '1'}
tags:
  - name: partner
    summary: Partner API
    parent: public
    kind: audience
    x-owner: Platform
  - name: public
    kind: nav
`
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData([]byte(input))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))
	child := doc.Tags.Get("partner")
	require.Equal(t, "Partner API", child.Summary)
	require.Equal(t, "public", child.Parent)
	require.Equal(t, "audience", child.Kind)
	require.Equal(t, map[string]any{"x-owner": "Platform"}, child.Extensions)

	for name, marshal := range map[string]func(any) ([]byte, error){"JSON": json.Marshal, "YAML": yaml.Marshal} {
		t.Run(name, func(t *testing.T) {
			data, err := marshal(doc)
			require.NoError(t, err)
			loader := openapi3.NewLoader()
			got, err := loader.LoadFromData(data)
			require.NoError(t, err)
			require.NoError(t, got.Validate(context.Background()))
			require.Equal(t, child.Summary, got.Tags.Get("partner").Summary)
			require.Equal(t, child.Parent, got.Tags.Get("partner").Parent)
			require.Equal(t, child.Kind, got.Tags.Get("partner").Kind)
			require.Equal(t, child.Extensions, got.Tags.Get("partner").Extensions)
		})
	}
}

func TestOpenAPI32TagValidation(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		tags openapi3.Tags
		want string
	}{
		{"chain", openapi3.Tags{{Name: "child", Parent: "section"}, {Name: "section", Parent: "root"}, {Name: "root"}, {Name: "other", Parent: "section"}}, ""},
		{"missing", openapi3.Tags{{Name: "child", Parent: "unknown"}}, `parent tag "unknown" does not exist`},
		{"self", openapi3.Tags{{Name: "root", Parent: "root"}}, "circular tag parent reference"},
		{"cycle", openapi3.Tags{{Name: "child", Parent: "a"}, {Name: "a", Parent: "b"}, {Name: "b", Parent: "a"}}, "circular tag parent reference"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.tags.Validate(ctx, openapi3.IsOpenAPI32OrLater())
			if tt.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.want)
			}
		})
	}
	for field, tag := range map[string]*openapi3.Tag{
		"summary": {Name: "root", Summary: "Root"},
		"parent":  {Name: "root", Parent: "other"},
		"kind":    {Name: "root", Kind: "nav"},
	} {
		require.ErrorContains(t, tag.Validate(ctx, openapi3.IsOpenAPI31OrLater()), field)
	}
}
