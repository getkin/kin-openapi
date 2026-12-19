package openapi3_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestInternalizeRefs(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	regexpRef := regexp.MustCompile(`"\$ref":`)
	regexpRefInternal := regexp.MustCompile(`"\$ref":"#`)

	tests := []struct {
		filename string
	}{
		{"testdata/testref.openapi.yml"},
		{"testdata/recursiveRef/openapi.yml"},
		{"testdata/spec.yaml"},
		{"testdata/callbacks.yml"},
		{"testdata/issue831/testref.internalizepath.openapi.yml"},
		{"testdata/issue959/openapi.yml"},
		{"testdata/interalizationNameCollision/api.yml"},
		{"testdata/discriminator.yml"},
		{"testdata/discriminatorLocalMapping.yml"},
		{"testdata/issue1205/openapi.yml"},
		{"testdata/issue1205/mutual.yml"},
		{"testdata/issue1395/openapi.yaml"},
	}

	for _, test := range tests {
		t.Run(test.filename, func(t *testing.T) {
			// Load in the reference spec from the testdata
			sl := openapi3.NewLoader()
			sl.IsExternalRefsAllowed = true
			doc, err := sl.LoadFromFile(test.filename)
			require.NoError(t, err, "loading test file")
			err = doc.Validate(ctx)
			require.NoError(t, err, "validating spec")

			// Internalize the references
			doc.InternalizeRefs(ctx, nil)

			// Validate the internalized spec
			err = doc.Validate(ctx)
			require.NoError(t, err, "validating internalized spec")

			actual, err := doc.MarshalJSON()
			require.NoError(t, err, "marshaling internalized spec")

			// run a static check over the file, making sure each occurrence of a
			// reference is followed by a #
			numRefs := len(regexpRef.FindAll(actual, -1))
			numInternalRefs := len(regexpRefInternal.FindAll(actual, -1))
			require.Equal(t, numRefs, numInternalRefs, "checking all references are internal")

			// load from actual, but with the path set to the current directory
			doc2, err := sl.LoadFromData(actual)
			require.NoError(t, err, "reloading spec")
			err = doc2.Validate(ctx)
			require.NoError(t, err, "validating reloaded spec")

			// compare with expected
			expected, err := os.ReadFile(test.filename + ".internalized.yml")
			require.NoError(t, err)
			require.JSONEq(t, string(expected), string(actual))
		})
	}
}

