package openapi3_test

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
)

func countingReadFromURI(counts map[string]int) openapi3.ReadFromURIFunc {
	return func(l *openapi3.Loader, u *url.URL) ([]byte, error) {
		counts[filepath.Base(u.Path)]++
		return openapi3.ReadFromFile(l, u)
	}
}

func writeLadder(t *testing.T, dir string, n int) {
	t.Helper()
	write := func(name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(body), 0o600))
	}
	for i := range n + 1 {
		for _, prefix := range []string{"A", "B"} {
			name := fmt.Sprint(prefix, i)
			body := "{type: object}"
			if i < n {
				body = fmt.Sprintf(
					"{type: object, properties: {a: {$ref: './A%d.yaml'}, b: {$ref: './B%d.yaml'}}}",
					i+1, i+1,
				)
			}
			write(name, body)
		}
	}
	write("openapi", "{openapi: '3.0.3', info: {title: t, version: '1'}, paths: {}, components: {schemas: {Root: {$ref: './A0.yaml'}}}}")
}

func TestWholeFileRefLadderReadsOncePerFile(t *testing.T) {
	t.Parallel()
	const n = 14 // 31 files written; B0 is unreferenced so 30 reachable files (2^15 = 32768 paths without caching)
	dir := t.TempDir()
	writeLadder(t, dir, n)

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	reads := 0
	loader.ReadFromURIFunc = func(l *openapi3.Loader, u *url.URL) ([]byte, error) {
		reads++
		return openapi3.ReadFromFile(l, u)
	}
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	require.Equal(t, 2*n+2, reads)
	a0 := doc.Components.Schemas["Root"].Value
	require.Same(t, a0.Properties["a"].Value.Properties["a"].Value, a0.Properties["b"].Value.Properties["a"].Value)

	doc.InternalizeRefs(t.Context(), nil)
	require.NoError(t, doc.Validate(t.Context()))
}

func TestWholeFileRefRelativePathsShareCachedValue(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "schemas"), 0o700))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o700))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "schemas", "shared.yaml"), []byte("type: string\nminLength: 2\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "wrapper.yaml"), []byte("type: object\nproperties:\n  s:\n    $ref: '../schemas/shared.yaml'\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Direct:
      $ref: './schemas/shared.yaml'
    Wrapped:
      $ref: './sub/wrapper.yaml'
`), 0o600))

	counts := map[string]int{}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = countingReadFromURI(counts)
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	require.Equal(t, 1, counts["shared.yaml"])
	require.Equal(t, 1, counts["wrapper.yaml"])
	direct := doc.Components.Schemas["Direct"]
	nested := doc.Components.Schemas["Wrapped"].Value.Properties["s"]
	require.Same(t, direct.Value, nested.Value)
	require.Equal(t, direct.RefPath().String(), nested.RefPath().String())

	doc.InternalizeRefs(t.Context(), nil)
	require.NoError(t, doc.Validate(t.Context()))
}

func TestWholeFileRefAliasChainAndSiblings(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "target.yaml"), []byte("type: string\ndescription: original\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "alias_b.yaml"), []byte("$ref: './target.yaml'\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "alias_a.yaml"), []byte("$ref: './alias_b.yaml'\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "local_alias.yaml"), []byte(`$ref: '#/components/schemas/Local'
components:
  schemas:
    Local:
      type: integer
      minimum: 1
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(`openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    One:
      $ref: './alias_a.yaml'
      description: override one
      minLength: 3
    Two:
      $ref: './alias_a.yaml'
      description: override two
    Three:
      $ref: './alias_b.yaml'
    LocalOne:
      $ref: './local_alias.yaml'
    LocalTwo:
      $ref: './local_alias.yaml'
`), 0o600))

	counts := map[string]int{}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = countingReadFromURI(counts)
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	require.Equal(t, 1, counts["target.yaml"])
	require.Equal(t, 1, counts["alias_b.yaml"])
	require.Equal(t, 1, counts["alias_a.yaml"])
	require.Equal(t, 1, counts["local_alias.yaml"])

	one := doc.Components.Schemas["One"].Value
	two := doc.Components.Schemas["Two"].Value
	three := doc.Components.Schemas["Three"].Value
	require.Equal(t, "override one", one.Description)
	require.Equal(t, "override two", two.Description)
	require.Equal(t, "original", three.Description)
	require.NotSame(t, one, three)
	require.NotSame(t, two, three)
	require.Error(t, one.VisitJSON("ab"))
	require.NoError(t, one.VisitJSON("abc"))
	require.NoError(t, three.VisitJSON("ab"))

	require.Same(t, doc.Components.Schemas["LocalOne"].Value, doc.Components.Schemas["LocalTwo"].Value)
	require.NoError(t, doc.Components.Schemas["LocalOne"].Value.VisitJSON(1))
	require.Error(t, doc.Components.Schemas["LocalOne"].Value.VisitJSON(0))
}

