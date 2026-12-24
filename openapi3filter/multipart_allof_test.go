package openapi3filter_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
)

func TestMultipartBodyDecoderAllOf(t *testing.T) {
	t.Parallel()

	// Refers back to itself through its allOf, which must not be followed forever.
	circular := openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema())
	circular.AllOf = openapi3.SchemaRefs{circular.NewRef()}

	for _, tc := range []struct {
		name    string
		schema  string
		value   *openapi3.Schema
		parts   [][]string // name, value and, optionally, content type
		want    map[string]any
		wantErr string
	}{
		{
			name:   "array property",
			schema: `{"type": "object", "allOf": [{"properties": {"tags": {"type": "array", "items": {"type": "string"}}}}]}`,
			parts:  [][]string{{"tags", "a"}, {"tags", "b"}},
			want:   map[string]any{"tags": []any{"a", "b"}},
		},
		{
			name:   "array property with a single part",
			schema: `{"type": "object", "allOf": [{"properties": {"ids": {"type": "array", "items": {"type": "integer"}}}}]}`,
			parts:  [][]string{{"ids", "1"}},
			want:   map[string]any{"ids": []any{int64(1)}},
		},
		{
			name:    "array property with an invalid item",
			schema:  `{"type": "object", "allOf": [{"properties": {"ids": {"type": "array", "items": {"type": "integer"}}}}]}`,
			parts:   [][]string{{"ids", "1"}, {"ids", "x"}},
			wantErr: "path ids: value x: an invalid integer: invalid syntax",
		},
		{
			name:   "properties next to allOf",
			schema: `{"type": "object", "properties": {"name": {"type": "string"}}, "allOf": [{"properties": {"n": {"type": "integer"}}}]}`,
			parts:  [][]string{{"name", "x"}, {"n", "1"}},
			want:   map[string]any{"name": "x", "n": int64(1)},
		},
		{
			name:   "allOf in allOf",
			schema: `{"type": "object", "allOf": [{"allOf": [{"properties": {"n": {"type": "integer"}}}]}]}`,
			parts:  [][]string{{"n", "1"}},
			want:   map[string]any{"n": int64(1)},
		},
		{
			name:   "property described again in a nested allOf",
			schema: `{"type": "object", "allOf": [{"properties": {"n": {"type": "integer"}}, "allOf": [{"properties": {"n": {"description": "d"}}}]}]}`,
			parts:  [][]string{{"n", "1"}},
			want:   map[string]any{"n": int64(1)},
		},
		{
			name:   "array property described before its type",
			schema: `{"type": "object", "allOf": [{"properties": {"tags": {"description": "d"}}}, {"properties": {"tags": {"type": "array", "items": {"type": "string"}}}}]}`,
			parts:  [][]string{{"tags", "a"}, {"tags", "b"}},
			want:   map[string]any{"tags": []any{"a", "b"}},
		},
		{
			name:   "array of files described before its type",
			schema: `{"type": "object", "allOf": [{"properties": {"files": {"description": "d"}}}, {"properties": {"files": {"type": "array", "items": {"type": "string"}}}}]}`,
			parts:  [][]string{{"files", "a", "application/octet-stream"}, {"files", "b", "application/octet-stream"}},
			want:   map[string]any{"files": []any{"a", "b"}},
		},
		{
			name:   "file with contentMediaType described again",
			schema: `{"type": "object", "allOf": [{"properties": {"file": {"contentMediaType": "image/png"}}}, {"properties": {"file": {"type": "string"}}}]}`,
			parts:  [][]string{{"file", "a", "image/png"}},
			want:   map[string]any{"file": "a"},
		},
		{
			name:    "undefined part",
			schema:  `{"type": "object", "properties": {"name": {"type": "string"}}, "allOf": [{"properties": {"n": {"type": "integer"}}}]}`,
			parts:   [][]string{{"other", "x"}},
			wantErr: "part other: undefined",
		},
		{
			name:   "undefined part with additionalProperties",
			schema: `{"type": "object", "additionalProperties": true, "allOf": [{"properties": {"n": {"type": "integer"}}}]}`,
			parts:  [][]string{{"other", "x"}, {"n", "1"}},
			want:   map[string]any{"n": int64(1)},
		},
		{
			name:  "circular allOf",
			value: circular,
			parts: [][]string{{"name", "x"}},
			want:  map[string]any{"name": "x"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			schema := tc.value
			if schema == nil {
				schema = &openapi3.Schema{}
				require.NoError(t, json.Unmarshal([]byte(tc.schema), schema))
			}

			var body bytes.Buffer
			w := multipart.NewWriter(&body)
			for _, part := range tc.parts {
				h := textproto.MIMEHeader{"Content-Disposition": {`form-data; name="` + part[0] + `"`}}
				if len(part) > 2 {
					h.Set("Content-Type", part[2])
				}
				pw, err := w.CreatePart(h)
				require.NoError(t, err)
				_, err = pw.Write([]byte(part[1]))
				require.NoError(t, err)
			}
			require.NoError(t, w.Close())
			header := http.Header{"Content-Type": {w.FormDataContentType()}}

			got, err := openapi3filter.MultipartBodyDecoder(&body, header, schema.NewRef(), nil)
			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