func TestInternalizeRefsReusesRootSchema(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, fragment := range []bool{false, true} {
			for _, wrapper := range []string{"Box", "Wrapper"} {
				t.Run(fmt.Sprintf("%s/fragment=%t/%s", version, fragment, wrapper), func(t *testing.T) {
					t.Parallel()

					dir := t.TempDir()
					itemRef, wrapperRef := "./schemas/Item.yaml", "./schemas/Wrapper.yaml"
					files := map[string]string{
						"schemas/Item.yaml": "type: string\n",
						"schemas/Wrapper.yaml": `type: object
properties:
  item:
    $ref: ./Item.yaml
`,
					}
					if fragment {
						itemRef = "./common.yaml#/components/schemas/Item"
						wrapperRef = "./common.yaml#/components/schemas/Wrapper"
						files = map[string]string{
							"common.yaml": `components:
  schemas:
    Item:
      type: string
    Wrapper:
      type: object
      properties:
        item:
          $ref: '#/components/schemas/Item'
`,
						}
					}
					files["openapi.yaml"] = fmt.Sprintf(`openapi: %s
info:
  title: Root component references
  version: "1"
paths:
  /item:
    get:
      responses:
        "200":
          description: An item
          content:
            application/json:
              schema:
                $ref: %s
        "201":
          description: A wrapper
          content:
            application/json:
              schema:
                $ref: %s
components:
  schemas:
    Item:
      $ref: %s
    %s:
      $ref: %s
`, version, itemRef, wrapperRef, itemRef, wrapper, wrapperRef)
					for name, data := range files {
						filename := filepath.Join(dir, name)
						require.NoError(t, os.MkdirAll(filepath.Dir(filename), 0o700))
						require.NoError(t, os.WriteFile(filename, []byte(data), 0o600))
					}

					loader := openapi3.NewLoader()
					loader.IsExternalRefsAllowed = true
					doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
					require.NoError(t, err)
					require.NoError(t, doc.Validate(t.Context()))

					doc.InternalizeRefs(t.Context(), nil)

					require.Len(t, doc.Components.Schemas, 2)
					require.Empty(t, doc.Components.Schemas["Item"].Ref)
					require.Empty(t, doc.Components.Schemas[wrapper].Ref)
					require.Equal(t, "#/components/schemas/Item", doc.Components.Schemas[wrapper].Value.Properties["item"].Ref)
					responseSchema := doc.Paths.Value("/item").Get.Responses.Status(200).Value.Content.Get("application/json").Schema
					require.Equal(t, "#/components/schemas/Item", responseSchema.Ref)
					wrapperSchema := doc.Paths.Value("/item").Get.Responses.Status(201).Value.Content.Get("application/json").Schema
					require.Equal(t, "#/components/schemas/"+wrapper, wrapperSchema.Ref)
					require.NoError(t, doc.Validate(t.Context()))

					data, err := doc.MarshalJSON()
					require.NoError(t, err)
					internalLoader := openapi3.NewLoader()
					reloaded, err := internalLoader.LoadFromData(data)
					require.NoError(t, err)
					require.NoError(t, reloaded.Validate(t.Context()))

					doc.InternalizeRefs(t.Context(), nil)
					again, err := doc.MarshalJSON()
					require.NoError(t, err)
					require.JSONEq(t, string(data), string(again))
				})
			}
		}
	}
}