func TestWholeFileRefCyclesAndDiamondInCycle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o700))

	// Diamond inside a cycle across directories: A -> {B, C} -> D -> A,
	// plus Alpha referencing Cat.yaml before Cat itself in component order.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "A.yaml"), []byte(`type: object
properties:
  b: {$ref: './B.yaml'}
  c: {$ref: './C.yaml'}
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "B.yaml"), []byte("type: object\nproperties:\n  d: {$ref: './D.yaml'}\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "C.yaml"), []byte("type: object\nproperties:\n  d: {$ref: './D.yaml'}\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "D.yaml"), []byte("type: object\nproperties:\n  a: {$ref: './A.yaml'}\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "Cat.yaml"), []byte("type: object\nproperties:\n  self: {$ref: '../openapi.yaml#/components/schemas/Cat'}\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Alpha: {$ref: './sub/Cat.yaml'}
    Cat: {$ref: './sub/Cat.yaml'}
    Cycle: {$ref: './sub/A.yaml'}
`), 0o600))

	counts := map[string]int{}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = countingReadFromURI(counts)
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	for _, name := range []string{"A.yaml", "B.yaml", "C.yaml", "D.yaml", "Cat.yaml"} {
		require.Equal(t, 1, counts[name], "file %s should be read once", name)
	}

	a := doc.Components.Schemas["Cycle"].Value
	dFromB := a.Properties["b"].Value.Properties["d"].Value
	dFromC := a.Properties["c"].Value.Properties["d"].Value
	require.Same(t, dFromB, dFromC)
	require.Same(t, a, dFromB.Properties["a"].Value)

	alpha := doc.Components.Schemas["Alpha"].Value
	cat := doc.Components.Schemas["Cat"].Value
	require.Same(t, alpha, cat)
	require.Same(t, cat, cat.Properties["self"].Value)
}

func TestWholeFileRefAllComponentKinds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}

	write("schema.yaml", "type: string\n")
	write("header.yaml", "description: original header\nschema:\n  $ref: './schema.yaml'\n")
	write("param.yaml", "name: q\nin: query\ndescription: original param\nschema:\n  $ref: './schema.yaml'\n")
	write("body.yaml", "description: original body\ncontent:\n  application/json:\n    schema:\n      $ref: './schema.yaml'\n")
	write("resp.yaml", "description: original resp\nheaders:\n  X-H:\n    $ref: './header.yaml'\ncontent:\n  application/json:\n    schema:\n      $ref: './schema.yaml'\nlinks:\n  L:\n    $ref: './link.yaml'\n")
	write("sec.yaml", "type: apiKey\nname: X-Key\nin: header\ndescription: original sec\n")
	write("example.yaml", "summary: original sum\ndescription: original ex\nvalue: hello\n")
	write("link.yaml", "operationId: op1\ndescription: original link\n")
	write("pathitem.yaml", "summary: shared path\nget:\n  responses:\n    '200':\n      $ref: './resp.yaml'\n")
	write("callback.yaml", "'{$request.body#/url}':\n  $ref: './pathitem.yaml'\n")
	write("openapi.yaml", `openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /op:
    get:
      operationId: op1
      responses:
        '200':
          $ref: './resp.yaml'
  /one:
    $ref: './pathitem.yaml'
  /two:
    $ref: './pathitem.yaml'
    summary: overridden path
    post:
      responses:
        '200':
          $ref: './resp.yaml'
components:
  headers:
    H1: {$ref: './header.yaml'}
    H2: {$ref: './header.yaml', description: override header}
  parameters:
    P1: {$ref: './param.yaml'}
    P2: {$ref: './param.yaml', description: override param}
  requestBodies:
    B1: {$ref: './body.yaml'}
    B2: {$ref: './body.yaml', description: override body}
  responses:
    R1: {$ref: './resp.yaml'}
    R2: {$ref: './resp.yaml', description: override resp}
  securitySchemes:
    S1: {$ref: './sec.yaml'}
    S2: {$ref: './sec.yaml', description: override sec}
  examples:
    E1: {$ref: './example.yaml'}
    E2: {$ref: './example.yaml', summary: override sum, description: override ex}
  links:
    L1: {$ref: './link.yaml'}
    L2: {$ref: './link.yaml', description: override link}
  callbacks:
    C1: {$ref: './callback.yaml'}
    C2: {$ref: './callback.yaml'}
`)

	counts := map[string]int{}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = countingReadFromURI(counts)
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(t.Context()))

	for _, name := range []string{
		"schema.yaml", "header.yaml", "param.yaml", "body.yaml",
		"resp.yaml", "sec.yaml", "example.yaml", "link.yaml",
		"pathitem.yaml", "callback.yaml",
	} {
		require.Equal(t, 1, counts[name], "file %s should be read once", name)
	}

	require.Equal(t, "original header", doc.Components.Headers["H1"].Value.Description)
	require.Equal(t, "override header", doc.Components.Headers["H2"].Value.Description)
	require.Equal(t, "original param", doc.Components.Parameters["P1"].Value.Description)
	require.Equal(t, "override param", doc.Components.Parameters["P2"].Value.Description)
	require.Equal(t, "original body", doc.Components.RequestBodies["B1"].Value.Description)
	require.Equal(t, "override body", doc.Components.RequestBodies["B2"].Value.Description)
	require.Equal(t, "original resp", *doc.Components.Responses["R1"].Value.Description)
	require.Equal(t, "override resp", *doc.Components.Responses["R2"].Value.Description)
	require.Equal(t, "original sec", doc.Components.SecuritySchemes["S1"].Value.Description)
	require.Equal(t, "override sec", doc.Components.SecuritySchemes["S2"].Value.Description)
	require.Equal(t, "original ex", doc.Components.Examples["E1"].Value.Description)
	require.Equal(t, "override ex", doc.Components.Examples["E2"].Value.Description)
	require.Equal(t, "override sum", doc.Components.Examples["E2"].Value.Summary)
	require.Equal(t, "original link", doc.Components.Links["L1"].Value.Description)
	require.Equal(t, "override link", doc.Components.Links["L2"].Value.Description)
	require.Same(t, doc.Components.Callbacks["C1"].Value, doc.Components.Callbacks["C2"].Value)
	require.Equal(t, "shared path", doc.Paths.Value("/one").Summary)
	require.Equal(t, "overridden path", doc.Paths.Value("/two").Summary)
	require.Nil(t, doc.Paths.Value("/one").Post)
	require.NotNil(t, doc.Paths.Value("/two").Post)

	doc.InternalizeRefs(t.Context(), nil)
	require.NoError(t, doc.Validate(t.Context()))
}

func TestWholeFileRefSameFileDifferentKinds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.yaml"), []byte("description: shared\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    S: {$ref: './shared.yaml'}
  examples:
    E: {$ref: './shared.yaml'}
`), 0o600))

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)
	require.Equal(t, "shared", doc.Components.Schemas["S"].Value.Description)
	require.Equal(t, "shared", doc.Components.Examples["E"].Value.Description)
}

