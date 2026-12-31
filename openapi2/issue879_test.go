package openapi2_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/internal/yamlconv"
	"github.com/getkin/kin-openapi/openapi2"
)

func TestPathsExtensions(t *testing.T) {
	t.Parallel()
	input := []byte(`swagger: "2.0"
info: {title: Orders, version: "1"}
paths:
  /x-orders: {}
  x-display: catalog
  x-config: {labels: [orders, shipping]}
  x-null: null
`)
	var doc openapi2.T
	require.NoError(t, openapi2.UnmarshalFromData(input, &doc))
	require.Len(t, doc.Paths, 1)
	require.NotNil(t, doc.Paths["/x-orders"])

	want := map[string]any{
		"x-display": "catalog",
		"x-config":  map[string]any{"labels": []any{"orders", "shipping"}},
		"x-null":    nil,
	}
	require.Equal(t, want, doc.PathsExtensions)
	require.Empty(t, doc.Extensions)

	for _, marshal := range []func(any) ([]byte, error){json.Marshal, yamlconv.Marshal} {
		data, err := marshal(doc)
		require.NoError(t, err)
		var back openapi2.T
		require.NoError(t, openapi2.UnmarshalFromData(data, &back))
		require.Equal(t, doc, back)
	}
}

func TestEmptyPaths(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input    string
		nilPaths bool
	}{
		{`{}`, true},
		{`{"paths":null}`, true},
		{`{"paths":{}}`, false},
	} {
		doc := openapi2.T{PathsExtensions: map[string]any{"x-previous": true}}
		require.NoError(t, json.Unmarshal([]byte(tc.input), &doc))
		require.Equal(t, tc.nilPaths, doc.Paths == nil)
		require.Nil(t, doc.PathsExtensions)
		out, err := json.Marshal(doc)
		require.NoError(t, err)
		require.JSONEq(t, `{"swagger":"","info":{"title":"","version":""}}`, string(out))
	}
}

func TestPathItemErrorsWithExtensions(t *testing.T) {
	t.Parallel()
	for _, input := range []string{
		`{"paths":{"x-display":"catalog","/orders":42}}`,
		`{"paths":{"x-display":"catalog","X-display":42}}`,
	} {
		var doc openapi2.T
		err := openapi2.UnmarshalFromData([]byte(input), &doc)
		require.ErrorContains(t, err, "PathItem")
	}
}

func TestScopesExtensions(t *testing.T) {
	t.Parallel()
	input := []byte(`swagger: "2.0"
info: {title: Orders, version: "1"}
securityDefinitions:
  oauth:
    type: oauth2
    flow: implicit
    authorizationUrl: https://example.com/authorize
    x-scheme: true
    scopes:
      read: Read orders
      X-write: Write orders
      empty: null
      x-display: catalog
      x-config: {labels: [orders, shipping]}
      x-null: null
`)
	var doc openapi2.T
	require.NoError(t, openapi2.UnmarshalFromData(input, &doc))
	scheme := doc.SecurityDefinitions["oauth"]
	require.Equal(t, map[string]string{"read": "Read orders", "X-write": "Write orders", "empty": ""}, scheme.Scopes)
	require.Equal(t, map[string]any{
		"x-display": "catalog",
		"x-config":  map[string]any{"labels": []any{"orders", "shipping"}},
		"x-null":    nil,
	}, scheme.ScopesExtensions)
	require.Equal(t, map[string]any{"x-scheme": true}, scheme.Extensions)
	require.Equal(t, "implicit", scheme.Flow)

	for _, marshal := range []func(any) ([]byte, error){json.Marshal, yamlconv.Marshal} {
		data, err := marshal(doc)
		require.NoError(t, err)
		var back openapi2.T
		require.NoError(t, openapi2.UnmarshalFromData(data, &back))
		require.Equal(t, doc, back)
	}
}

func TestEmptyScopes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input  string
		scopes map[string]string
	}{
		{`{}`, nil},
		{`{"scopes":null}`, nil},
		{`{"scopes":{}}`, map[string]string{}},
		{`{"scopes":{"read":"Read orders"}}`, map[string]string{"read": "Read orders"}},
	} {
		scheme := openapi2.SecurityScheme{
			Scopes:           map[string]string{"previous": ""},
			ScopesExtensions: map[string]any{"x-previous": true},
		}
		require.NoError(t, json.Unmarshal([]byte(tc.input), &scheme))
		require.Equal(t, tc.scopes, scheme.Scopes)
		require.Nil(t, scheme.ScopesExtensions)
	}
}

func TestScopeErrorsWithExtensions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ input, want string }{
		{`{"scopes":{"x-display":"catalog","read":42}}`, "read"},
		{`{"scopes":{"x-display":"catalog","X-display":42}}`, "X-display"},
		{`{"scopes":["x-display"]}`, "scopes"},
		{`{"type":42}`, "type"},
	} {
		var scheme openapi2.SecurityScheme
		err := json.Unmarshal([]byte(tc.input), &scheme)
		require.ErrorContains(t, err, tc.want)
		require.NotRegexp(t, "Fields", err)
	}
}