func TestInternalizeRefsParameterAndHeaderExamples(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root := `{"openapi": "3.0.3", "info": {"title": "t", "version": "1"},
"paths": {"/a": {"get": {
  "parameters": [{"name": "q", "in": "query", "schema": {"type": "string"}, "examples": {"e": {"$ref": "other.json#/components/examples/P"}}}],
  "responses": {"200": {"description": "d", "headers": {"h": {"schema": {"type": "string"}, "examples": {"e": {"$ref": "other.json#/components/examples/H"}}}}}}}}},
"components": {"headers": {"H": {"schema": {"type": "string"}, "examples": {"e": {"$ref": "other.json#/components/examples/C"}}}}}}`
	other := `{"components": {"examples": {"P": {"value": "p"}, "H": {"value": "h"}, "C": {"value": "c"}}}}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.json"), []byte(root), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other.json"), []byte(other), 0o644))

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.json"))
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)

	op := doc.Paths.Value("/a").Get
	require.Equal(t, "#/components/examples/other_P", op.Parameters[0].Value.Examples["e"].Ref)
	require.Equal(t, "#/components/examples/other_H", op.Responses.Value("200").Value.Headers["h"].Value.Examples["e"].Ref)
	require.Equal(t, "#/components/examples/other_C", doc.Components.Headers["H"].Value.Examples["e"].Ref)
	for _, name := range []string{"other_P", "other_H", "other_C"} {
		require.Contains(t, doc.Components.Examples, name)
	}

	data, err := doc.MarshalJSON()
	require.NoError(t, err)
	strict := openapi3.NewLoader()
	_, err = strict.LoadFromData(data)
	require.NoError(t, err)
}

func TestInternalizeRefsAbsolutePath(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	filename, err := filepath.Abs("testdata/recursiveRef/openapi.yml")
	require.NoError(t, err)

	sl := openapi3.NewLoader()
	sl.IsExternalRefsAllowed = true
	doc, err := sl.LoadFromFile(filename)
	require.NoError(t, err, "loading test file")

	done := make(chan struct{})
	go func() {
		defer close(done)
		doc.InternalizeRefs(ctx, nil)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("InternalizeRefs did not return for a document loaded from an absolute path")
	}

	err = doc.Validate(ctx)
	require.NoError(t, err, "validating internalized spec")

	actual, err := doc.MarshalJSON()
	require.NoError(t, err, "marshaling internalized spec")

	expected, err := os.ReadFile("testdata/recursiveRef/openapi.yml.internalized.yml")
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(actual))
}

// In OpenAPI 3.1 the fields next to a $ref are written out next to it, so the
// refs within them are internalized too, whether or not they constrain
// anything, and they keep naming schemas of the document holding the $ref.
func TestInternalizeRefsUnderRefSiblings(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ property, want string }{
		"sibling constraining nothing": {
			property: `{"$ref": "other.json#/Obj", "properties": {"q": {"$ref": "other.json#/Any"}}}`,
			want:     `{"$ref": "#/components/schemas/other_Obj", "properties": {"q": {"$ref": "#/components/schemas/other_Any"}}}`,
		},
		"sibling next to an annotation": {
			property: `{"$ref": "other.json#/Obj", "description": "d", "properties": {"q": {"$ref": "other.json#/Any"}}}`,
			want:     `{"$ref": "#/components/schemas/other_Obj", "description": "d", "properties": {"q": {"$ref": "#/components/schemas/other_Any"}}}`,
		},
		"sibling naming a schema of the root": {
			property: `{"$ref": "other.json#/Obj", "properties": {"q": {"$ref": "#/components/schemas/Str"}}}`,
			want:     `{"$ref": "#/components/schemas/other_Obj", "properties": {"q": {"$ref": "#/components/schemas/Str"}}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			root := `{"openapi": "3.1.0", "info": {"title": "t", "version": "1"}, "paths": {},
"components": {"schemas": {"Str": {"type": "string"}, "X": {"properties": {"p": ` + tc.property + `}}}}}`
			require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.json"), []byte(root), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{"Obj": {"type": "object"}, "Any": {}}`), 0o644))

			loader := openapi3.NewLoader()
			loader.IsExternalRefsAllowed = true
			doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.json"))
			require.NoError(t, err)
			doc.InternalizeRefs(t.Context(), nil)

			got, err := json.Marshal(doc.Components.Schemas["X"].Value.Properties["p"])
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(got))
			require.NotContains(t, doc.Components.Schemas, "openapi_Str")

			strict := openapi3.NewLoader()
			data, err := doc.MarshalJSON()
			require.NoError(t, err)
			_, err = strict.LoadFromData(data)
			require.NoError(t, err)
		})
	}
}

// A document named by no path, as urn:x:y is, is not the root document: its
// components do not take the names of the root's.
func TestInternalizeRefsPathlessDocument(t *testing.T) {
	root := []byte(`{"openapi":"3.0.0","info":{"title":"t","version":"1"},"paths":{},"components":{"schemas":{"Comp":{"oneOf":[{"$ref":"x:y#/components/schemas/Container"}]}}}}`)
	other := []byte(`{"components":{"schemas":{"Comp":{"type":"string"},"Container":{"type":"object","properties":{"c":{"$ref":"#/components/schemas/Comp"}}}}}}`)

	doc, err := newTwoDocLoader(root, other).LoadFromDataWithPath(root, fuzzRootURL)
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)

	require.Equal(t, "string", doc.Components.Schemas["y_Comp"].Value.Type.Slice()[0])
	require.Equal(t, "#/components/schemas/y_Comp", doc.Components.Schemas["y_Container"].Value.Properties["c"].Ref)
	require.Empty(t, doc.Components.Schemas["Comp"].Value.Type.Slice())
}