func TestWholeFileRefCacheClearedBetweenLoads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sharedPath := filepath.Join(dir, "shared.yaml")
	specPath := filepath.Join(dir, "openapi.yaml")

	require.NoError(t, os.WriteFile(sharedPath, []byte("type: string\ndescription: v1\n"), 0o600))
	spec := []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    A: {$ref: './shared.yaml'}
    B: {$ref: './shared.yaml'}
`)

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = openapi3.ReadFromFile

	doc1, err := loader.LoadFromDataWithPath(spec, &url.URL{Path: filepath.ToSlash(specPath)})
	require.NoError(t, err)
	require.Equal(t, "v1", doc1.Components.Schemas["A"].Value.Description)
	require.Same(t, doc1.Components.Schemas["A"].Value, doc1.Components.Schemas["B"].Value)

	// Reloading through a different root path on the same loader must see the updated file.
	require.NoError(t, os.WriteFile(sharedPath, []byte("type: string\ndescription: v2\n"), 0o600))
	specPath2 := filepath.Join(dir, "openapi2.yaml")
	doc2, err := loader.LoadFromDataWithPath(spec, &url.URL{Path: filepath.ToSlash(specPath2)})
	require.NoError(t, err)
	require.Equal(t, "v2", doc2.Components.Schemas["A"].Value.Description)
	require.Same(t, doc2.Components.Schemas["A"].Value, doc2.Components.Schemas["B"].Value)
	require.NotSame(t, doc1.Components.Schemas["A"].Value, doc2.Components.Schemas["A"].Value)
}

func TestWholeFileRefEmptyFileAndOrigins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "empty.yaml"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.yaml"), []byte("type: string\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    EmptyOne: {$ref: './empty.yaml'}
    EmptyTwo: {$ref: './empty.yaml'}
    First: {$ref: './shared.yaml'}
    Second: {$ref: './shared.yaml'}
`), 0o600))

	counts := map[string]int{}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.IncludeOrigin = true
	loader.ReadFromURIFunc = countingReadFromURI(counts)
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)

	require.Equal(t, 1, counts["empty.yaml"])
	require.Equal(t, 1, counts["shared.yaml"])
	require.Nil(t, doc.Components.Schemas["EmptyOne"].Value)
	require.Nil(t, doc.Components.Schemas["EmptyTwo"].Value)

	first := doc.Components.Schemas["First"]
	second := doc.Components.Schemas["Second"]
	require.Same(t, first.Value, second.Value)
	require.NotNil(t, first.Origin)
	require.NotNil(t, second.Origin)
	require.NotEqual(t, first.Origin.Key.Line, second.Origin.Key.Line)
	require.NotNil(t, first.Value.Origin)
	require.Equal(t, "shared.yaml", filepath.Base(first.Value.Origin.Key.File))
}

func TestWholeFileRefPureAliasCycleAndPathItemCycle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "alias_a.yaml"), []byte("$ref: './alias_b.yaml'\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "alias_b.yaml"), []byte("$ref: './alias_a.yaml'\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loop_path.yaml"), []byte(`summary: loop path
get:
  responses:
    '200':
      description: ok
  callbacks:
    again:
      '{$request.body#/cb}':
        $ref: './loop_path.yaml'
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "openapi.yaml"), []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths:
  /loop:
    $ref: './loop_path.yaml'
    description: local sibling
components:
  schemas:
    Loop:
      $ref: './alias_a.yaml'
`), 0o600))

	counts := map[string]int{}
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = countingReadFromURI(counts)
	doc, err := loader.LoadFromFile(filepath.Join(dir, "openapi.yaml"))
	require.NoError(t, err)
	require.Nil(t, doc.Components.Schemas["Loop"].Value)
	require.Equal(t, 1, counts["alias_a.yaml"])
	require.Equal(t, 1, counts["alias_b.yaml"])
	require.Equal(t, 1, counts["loop_path.yaml"])

	loopPath := doc.Paths.Value("/loop")
	require.Equal(t, "loop path", loopPath.Summary)
	require.Equal(t, "local sibling", loopPath.Description)
	nested := loopPath.Get.Callbacks["again"].Value.Value("{$request.body#/cb}")
	require.NotNil(t, nested)
	require.Equal(t, "loop path", nested.Summary)
	require.Empty(t, nested.Description)
}

func TestWholeFileRefDisallowedExternalRefsNotBypassed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.yaml"), []byte("type: string\n"), 0o600))
	spec := []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    A: {$ref: './shared.yaml'}
`)
	specPath := filepath.Join(dir, "openapi.yaml")
	require.NoError(t, os.WriteFile(specPath, spec, 0o600))

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	_, err := loader.LoadFromFile(specPath)
	require.NoError(t, err)

	loader.IsExternalRefsAllowed = false
	_, err = loader.LoadFromDataWithPath(spec, &url.URL{Path: filepath.ToSlash(filepath.Join(dir, "openapi2.yaml"))})
	var disallowed *openapi3.DisallowedExternalRefError
	require.ErrorAs(t, err, &disallowed)
}

func TestWholeFileRefCatchAllReaderRelativePathTerminates(t *testing.T) {
	t.Parallel()
	root := []byte(`openapi: 3.0.3
info: {title: t, version: '1'}
paths:
  /p:
    $ref: './paths/item.yaml'
components:
  schemas:
    S:
      $ref: './schemas/a.yaml'
`)
	otherSchema := []byte("type: object\nproperties:\n  next:\n    $ref: 'nested/b.yaml'\n")
	otherPath := []byte("get:\n  responses:\n    '200':\n      description: ok\n  callbacks:\n    cb:\n      '/again':\n        $ref: 'sub/item.yaml'\n")

	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	loader.ReadFromURIFunc = func(_ *openapi3.Loader, u *url.URL) ([]byte, error) {
		switch filepath.Base(u.Path) {
		case "root.yaml":
			return root, nil
		case "item.yaml":
			return otherPath, nil
		default:
			return otherSchema, nil
		}
	}

	doc, err := loader.LoadFromDataWithPath(root, &url.URL{Path: "/spec/root.yaml"})
	require.NoError(t, err)
	require.NotNil(t, doc.Components.Schemas["S"].Value)
	require.NotNil(t, doc.Paths.Value("/p").Get)
}