// The operations of an external callback live in the same document as the
// callback, so what they refer to is internalized too.
func TestInternalizeRefsExternalCallbackBody(t *testing.T) {
	root := []byte(`{"openapi":"3.0.0","info":{"title":"t","version":"1"},"paths":{"/a":{"post":{"responses":{"200":{"description":"d"}},"callbacks":{"e":{"$ref":"d.yml#/components/callbacks/CB"}}}}}}`)
	other := []byte(`{"components":{"schemas":{"S":{"type":"string"}},"callbacks":{"CB":{"{$request.query.u}":{"post":{"responses":{"200":{"description":"d","content":{"application/json":{"schema":{"$ref":"#/components/schemas/S"}}}}}}}}}}}`)

	doc, err := newTwoDocLoader(root, other).LoadFromDataWithPath(root, fuzzRootURL)
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)

	require.Contains(t, doc.Components.Schemas, "d_S")
	once, err := doc.MarshalJSON()
	require.NoError(t, err)
	loader := openapi3.NewLoader()
	_, err = loader.LoadFromData(once)
	require.NoError(t, err)
}

// A discriminator mapping in a pathless document is written against that
// document, so it is rewritten with the rest of it.
func TestInternalizeRefsPathlessDocumentDiscriminator(t *testing.T) {
	root := []byte(`{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{},"components":{"schemas":{"Comp":{"oneOf":[{"$ref":"x:y#/components/schemas/Container"}]}}}}`)
	other := []byte(`{"components":{"schemas":{"Dog":{"type":"object"},"Container":{"discriminator":{"propertyName":"k","mapping":{"d":"#/components/schemas/Dog"}},"oneOf":[{"$ref":"#/components/schemas/Dog"}]}}}}`)

	doc, err := newTwoDocLoader(root, other).LoadFromDataWithPath(root, fuzzRootURL)
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)

	require.Equal(t, "#/components/schemas/y_Dog", doc.Components.Schemas["y_Container"].Value.Discriminator.Mapping["d"].Ref)
}

func TestInternalizeRefsLoadFromDataRootComponent(t *testing.T) {
	t.Parallel()

	root := []byte(`
openapi: 3.0.3
info: {title: t, version: '1'}
paths:
  /items:
    get:
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema:
                $ref: common.yaml#/components/schemas/Item
components:
  schemas:
    ItemID:
      $ref: common.yaml#/components/schemas/ID
`)
	common := []byte(`
components:
  schemas:
    ID:
      type: string
    Item:
      type: object
      properties:
        id:
          $ref: '#/components/schemas/ID'
`)

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = func(_ *openapi3.Loader, location *url.URL) ([]byte, error) {
		if location.String() == "common.yaml" {
			return common, nil
		}
		return nil, fmt.Errorf("not found: %s", location)
	}

	doc, err := loader.LoadFromData(root)
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)
	require.NoError(t, doc.Validate(t.Context()))

	require.Contains(t, doc.Components.Schemas, "common_Item")
	require.Equal(t, "#/components/schemas/ItemID", doc.Components.Schemas["common_Item"].Value.Properties["id"].Ref)
	require.Equal(t, "string", doc.Components.Schemas["ItemID"].Value.Type.Slice()[0])

	data, err := doc.MarshalJSON()
	require.NoError(t, err)
	strict := openapi3.NewLoader()
	reloaded, err := strict.LoadFromData(data)
	require.NoError(t, err)
	require.NoError(t, reloaded.Validate(t.Context()))
}

func TestInternalizeRefsLocalAliasOfExternalSchema(t *testing.T) {
	t.Parallel()

	// Alias sorts before Order. Visiting Order through Alias must not
	// resolve the external document's ID against the root document.
	root := []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Alias: {$ref: '#/components/schemas/Order'}
    Order: {$ref: 'other.yaml#/components/schemas/Order'}
    ID: {type: integer}
`)
	other := []byte(`components:
  schemas:
    Order:
      type: object
      properties:
        id: {$ref: '#/components/schemas/ID'}
    ID: {type: string}
`)

	doc, err := newTwoDocLoader(root, other).LoadFromDataWithPath(root, fuzzRootURL)
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)
	data, err := doc.MarshalJSON()
	require.NoError(t, err)
	strict := openapi3.NewLoader()
	reloaded, err := strict.LoadFromData(data)
	require.NoError(t, err)
	for _, name := range []string{"Alias", "Order"} {
		id := reloaded.Components.Schemas[name].Value.Properties["id"]
		require.True(t, id.Value.Type.Is("string"), name)
	}
}

func TestInternalizeRefsSchemaNameCollision(t *testing.T) {
	t.Parallel()

	root := []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Alias: {$ref: '#/components/schemas/Order'}
    Order: {$ref: 'external.yaml#/components/schemas/Order'}
    external_ID: {type: boolean}
    external_ID_2: {type: integer}
    ns_external_ID_3: {type: boolean}
`)
	other := []byte(`components:
  schemas:
    Order:
      type: object
      properties:
        id: {$ref: '#/components/schemas/ID'}
        other: {$ref: '#/components/schemas/ID'}
    ID: {type: string}
`)

	for name, resolver := range map[string]openapi3.RefNameResolver{
		"default": nil,
		"prefix": func(doc *openapi3.T, ref openapi3.ComponentRef) string {
			return "ns_" + openapi3.DefaultRefNameResolver(doc, ref)
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc, err := newTwoDocLoader(root, other).LoadFromDataWithPath(root, fuzzRootURL)
			require.NoError(t, err)
			doc.InternalizeRefs(t.Context(), resolver)
			data, err := doc.MarshalJSON()
			require.NoError(t, err)
			strict := openapi3.NewLoader()
			reloaded, err := strict.LoadFromData(data)
			require.NoError(t, err)
			schemas := reloaded.Components.Schemas
			require.True(t, schemas["external_ID"].Value.Type.Is("boolean"))
			require.True(t, schemas["external_ID_2"].Value.Type.Is("integer"))
			for _, name := range []string{"Alias", "Order"} {
				props := schemas[name].Value.Properties
				require.True(t, props["id"].Value.Type.Is("string"), name)
				require.Equal(t, props["id"].Ref, props["other"].Ref)
			}
		})
	}
}

func TestInternalizeRefsAliasOfWholeFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "order.yaml"), []byte(`type: object
properties:
  id: {$ref: 'id.yaml'}
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "id.yaml"), []byte("type: string"), 0o644))
	root := []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Alias: {$ref: '#/components/schemas/Order'}
    Order: {$ref: 'order.yaml'}
`)
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	require.NoError(t, os.WriteFile(filepath.Join(dir, "root.yaml"), root, 0o644))
	doc, err := loader.LoadFromFile(filepath.Join(dir, "root.yaml"))
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)
	data, err := doc.MarshalJSON()
	require.NoError(t, err)
	strict := openapi3.NewLoader()
	_, err = strict.LoadFromData(data)
	require.NoError(t, err)
}

func TestInternalizeRefsWholeFileNameCollision(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for name, data := range map[string]string{
		"id.json": `{"type":"integer"}`,
		"id.yaml": "type: string",
		"root.yaml": `openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Item:
      type: object
      properties:
        a: {$ref: 'id.json'}
        b: {$ref: 'id.yaml'}
        c: {$ref: 'id.yaml'}
`,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600))
	}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile(filepath.Join(dir, "root.yaml"))
	require.NoError(t, err)
	doc.InternalizeRefs(t.Context(), nil)
	data, err := doc.MarshalJSON()
	require.NoError(t, err)
	strict := openapi3.NewLoader()
	reloaded, err := strict.LoadFromData(data)
	require.NoError(t, err)
	props := reloaded.Components.Schemas["Item"].Value.Properties
	require.True(t, props["a"].Value.Type.Is("integer"))
	require.True(t, props["b"].Value.Type.Is("string"))
	require.Equal(t, props["b"].Ref, props["c"].Ref)
}
