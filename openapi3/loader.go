package openapi3

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

func failedToResolveRefFragmentPart(value, what string) error {
	return fmt.Errorf("failed to resolve %q in fragment in URI: %q", what, value)
}

// Loader helps deserialize an OpenAPIv3 document.
// A Loader is unsafe for concurrent use. When request handlers load documents
// concurrently, call [NewLoader] in each handler.
type Loader struct {
	// IsExternalRefsAllowed enables visiting other files. Enforced only when
	// ReadFromURIFunc is nil; a custom ReadFromURIFunc bypasses this flag and
	// owns the access policy itself — see ReadFromURIFunc.
	IsExternalRefsAllowed bool

	// IncludeOrigin enables recording the file/line/column of each OpenAPI element.
	IncludeOrigin bool

	// ReadFromURIFunc overrides how the loader reads a referenced file or URL.
	//
	// SECURITY: when a custom ReadFromURIFunc is set, IsExternalRefsAllowed is
	// NOT enforced — this function alone decides which locations may be read. A
	// func that reads whatever URI it is handed (e.g. by delegating to
	// DefaultReadFromURI) resolves external $refs even when IsExternalRefsAllowed
	// is false, which on untrusted documents enables local file reads
	// (`$ref: "/etc/passwd"`) and SSRF (`$ref: "http://169.254.169.254/..."`).
	// A custom func must apply its own scheme/host allowlist, or re-check
	// IsExternalRefsAllowed, before reading.
	ReadFromURIFunc ReadFromURIFunc

	// JoinFunc allows overriding how relative $ref paths are resolved against
	// a base path. When set, it is called instead of the default join logic
	// that uses path.Dir and path.Join. This is useful when loading specs from
	// non-filesystem sources (e.g. git objects, remote archives) where the base
	// path follows a different convention than filesystem paths.
	JoinFunc func(basePath *url.URL, relativePath *url.URL) *url.URL

	Context context.Context

	rootDir      string
	rootLocation string

	// uriCache holds what URIMapCachePerLoader has read for this loader.
	uriCache map[string][]byte

	visitedPathItemRefs map[string]struct{}

	visitedDocuments map[string]*T

	// singleElementCache reuses the decoded and resolved target of a whole-file
	// $ref (one without a '#' fragment) within a top-level resolution, mirroring
	// how visitedDocuments reuses files behind fragment $refs.
	singleElementCache map[singleElementKey]cachedSingleElement

	// originTrees retains a loaded document's parsed node tree, keyed by the
	// document itself so insert and lookup cannot disagree. Populated only for
	// the documents rememberOriginTree keeps, which is the condition described
	// there. resolveComponent uses it to re-attach origins to components that
	// lose them in the generic-map path, without re-reading or re-parsing the
	// file.
	originTrees map[*T]*originTree

	visitedRefs map[string]struct{}
	visitedPath []string
	backtrack   map[string][]func(value any)

	// rootDoc is the document whose refs are being resolved, as opposed to
	// the documents it refers to, and resolvingDepth how deep in these the
	// loader currently is.
	rootDoc        *T
	resolvingDepth int
}

// NewLoader returns an empty Loader
func NewLoader() *Loader {
	return &Loader{
		Context: context.Background(),
	}
}

type singleElementKey struct {
	kind string
	doc  *T
	uri  string
}

type cachedSingleElement struct {
	value   any
	refPath *url.URL
}

func (loader *Loader) resetVisitedPathItemRefs() {
	loader.visitedPathItemRefs = make(map[string]struct{})
	loader.visitedRefs = make(map[string]struct{})
	loader.visitedPath = nil
	loader.backtrack = make(map[string][]func(value any))
	loader.singleElementCache = make(map[singleElementKey]cachedSingleElement)
}

// LoadFromURI loads a spec from a remote URL
func (loader *Loader) LoadFromURI(location *url.URL) (*T, error) {
	loader.resetVisitedPathItemRefs()
	return loader.loadFromURIInternal(location)
}

// LoadFromFile loads a spec from a local file path
func (loader *Loader) LoadFromFile(location string) (*T, error) {
	loader.rootDir = path.Dir(location)
	return loader.LoadFromURI(&url.URL{Path: filepath.ToSlash(location)})
}

func (loader *Loader) loadFromURIInternal(location *url.URL) (*T, error) {
	data, err := loader.readURL(location)
	if err != nil {
		return nil, err
	}
	return loader.loadFromDataWithPathInternal(data, location)
}

// DisallowedExternalRefError is returned for a $ref to another document
// encountered while Loader.IsExternalRefsAllowed is false. A caller that tells
// a refused $ref apart from a document that failed to load for another reason,
// to report the setting as the remedy or to map it to its own error, matches
// this type with errors.As rather than the message text.
type DisallowedExternalRefError struct {
	// Ref is the $ref value as it appears in the document, e.g.
	// "other.yaml#/components/schemas/Thing".
	Ref string
}

func (e *DisallowedExternalRefError) Error() string {
	return fmt.Sprintf("encountered disallowed external reference: %q", e.Ref)
}

func (loader *Loader) allowsExternalRefs(ref string) error {
	if !loader.IsExternalRefsAllowed {
		return &DisallowedExternalRefError{Ref: ref}
	}
	return nil
}

func (loader *Loader) resolveSingleElementURI(ref string, rootPath *url.URL) (*url.URL, error) {
	// IsExternalRefsAllowed is enforced here only when no custom ReadFromURIFunc
	// is installed; otherwise the custom func owns the access policy (see the
	// SECURITY note on the ReadFromURIFunc field).
	if loader.ReadFromURIFunc == nil {
		if err := loader.allowsExternalRefs(ref); err != nil {
			return nil, err
		}
	}

	resolvedPath, err := loader.resolvePathWithRef(ref, rootPath)
	if err != nil {
		return nil, err
	}
	if frag := resolvedPath.Fragment; frag != "" {
		return nil, fmt.Errorf("unexpected ref fragment %q", frag)
	}

	return resolvedPath, nil
}

func (loader *Loader) unmarshalSingleElementFromURI(resolvedPath *url.URL, element any) ([]byte, error) {
	data, err := loader.readURL(resolvedPath)
	if err != nil {
		return nil, err
	}
	if _, err := unmarshal(data, element, loader.IncludeOrigin, resolvedPath); err != nil {
		return nil, err
	}

	return data, nil
}

func (loader *Loader) lookupSingleElement(key singleElementKey) (cachedSingleElement, bool) {
	cached, ok := loader.singleElementCache[key]
	return cached, ok
}

func (loader *Loader) storeSingleElement(key singleElementKey, value any, refPath *url.URL) {
	if loader.singleElementCache == nil {
		loader.singleElementCache = make(map[singleElementKey]cachedSingleElement)
	}
	loader.singleElementCache[key] = cachedSingleElement{
		value:   value,
		refPath: copyURI(refPath),
	}
}

func singleElementURI(u *url.URL) string {
	if is_file(u) {
		cleaned := *u
		cleaned.Path = path.Clean(cleaned.Path)
		return cleaned.String()
	}
	return u.String()
}

func (loader *Loader) shouldVisitSingleRef(kind, ref, uri string, fn func(value any)) bool {
	if !loader.shouldVisitRef(kind, uri, fn) {
		return false
	}
	if ref != uri && !loader.shouldVisitRef(kind, ref, fn) {
		return false
	}
	return true
}

func (loader *Loader) visitSingleRef(kind, ref, uri string) {
	loader.visitRef(kind, ref)
	if uri != ref {
		loader.visitRef(kind, uri)
	}
}

func (loader *Loader) unvisitSingleRef(kind, ref, uri string, value any) {
	if uri != ref {
		loader.unvisitRef(kind, uri, value)
	}
	loader.unvisitRef(kind, ref, value)
}

func resolveCachedSingleElement[V any](
	loader *Loader,
	kind string,
	doc *T,
	ref string,
	documentPath *url.URL,
	errMUST error,
	setTarget func(value *V, refPath *url.URL),
	applyMeta func(value *V),
	loadAndResolve func(resolvedPath *url.URL) (*V, *url.URL, *T, error),
) (done bool, resolvedDoc *T, nextPath *url.URL, unvisit func(), err error) {
	resolvedPath, err := loader.resolveSingleElementURI(ref, documentPath)
	if err != nil {
		return true, doc, documentPath, nil, err
	}
	uri := singleElementURI(resolvedPath)
	key := singleElementKey{kind: kind, doc: doc, uri: uri}
	if cached, ok := loader.lookupSingleElement(key); ok {
		if cached.value != nil {
			value := cached.value.(*V)
			setTarget(value, cached.refPath)
			if applyMeta != nil {
				applyMeta(value)
			}
		}
		return true, doc, documentPath, nil, nil
	}
	if !loader.shouldVisitSingleRef(kind, ref, uri, func(value any) {
		v := value.(*V)
		refPath := resolvedPath
		if cached, ok := loader.lookupSingleElement(key); ok && cached.refPath != nil {
			refPath = cached.refPath
		}
		setTarget(v, refPath)
		if applyMeta != nil {
			applyMeta(v)
		}
	}) {
		return true, doc, documentPath, nil, nil
	}
	loader.visitSingleRef(kind, ref, uri)
	value, targetPath, targetDoc, err := loadAndResolve(resolvedPath)
	if err != nil {
		if err == errMUST {
			loader.storeSingleElement(key, nil, nil)
			loader.unvisitSingleRef(kind, ref, uri, nil)
			return true, doc, documentPath, nil, nil
		}
		loader.unvisitSingleRef(kind, ref, uri, nil)
		return true, doc, documentPath, nil, err
	}
	if value == nil {
		loader.unvisitSingleRef(kind, ref, uri, nil)
		return true, doc, documentPath, nil, nil
	}
	targetPath = cmp.Or(targetPath, resolvedPath)
	setTarget(value, targetPath)
	loader.storeSingleElement(key, value, targetPath)
	unvisit = func() {
		loader.unvisitSingleRef(kind, ref, uri, value)
	}
	if applyMeta != nil {
		applyMeta(value)
	}
	nextPath = copyURI(targetPath)
	nextPath.Fragment = ""
	return false, cmp.Or(targetDoc, doc), nextPath, unvisit, nil
}

// rememberOriginTree retains doc's parsed node tree for
// attachOriginToResolved. tree is nil when origins are off or the data took
// the json path.
//
// The tree is kept only for a document a $ref can reach into untyped, which is
// what attachOriginToResolved exists to re-origin. In practice that means a
// file of shared fragments, whose top level is the fragment name itself rather
// than the fields of an OpenAPI Object:
//
//	User:            # a $ref to "./schemas.yaml#/User" lands here, untyped
//	  type: object
//
// Anything OpenAPI defines a field for resolves through typed structures and
// keeps its origins on the way, so its tree could never be read. That includes
// a referenced document that is itself an OpenAPI Object: a $ref to
// "#/components/schemas/User" needs no tree. (A top-level x- extension is
// undefined by the same rule, so a document carrying one keeps its tree too,
// whether or not anything ever points at it.)
//
// Worth the condition: the node tree is most of what a loaded document
// costs, so keeping one per document would dominate the loader's memory.
func (loader *Loader) rememberOriginTree(doc *T, tree *originTree) {
	if tree == nil || len(doc.Extensions) == 0 {
		return
	}
	if loader.originTrees == nil {
		loader.originTrees = make(map[*T]*originTree)
	}
	loader.originTrees[doc] = tree
}

func (loader *Loader) readURL(location *url.URL) ([]byte, error) {
	if f := loader.ReadFromURIFunc; f != nil {
		return f(loader, location)
	}
	return DefaultReadFromURI(loader, location)
}

// LoadFromStdin loads a spec from stdin
func (loader *Loader) LoadFromStdin() (*T, error) {
	return loader.LoadFromIoReader(os.Stdin)
}

// LoadFromIoReader loads a spec from an io.Reader
func (loader *Loader) LoadFromIoReader(reader io.Reader) (*T, error) {
	if reader == nil {
		return nil, fmt.Errorf("invalid reader: %v", reader)
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	return loader.LoadFromData(data)
}

// LoadFromData loads a spec from a byte array
func (loader *Loader) LoadFromData(data []byte) (*T, error) {
	loader.resetVisitedPathItemRefs()
	doc := &T{}
	tree, err := unmarshal(data, doc, loader.IncludeOrigin, nil)
	if err != nil {
		return nil, err
	}
	loader.rememberOriginTree(doc, tree)
	if err := loader.ResolveRefsIn(doc, nil); err != nil {
		return nil, err
	}
	return doc, nil
}

// documentIdentity names the document a location is in, which is the location
// without its fragment: a document may have no path at all, as urn:x:y has not.
func documentIdentity(location *url.URL) string {
	u := *location
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}

// LoadFromDataWithPath takes the OpenAPI document data in bytes and a path where the resolver can find referred
// elements and returns a *T with all resolved data or an error if unable to load data or resolve refs.
func (loader *Loader) LoadFromDataWithPath(data []byte, location *url.URL) (*T, error) {
	loader.resetVisitedPathItemRefs()
	return loader.loadFromDataWithPathInternal(data, location)
}

func (loader *Loader) loadFromDataWithPathInternal(data []byte, location *url.URL) (*T, error) {
	if loader.visitedDocuments == nil {
		loader.visitedDocuments = make(map[string]*T)
		loader.rootLocation = documentIdentity(location)
	}
	uri := location.String()
	if doc, ok := loader.visitedDocuments[uri]; ok {
		return doc, nil
	}

	doc := &T{}
	loader.visitedDocuments[uri] = doc

	tree, err := unmarshal(data, doc, loader.IncludeOrigin, location)
	if err != nil {
		return nil, err
	}
	loader.rememberOriginTree(doc, tree)

	doc.url = copyURI(location)

	if err := loader.ResolveRefsIn(doc, location); err != nil {
		return nil, err
	}

	return doc, nil
}

// ResolveRefsIn populates the Value fields of references in a document, for
// example after json.Unmarshal. Pass the document's location as the base URL
// for relative references, or nil when all references are internal.
// To load and resolve a document from bytes in one step, use [Loader.LoadFromData].
func (loader *Loader) ResolveRefsIn(doc *T, location *url.URL) (err error) {
	if loader.Context == nil {
		loader.Context = context.Background()
	}

	if loader.resolvingDepth == 0 {
		loader.rootDoc = doc
		loader.singleElementCache = make(map[singleElementKey]cachedSingleElement)
		defer func() { loader.singleElementCache = nil }()
	}
	loader.resolvingDepth++
	defer func() { loader.resolvingDepth-- }()

	if loader.visitedPathItemRefs == nil {
		loader.resetVisitedPathItemRefs()
	}

	if components := doc.Components; components != nil {
		for _, name := range componentNames(components.Headers) {
			component := components.Headers[name]
			if err = loader.resolveHeaderRef(doc, component, location); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.Parameters) {
			component := components.Parameters[name]
			if err = loader.resolveParameterRef(doc, component, location); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.RequestBodies) {
			component := components.RequestBodies[name]
			if err = loader.resolveRequestBodyRef(doc, component, location); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.Responses) {
			component := components.Responses[name]
			if err = loader.resolveResponseRef(doc, component, location); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.Schemas) {
			component := components.Schemas[name]
			if err = loader.resolveSchemaRef(doc, component, location, []string{}, nil); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.SecuritySchemes) {
			component := components.SecuritySchemes[name]
			if err = loader.resolveSecuritySchemeRef(doc, component, location); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.Examples) {
			component := components.Examples[name]
			if err = loader.resolveExampleRef(doc, component, location); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.Links) {
			component := components.Links[name]
			if err = loader.resolveLinkRef(doc, component, location); err != nil {
				return
			}
		}
		for _, name := range componentNames(components.Callbacks) {
			component := components.Callbacks[name]
			if err = loader.resolveCallbackRef(doc, component, location); err != nil {
				return
			}
		}
	}

	// Visit all operations
	pathItems := doc.Paths.Map()
	for _, name := range componentNames(pathItems) {
		pathItem := pathItems[name]
		if pathItem == nil {
			continue
		}
		if err = loader.resolvePathItemRef(doc, pathItem, location); err != nil {
			return
		}
	}

	for _, name := range componentNames(doc.Webhooks) {
		if pathItem := doc.Webhooks[name]; pathItem != nil {
			if err = loader.resolvePathItemRef(doc, pathItem, location); err != nil {
				return
			}
		}
	}

	return
}

func defaultJoin(basePath *url.URL, relativePath *url.URL) *url.URL {
	if basePath == nil {
		return relativePath
	}
	newPath := *basePath
	newPath.Path = path.Join(path.Dir(newPath.Path), relativePath.Path)
	return &newPath
}

func (loader *Loader) resolvePath(basePath *url.URL, componentPath *url.URL) *url.URL {
	if is_file(componentPath) {
		// support absolute paths
		if filepath.IsAbs(componentPath.Path) {
			return componentPath
		}
		if loader.JoinFunc != nil {
			return loader.JoinFunc(basePath, componentPath)
		}
		return defaultJoin(basePath, componentPath)
	}
	return componentPath
}

func (loader *Loader) resolvePathWithRef(ref string, rootPath *url.URL) (*url.URL, error) {
	parsedURL, err := url.Parse(ref)
	if err != nil {
		return nil, fmt.Errorf("cannot parse reference: %q: %w", ref, err)
	}

	resolvedPath := loader.resolvePath(rootPath, parsedURL)
	resolvedPath.Fragment = parsedURL.Fragment
	return resolvedPath, nil
}

func (loader *Loader) resolveRefPath(ref string, path *url.URL) (*url.URL, error) {
	if ref != "" && ref[0] == '#' {
		path = copyURI(path)
		// Resolving internal refs of a doc loaded from memory
		// has no path, so just set the Fragment.
		if path == nil {
			path = new(url.URL)
		}

		path.Fragment = ref
		return path, nil
	}

	// IsExternalRefsAllowed is enforced here only when no custom ReadFromURIFunc
	// is installed; otherwise the custom func owns the access policy (see the
	// SECURITY note on the ReadFromURIFunc field).
	if loader.ReadFromURIFunc == nil {
		if err := loader.allowsExternalRefs(ref); err != nil {
			return nil, err
		}
	}

	resolvedPath, err := loader.resolvePathWithRef(ref, path)
	if err != nil {
		return nil, err
	}

	return resolvedPath, nil
}

func isSingleRefElement(ref string) bool {
	return !strings.Contains(ref, "#")
}

// visitedRefKey identifies a $ref being resolved as an object of the given
// kind. The same $ref can be written where different kinds of objects are
// expected, as in a path item and in one of its responses: resolving one must
// not hand its value over to the other.
func visitedRefKey(kind, ref string) string { return kind + " " + ref }

func (loader *Loader) visitRef(kind, ref string) {
	if loader.visitedRefs == nil {
		loader.visitedRefs = make(map[string]struct{})
		loader.backtrack = make(map[string][]func(value any))
	}
	key := visitedRefKey(kind, ref)
	loader.visitedPath = append(loader.visitedPath, key)
	loader.visitedRefs[key] = struct{}{}
}

func (loader *Loader) unvisitRef(kind, ref string, value any) {
	key := visitedRefKey(kind, ref)
	// value is a typed pointer, nil when the cycle resolved to nothing.
	if v := reflect.ValueOf(value); v.IsValid() && !(v.Kind() == reflect.Pointer && v.IsNil()) {
		for _, fn := range loader.backtrack[key] {
			fn(value)
		}
	}
	delete(loader.visitedRefs, key)
	delete(loader.backtrack, key)
	loader.visitedPath = loader.visitedPath[:len(loader.visitedPath)-1]
}

func (loader *Loader) shouldVisitRef(kind, ref string, fn func(value any)) bool {
	key := visitedRefKey(kind, ref)
	if _, ok := loader.visitedRefs[key]; ok {
		loader.backtrack[key] = append(loader.backtrack[key], fn)
		return false
	}
	return true
}

func (loader *Loader) resolveComponent(doc *T, ref string, path *url.URL, resolved any) (
	componentDoc *T,
	componentPath *url.URL,
	err error,
) {
	if componentDoc, ref, componentPath, err = loader.resolveRefAndDocument(doc, ref, path); err != nil {
		return nil, nil, err
	}

	parsedURL, err := url.Parse(ref)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot parse reference: %q: %v", ref, parsedURL)
	}
	fragment := parsedURL.Fragment
	if fragment == "" {
		fragment = "/"
	}
	if fragment[0] != '/' {
		return nil, nil, fmt.Errorf("expected fragment prefix '#/' in URI %q", ref)
	}

	drill := func(cursor any) (any, error) {
		var err error // not the named result, which a failed drill must not clear
		for pathPart := range strings.SplitSeq(fragment[1:], "/") {
			pathPart = unescapeRefString(pathPart)
			attempted := false

			switch c := cursor.(type) {
			// Special case of T
			// See issue856: a ref to doc => we assume that doc is a T => things live in T.Extensions
			case *T:
				if pathPart == "" {
					cursor = c.Extensions
					attempted = true
				}

			// Special case due to multijson
			case *SchemaRef:
				if pathPart == "additionalProperties" {
					if s := c.Value; s != nil {
						if ap := s.AdditionalProperties.Has; ap != nil {
							cursor = *ap
						} else {
							cursor = s.AdditionalProperties.Schema
						}
					}
					attempted = true
				}

			case *Responses:
				cursor = c.m // m map[string]*ResponseRef
			case *Callback:
				cursor = c.m // m map[string]*PathItem
			case *Paths:
				cursor = c.m // m map[string]*PathItem
			}

			if !attempted {
				if cursor, err = drillIntoField(cursor, pathPart); err != nil {
					e := failedToResolveRefFragmentPart(ref, pathPart)
					return nil, fmt.Errorf("%s: %w", e, err)
				}
			}

			if cursor == nil || isNonNilIfaceHoldingNilPtr(cursor) {
				return nil, failedToResolveRefFragmentPart(ref, pathPart)
			}
		}
		return cursor, nil
	}
	var cursor any
	if cursor, err = drill(componentDoc); err != nil {
		if path == nil {
			return nil, nil, err
		}
		var err2 error
		data, err2 := loader.readURL(path)
		if err2 != nil {
			return nil, nil, err
		}
		if _, err2 = unmarshal(data, &cursor, loader.IncludeOrigin, path); err2 != nil {
			return nil, nil, err
		}
		if cursor, err2 = drill(cursor); err2 != nil || cursor == nil {
			return nil, nil, err
		}
		err = nil
	}

	setPathRef := func(target any) {
		if i, ok := target.(interface {
			setRefPath(*url.URL)
		}); ok {
			pathRef := copyURI(componentPath)
			// Resolving internal refs of a doc loaded from memory
			// has no path, so just set the Fragment.
			if pathRef == nil {
				pathRef = new(url.URL)
			}
			pathRef.Fragment = fragment

			i.setRefPath(pathRef)
		}
	}

	switch {
	case reflect.TypeOf(cursor) == reflect.TypeOf(resolved):
		setPathRef(cursor)

		reflect.ValueOf(resolved).Elem().Set(reflect.ValueOf(cursor).Elem())
		return componentDoc, componentPath, nil

	case reflect.TypeOf(cursor) == reflect.TypeFor[map[string]any]():
		codec := func(got, expect any) error {
			enc, err := json.Marshal(got)
			if err != nil {
				return err
			}
			if err = unmarshalJSON(enc, expect); err != nil {
				return err
			}

			setPathRef(expect)
			return nil
		}
		if err := codec(cursor, resolved); err != nil {
			return nil, nil, fmt.Errorf("bad data in %q (expecting %s)", ref, readableType(resolved))
		}
		// The value came from a generic map in T.Extensions (a $ref to an
		// arbitrary top-level key), so the json round-trip above stripped its
		// origins. Re-attach them from the file, best-effort.
		loader.attachOriginToResolved(resolved, componentDoc, fragment)
		return componentDoc, componentPath, nil

	default:
		return nil, nil, fmt.Errorf("bad data in %q (expecting %s)", ref, readableType(resolved))
	}
}

// attachOriginToResolved re-attaches source origins to a component resolved
// through the generic-map path: a $ref to a schema under an arbitrary top-level
// key lands in T.Extensions, and the json round-trip in resolveComponent strips
// its origin. It walks the document's retained node tree (see originTrees,
// kept when the document was first unmarshaled: no re-read, no re-parse) down
// to the ref fragment and decodes that subtree, which runs the type's
// UnmarshalYAML and so produces origins, giving the object what a typed
// resolution would have, with the original file's line numbers.
// Best-effort: a missing tree or fragment leaves the object without origins.
func (loader *Loader) attachOriginToResolved(resolved any, componentDoc *T, fragment string) {
	if !loader.IncludeOrigin {
		return
	}
	tree := loader.originTrees[componentDoc]
	if tree == nil {
		return
	}
	// Stamp against the file this tree came from, not the document being
	// loaded. The lock is held across the decode below, so nothing that decode
	// reaches may load a document: that would wait here for a lock this call
	// holds, and hang rather than fail.
	originMu.Lock()
	defer originMu.Unlock()
	// Set rather than inherited: resolution runs after the load that produced
	// the tree, so no decode is in progress and there is nothing to inherit.
	originState.Store(&originDecode{file: tree.file, ends: tree.ends})
	defer originState.Store(nil)

	node := tree.node
	// Walk the retained node tree down to the fragment and decode that subtree
	// into the resolved value, which runs its UnmarshalYAML and so produces
	// origins. The generic-map resolution path that produced `resolved` has
	// none, because an extension value decodes as plain data.
	var keyNode *yaml.Node
	for part := range strings.SplitSeq(strings.Trim(fragment, "/"), "/") {
		if part == "" {
			continue
		}
		if keyNode, node = mappingEntry(node, unescapeRefString(part)); node == nil {
			return
		}
	}
	// Defensive: the json round trip in the caller already decoded this data
	// into this type, so a failure here means the two decode paths disagree,
	// which nothing is known to trigger. The object is resolved either way, so
	// a failure costs positions rather than the load.
	if err := node.Decode(resolved); err != nil {
		return
	}
	// The key location is normally stamped by the mapping above, which does not
	// run on this path: the last fragment part is that key.
	setOriginKey(reflect.ValueOf(resolved), keyNode, node, tree.file)
}

func readableType(x any) string {
	switch x.(type) {
	case *Callback:
		return "callback object"
	case *CallbackRef:
		return "ref to callback object"
	case *ExampleRef:
		return "ref to example object"
	case *HeaderRef:
		return "ref to header object"
	case *LinkRef:
		return "ref to link object"
	case *ParameterRef:
		return "ref to parameter object"
	case *PathItem:
		return "pathItem object"
	case *RequestBodyRef:
		return "ref to requestBody object"
	case *ResponseRef:
		return "ref to response object"
	case *SchemaRef:
		return "ref to schema object"
	case *SecuritySchemeRef:
		return "ref to securityScheme object"
	default:
		panic(fmt.Sprintf("unreachable %T", x))
	}
}

func isNonNilIfaceHoldingNilPtr(cursor any) bool {
	value := reflect.ValueOf(cursor)
	return value.Kind() == reflect.Pointer && value.IsNil()
}

func drillIntoField(cursor any, fieldName string) (any, error) {
	switch val := reflect.Indirect(reflect.ValueOf(cursor)); val.Kind() {

	case reflect.Map:
		elementValue := val.MapIndex(reflect.ValueOf(fieldName))
		if !elementValue.IsValid() {
			return nil, fmt.Errorf("map key %q not found", fieldName)
		}
		return elementValue.Interface(), nil

	case reflect.Slice:
		if strings.HasPrefix(fieldName, "+") || strings.HasPrefix(fieldName, "-") {
			return nil, fmt.Errorf("invalid slice index %q", fieldName)
		}
		index, err := strconv.Atoi(fieldName)
		if err != nil {
			return nil, err
		}
		if index >= val.Len() {
			return nil, errors.New("slice index out of bounds")
		}
		return val.Index(index).Interface(), nil

	case reflect.Struct:
		hasFields := false
		for i := range val.NumField() {
			hasFields = true
			if yamlTag := val.Type().Field(i).Tag.Get("yaml"); yamlTag != "-" {
				if tagName, _, _ := strings.Cut(yamlTag, ","); tagName != "" {
					if fieldName == tagName {
						return val.Field(i).Interface(), nil
					}
				}
			}
		}

		// if cursor is a "ref wrapper" struct (e.g. RequestBodyRef),
		if _, ok := val.Type().FieldByName("Value"); ok {
			// try digging into its Value field
			return drillIntoField(val.FieldByName("Value").Interface(), fieldName)
		}
		if hasFields {
			if ff := val.Type().Field(0); ff.PkgPath == "" && ff.Name == "Extensions" {
				extensions := val.Field(0).Interface().(map[string]any)
				if enc, ok := extensions[fieldName]; ok {
					return enc, nil
				}
			}
		}
		return nil, fmt.Errorf("struct field %q not found", fieldName)

	default:
		return nil, errors.New("not a map, slice nor struct")
	}
}

func (loader *Loader) resolveRefAndDocument(doc *T, ref string, path *url.URL) (*T, string, *url.URL, error) {
	if ref != "" && ref[0] == '#' {
		return doc, ref, path, nil
	}

	fragment, resolvedPath, err := loader.resolveRef(ref, path)
	if err != nil {
		return nil, "", nil, err
	}

	if doc, err = loader.loadFromURIInternal(resolvedPath); err != nil {
		return nil, "", nil, fmt.Errorf("error resolving reference %q: %w", ref, err)
	}

	return doc, fragment, resolvedPath, nil
}

func (loader *Loader) resolveRef(ref string, path *url.URL) (string, *url.URL, error) {
	resolvedPathRef, err := loader.resolveRefPath(ref, path)
	if err != nil {
		return "", nil, err
	}

	fragment := "#" + resolvedPathRef.Fragment
	resolvedPathRef.Fragment = ""
	return fragment, resolvedPathRef, nil
}

var (
	errMUSTCallback       = errors.New("invalid callback: value MUST be an object")
	errMUSTExample        = errors.New("invalid example: value MUST be an object")
	errMUSTHeader         = errors.New("invalid header: value MUST be an object")
	errMUSTLink           = errors.New("invalid link: value MUST be an object")
	errMUSTParameter      = errors.New("invalid parameter: value MUST be an object")
	errMUSTPathItem       = errors.New("invalid path item: value MUST be an object")
	errMUSTRequestBody    = errors.New("invalid requestBody: value MUST be an object")
	errMUSTResponse       = errors.New("invalid response: value MUST be an object")
	errMUSTSchema         = errors.New("invalid schema: value MUST be an object")
	errMUSTSecurityScheme = errors.New("invalid securityScheme: value MUST be an object")
)

func applyHeaderRefMetadata(value *Header, component *HeaderRef, isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || value == nil || component.Description == nil {
		return
	}

	// The target is shared with every other $ref to it: what is written next
	// to this one applies to a copy, as the Reference Object says.
	copied := *value
	value = &copied
	component.Value = value

	value.Description = *component.Description
}

func (loader *Loader) resolveHeaderRef(doc *T, component *HeaderRef, documentPath *url.URL) (err error) {
	isOpenAPI31OrLater := doc.IsOpenAPI31OrLater()

	if component.isEmpty() {
		return errMUSTHeader
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, targetDoc, nextPath, unvisit, err := resolveCachedSingleElement(
				loader, "Header", doc, ref, documentPath, errMUSTHeader,
				func(value *Header, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(value *Header) {
					applyHeaderRefMetadata(value, component, isOpenAPI31OrLater)
				},
				func(resolvedPath *url.URL) (*Header, *url.URL, *T, error) {
					var resolved HeaderRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the Header itself or a $ref to it, to follow from there.
					if err := loader.resolveHeaderRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if err != nil || done {
				return err
			}
			doc = targetDoc
			documentPath = nextPath
			defer unvisit()
		} else {
			if !loader.shouldVisitRef("Header", ref, func(value any) {
				component.Value = value.(*Header)
				applyHeaderRefMetadata(component.Value, component, isOpenAPI31OrLater)
				refPath, _ := loader.resolveRefPath(ref, documentPath)
				component.setRefPath(refPath)
			}) {
				return nil
			}
			loader.visitRef("Header", ref)
			var resolved HeaderRef
			doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
			if err != nil {
				return err
			}
			if err := loader.resolveHeaderRef(doc, &resolved, componentPath); err != nil {
				if err == errMUSTHeader {
					return nil
				}
				return err
			}
			if component.Value = resolved.Value; component.Value != nil {
				component.setRefPath(resolved.RefPath())
			}
			defer loader.unvisitRef("Header", ref, component.Value)
			applyHeaderRefMetadata(component.Value, component, isOpenAPI31OrLater)
		}
	}
	value := component.Value
	if value == nil {
		return nil
	}

	for _, name := range componentNames(value.Content) {
		if err := loader.resolveMediaTypeRefs(doc, value.Content[name], documentPath); err != nil {
			return err
		}
	}
	if schema := value.Schema; schema != nil {
		if err := loader.resolveSchemaRef(doc, schema, documentPath, []string{}, nil); err != nil {
			return err
		}
	}
	for _, k := range componentNames(value.Examples) {
		if err := loader.resolveExampleRef(doc, value.Examples[k], documentPath); err != nil {
			return err
		}
	}
	return nil
}

func applyParameterRefMetadata(value *Parameter, component *ParameterRef, isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || value == nil || component.Description == nil {
		return
	}

	// The target is shared with every other $ref to it: what is written next
	// to this one applies to a copy, as the Reference Object says.
	copied := *value
	value = &copied
	component.Value = value

	value.Description = *component.Description
}

func (loader *Loader) resolveParameterRef(doc *T, component *ParameterRef, documentPath *url.URL) (err error) {
	isOpenAPI31OrLater := doc.IsOpenAPI31OrLater()

	if component.isEmpty() {
		return errMUSTParameter
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, targetDoc, nextPath, unvisit, err := resolveCachedSingleElement(
				loader, "Parameter", doc, ref, documentPath, errMUSTParameter,
				func(value *Parameter, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(value *Parameter) {
					applyParameterRefMetadata(value, component, isOpenAPI31OrLater)
				},
				func(resolvedPath *url.URL) (*Parameter, *url.URL, *T, error) {
					var resolved ParameterRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the Parameter itself or a $ref to it, to follow from there.
					if err := loader.resolveParameterRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if err != nil || done {
				return err
			}
			doc = targetDoc
			documentPath = nextPath
			defer unvisit()
		} else {
			if !loader.shouldVisitRef("Parameter", ref, func(value any) {
				component.Value = value.(*Parameter)
				applyParameterRefMetadata(component.Value, component, isOpenAPI31OrLater)
				refPath, _ := loader.resolveRefPath(ref, documentPath)
				component.setRefPath(refPath)
			}) {
				return nil
			}
			loader.visitRef("Parameter", ref)
			var resolved ParameterRef
			doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
			if err != nil {
				return err
			}
			if err := loader.resolveParameterRef(doc, &resolved, componentPath); err != nil {
				if err == errMUSTParameter {
					return nil
				}
				return err
			}
			if component.Value = resolved.Value; component.Value != nil {
				component.setRefPath(resolved.RefPath())
			}
			defer loader.unvisitRef("Parameter", ref, component.Value)
			applyParameterRefMetadata(component.Value, component, isOpenAPI31OrLater)
		}
	}
	value := component.Value
	if value == nil {
		return nil
	}

	if value.Content != nil && value.Schema != nil {
		return errors.New("cannot contain both schema and content in a parameter")
	}
	for _, name := range componentNames(value.Content) {
		if err := loader.resolveMediaTypeRefs(doc, value.Content[name], documentPath); err != nil {
			return err
		}
	}
	if schema := value.Schema; schema != nil {
		if err := loader.resolveSchemaRef(doc, schema, documentPath, []string{}, nil); err != nil {
			return err
		}
	}
	for _, k := range componentNames(value.Examples) {
		if err := loader.resolveExampleRef(doc, value.Examples[k], documentPath); err != nil {
			return err
		}
	}
	return nil
}

func applyRequestBodyRefMetadata(value *RequestBody, component *RequestBodyRef, isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || value == nil || component.Description == nil {
		return
	}

	// The target is shared with every other $ref to it: what is written next
	// to this one applies to a copy, as the Reference Object says.
	copied := *value
	value = &copied
	component.Value = value

	value.Description = *component.Description
}

func (loader *Loader) resolveRequestBodyRef(doc *T, component *RequestBodyRef, documentPath *url.URL) (err error) {
	isOpenAPI31OrLater := doc.IsOpenAPI31OrLater()

	if component.isEmpty() {
		return errMUSTRequestBody
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, targetDoc, nextPath, unvisit, err := resolveCachedSingleElement(
				loader, "RequestBody", doc, ref, documentPath, errMUSTRequestBody,
				func(value *RequestBody, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(value *RequestBody) {
					applyRequestBodyRefMetadata(value, component, isOpenAPI31OrLater)
				},
				func(resolvedPath *url.URL) (*RequestBody, *url.URL, *T, error) {
					var resolved RequestBodyRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the RequestBody itself or a $ref to it, to follow from there.
					if err := loader.resolveRequestBodyRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if err != nil || done {
				return err
			}
			doc = targetDoc
			documentPath = nextPath
			defer unvisit()
		} else {
			if !loader.shouldVisitRef("RequestBody", ref, func(value any) {
				component.Value = value.(*RequestBody)
				applyRequestBodyRefMetadata(component.Value, component, isOpenAPI31OrLater)
				refPath, _ := loader.resolveRefPath(ref, documentPath)
				component.setRefPath(refPath)
			}) {
				return nil
			}
			loader.visitRef("RequestBody", ref)
			var resolved RequestBodyRef
			doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
			if err != nil {
				return err
			}
			if err := loader.resolveRequestBodyRef(doc, &resolved, componentPath); err != nil {
				if err == errMUSTRequestBody {
					return nil
				}
				return err
			}
			if component.Value = resolved.Value; component.Value != nil {
				component.setRefPath(resolved.RefPath())
			}
			defer loader.unvisitRef("RequestBody", ref, component.Value)
			applyRequestBodyRefMetadata(component.Value, component, isOpenAPI31OrLater)
		}
	}
	value := component.Value
	if value == nil {
		return nil
	}

	for _, name := range componentNames(value.Content) {
		if err := loader.resolveMediaTypeRefs(doc, value.Content[name], documentPath); err != nil {
			return err
		}
	}
	return nil
}

func applyResponseRefMetadata(value *Response, component *ResponseRef, isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || value == nil || component.Description == nil {
		return
	}

	// The target is shared with every other $ref to it: what is written next
	// to this one applies to a copy, as the Reference Object says.
	copied := *value
	value = &copied
	component.Value = value

	value.Description = component.Description
}

func (loader *Loader) resolveResponseRef(doc *T, component *ResponseRef, documentPath *url.URL) (err error) {
	isOpenAPI31OrLater := doc.IsOpenAPI31OrLater()

	if component.isEmpty() {
		return errMUSTResponse
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, targetDoc, nextPath, unvisit, err := resolveCachedSingleElement(
				loader, "Response", doc, ref, documentPath, errMUSTResponse,
				func(value *Response, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(value *Response) {
					applyResponseRefMetadata(value, component, isOpenAPI31OrLater)
				},
				func(resolvedPath *url.URL) (*Response, *url.URL, *T, error) {
					var resolved ResponseRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the Response itself or a $ref to it, to follow from there.
					if err := loader.resolveResponseRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if err != nil || done {
				return err
			}
			doc = targetDoc
			documentPath = nextPath
			defer unvisit()
		} else {
			if !loader.shouldVisitRef("Response", ref, func(value any) {
				component.Value = value.(*Response)
				applyResponseRefMetadata(component.Value, component, isOpenAPI31OrLater)
				refPath, _ := loader.resolveRefPath(ref, documentPath)
				component.setRefPath(refPath)
			}) {
				return nil
			}
			loader.visitRef("Response", ref)
			var resolved ResponseRef
			doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
			if err != nil {
				return err
			}
			if err := loader.resolveResponseRef(doc, &resolved, componentPath); err != nil {
				if err == errMUSTResponse {
					return nil
				}
				return err
			}
			if component.Value = resolved.Value; component.Value != nil {
				component.setRefPath(resolved.RefPath())
			}
			defer loader.unvisitRef("Response", ref, component.Value)
			applyResponseRefMetadata(component.Value, component, isOpenAPI31OrLater)
		}
	}
	value := component.Value
	if value == nil {
		return nil
	}

	for _, name := range componentNames(value.Headers) {
		header := value.Headers[name]
		if err := loader.resolveHeaderRef(doc, header, documentPath); err != nil {
			return err
		}
	}
	for _, name := range componentNames(value.Content) {
		if err := loader.resolveMediaTypeRefs(doc, value.Content[name], documentPath); err != nil {
			return err
		}
	}
	for _, name := range componentNames(value.Links) {
		link := value.Links[name]
		if err := loader.resolveLinkRef(doc, link, documentPath); err != nil {
			return err
		}
	}
	return nil
}

func (loader *Loader) resolveMediaTypeRefs(doc *T, mediaType *MediaType, documentPath *url.URL) (err error) {
	if mediaType == nil {
		return
	}
	if schema := mediaType.Schema; schema != nil {
		if err = loader.resolveSchemaRef(doc, schema, documentPath, []string{}, nil); err != nil {
			return
		}
	}
	if itemSchema := mediaType.ItemSchema; itemSchema != nil {
		if err = loader.resolveSchemaRef(doc, itemSchema, documentPath, []string{}, nil); err != nil {
			return
		}
	}
	for _, name := range componentNames(mediaType.Examples) {
		example := mediaType.Examples[name]
		if err = loader.resolveExampleRef(doc, example, documentPath); err != nil {
			return
		}
		mediaType.Examples[name] = example
	}
	return
}

func (loader *Loader) resolveSchemaRef(doc *T, component *SchemaRef, documentPath *url.URL, visited []string, parent *Schema) (err error) {
	if component.isEmpty() {
		return errMUSTSchema
	}
	if parent != nil {
		component.inheritDialect(parent.Dialect())
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if loader.isOpenAPI31OrLater(doc) && component.siblingErr != nil {
			return fmt.Errorf("the fields next to $ref %q are not a schema: %w", ref, component.siblingErr)
		}
		if loader.isOpenAPI31OrLater(doc) && component.sibling != nil {
			// Resolve the $refs within the siblings themselves, such as those of
			// the properties they add, before applyRefSiblings shares them with
			// Value: it may run from the callback below, which resolves nothing.
			if err := loader.resolveSchemaRef(doc, &SchemaRef{Value: component.sibling}, documentPath, visited, nil); err != nil {
				return err
			}
		}
		if isSingleRefElement(ref) {
			done, targetDoc, nextPath, unvisit, err := resolveCachedSingleElement(
				loader, "Schema", doc, ref, documentPath, errMUSTSchema,
				func(value *Schema, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(*Schema) {
					component.applyRefSiblings(loader.isOpenAPI31OrLater(doc))
				},
				func(resolvedPath *url.URL) (*Schema, *url.URL, *T, error) {
					var resolved SchemaRef
					data, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved)
					if err != nil {
						return nil, nil, nil, err
					}
					targetDoc := doc
					if strings.HasPrefix(resolved.Ref, "#") {
						// Local fragments belong to the referenced file, not the referring document.
						if targetDoc, err = loader.loadFromDataWithPathInternal(data, resolvedPath); err != nil {
							return nil, nil, nil, err
						}
					}
					// The file holds the Schema itself or a $ref to it, to follow from there.
					if err := loader.resolveSchemaRef(targetDoc, &resolved, resolvedPath, visited, nil); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), targetDoc, nil
				},
			)
			if err != nil || done {
				return err
			}
			doc = targetDoc
			documentPath = nextPath
			defer unvisit()
		} else {
			if !loader.shouldVisitRef("Schema", ref, func(value any) {
				component.Value = value.(*Schema)
				refPath, _ := loader.resolveRefPath(ref, documentPath)
				component.setRefPath(refPath)
				// A $ref reached again while its target is still being resolved is
				// filled in here when the cycle unwinds, which can overwrite a value
				// that already had its siblings applied, so apply them here as well.
				component.applyRefSiblings(loader.isOpenAPI31OrLater(doc))
			}) {
				return nil
			}
			loader.visitRef("Schema", ref)
			var resolved SchemaRef
			doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
			if err != nil {
				return err
			}
			if err := loader.resolveSchemaRef(doc, &resolved, componentPath, visited, nil); err != nil {
				if err == errMUSTSchema {
					return nil
				}
				return err
			}
			if component.Value = resolved.Value; component.Value != nil {
				component.setRefPath(resolved.RefPath())
			}
			defer loader.unvisitRef("Schema", ref, component.Value)

			// OAS 3.1 / JSON Schema 2020-12: apply sibling keywords from the original schema
			// object on top of the resolved $ref value. In 3.1, siblings are not ignored —
			// they augment the referenced schema (e.g. deprecated:true alongside $ref).
			// Only apply for OAS 3.1+ — in 3.0 $ref replaces its entire object and siblings
			// are (validly) ignored.
			component.applyRefSiblings(loader.isOpenAPI31OrLater(doc))
		}
	}
	value := component.Value
	if value == nil {
		return nil
	}
	// The dialect is still empty here: use the document's.
	if component.Ref == "" && value.Dialect() == "" {
		value.inheritDialect(loader.documentDialect(doc))
	}
	// Subschemas inherit the dialect of value. Those of a $ref target have
	// theirs already.
	enclosing := value
	if component.Ref != "" {
		enclosing = nil
	}

	// ResolveRefs referred schemas
	if v := value.Items; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	for _, name := range componentNames(value.Properties) {
		v := value.Properties[name]
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.AdditionalProperties.Schema; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.Not; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	for _, v := range value.AllOf {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	for _, v := range value.AnyOf {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	for _, v := range value.OneOf {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	// Discriminator mapping refs are a special case since they are not full
	// ref objects but are plain strings that reference schema objects.
	// Plain schema names like "Dog" are not references and are left alone.
	if value.Discriminator != nil {
		inExternalDoc := documentPath != nil && documentIdentity(documentPath) != loader.rootLocation
		for _, k := range componentNames(value.Discriminator.Mapping) {
			v := value.Discriminator.Mapping[k]
			if !strings.Contains(v.Ref, "/") {
				continue
			}
			// A document-local mapping needs resolving only when it lives in
			// another document, because InternalizeRefs then has to rewrite it
			// against that document. One in the root document is already
			// written against the document it will end up in.
			if strings.HasPrefix(v.Ref, "#") && !inExternalDoc {
				continue
			}
			if err := loader.resolveSchemaRef(doc, (*SchemaRef)(&v), documentPath, visited, nil); err != nil {
				return err
			}
			value.Discriminator.Mapping[k] = v
		}
	}

	// OpenAPI 3.1 / JSON Schema 2020-12 fields
	for _, v := range value.PrefixItems {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.Contains; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	for _, name := range componentNames(value.PatternProperties) {
		v := value.PatternProperties[name]
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	for _, name := range componentNames(value.DependentSchemas) {
		v := value.DependentSchemas[name]
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	for _, name := range componentNames(value.Defs) {
		v := value.Defs[name]
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.PropertyNames; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.UnevaluatedItems.Schema; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.UnevaluatedProperties.Schema; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.If; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.Then; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.Else; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}
	if v := value.ContentSchema; v != nil {
		if err := loader.resolveSchemaRef(doc, v, documentPath, visited, enclosing); err != nil {
			return err
		}
	}

	return nil
}

// documentDialect returns the dialect that doc declares for its schemas, or
// that of the document that refers to it when it is a file of bare schemas.
func (loader *Loader) documentDialect(doc *T) string {
	if doc.OpenAPI == "" && loader.rootDoc != nil {
		doc = loader.rootDoc
	}
	return doc.JSONSchemaDialect
}

func applySecuritySchemeRefMetadata(value *SecurityScheme, component *SecuritySchemeRef, isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || value == nil || component.Description == nil {
		return
	}

	// The target is shared with every other $ref to it: what is written next
	// to this one applies to a copy, as the Reference Object says.
	copied := *value
	value = &copied
	component.Value = value

	value.Description = *component.Description
}

func (loader *Loader) resolveSecuritySchemeRef(doc *T, component *SecuritySchemeRef, documentPath *url.URL) (err error) {
	isOpenAPI31OrLater := doc.IsOpenAPI31OrLater()

	if component.isEmpty() {
		return errMUSTSecurityScheme
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, _, _, unvisit, err := resolveCachedSingleElement(
				loader, "SecurityScheme", doc, ref, documentPath, errMUSTSecurityScheme,
				func(value *SecurityScheme, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(value *SecurityScheme) {
					applySecuritySchemeRefMetadata(value, component, isOpenAPI31OrLater)
				},
				func(resolvedPath *url.URL) (*SecurityScheme, *url.URL, *T, error) {
					var resolved SecuritySchemeRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the SecurityScheme itself or a $ref to it, to follow from there.
					if err := loader.resolveSecuritySchemeRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if !done {
				unvisit()
			}
			return err
		}
		if !loader.shouldVisitRef("SecurityScheme", ref, func(value any) {
			component.Value = value.(*SecurityScheme)
			applySecuritySchemeRefMetadata(component.Value, component, isOpenAPI31OrLater)
			refPath, _ := loader.resolveRefPath(ref, documentPath)
			component.setRefPath(refPath)
		}) {
			return nil
		}
		loader.visitRef("SecurityScheme", ref)
		var resolved SecuritySchemeRef
		doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
		if err != nil {
			return err
		}
		if err := loader.resolveSecuritySchemeRef(doc, &resolved, componentPath); err != nil {
			if err == errMUSTSecurityScheme {
				return nil
			}
			return err
		}
		if component.Value = resolved.Value; component.Value != nil {
			component.setRefPath(resolved.RefPath())
		}
		defer loader.unvisitRef("SecurityScheme", ref, component.Value)
		applySecuritySchemeRefMetadata(component.Value, component, isOpenAPI31OrLater)
	}
	return nil
}

func applyExampleRefMetadata(value *Example, component *ExampleRef, isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || value == nil || (component.Summary == nil && component.Description == nil) {
		return
	}

	// The target is shared with every other $ref to it: what is written next
	// to this one applies to a copy, as the Reference Object says.
	copied := *value
	value = &copied
	component.Value = value

	if component.Summary != nil {
		value.Summary = *component.Summary
	}
	if component.Description != nil {
		value.Description = *component.Description
	}
}

func (loader *Loader) resolveExampleRef(doc *T, component *ExampleRef, documentPath *url.URL) (err error) {
	isOpenAPI31OrLater := doc.IsOpenAPI31OrLater()

	if component.isEmpty() {
		return errMUSTExample
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, _, _, unvisit, err := resolveCachedSingleElement(
				loader, "Example", doc, ref, documentPath, errMUSTExample,
				func(value *Example, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(value *Example) {
					applyExampleRefMetadata(value, component, isOpenAPI31OrLater)
				},
				func(resolvedPath *url.URL) (*Example, *url.URL, *T, error) {
					var resolved ExampleRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the Example itself or a $ref to it, to follow from there.
					if err := loader.resolveExampleRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if !done {
				unvisit()
			}
			return err
		}
		if !loader.shouldVisitRef("Example", ref, func(value any) {
			component.Value = value.(*Example)
			applyExampleRefMetadata(component.Value, component, isOpenAPI31OrLater)
			refPath, _ := loader.resolveRefPath(ref, documentPath)
			component.setRefPath(refPath)
		}) {
			return nil
		}
		loader.visitRef("Example", ref)
		var resolved ExampleRef
		doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
		if err != nil {
			return err
		}
		if err := loader.resolveExampleRef(doc, &resolved, componentPath); err != nil {
			if err == errMUSTExample {
				return nil
			}
			return err
		}
		if component.Value = resolved.Value; component.Value != nil {
			component.setRefPath(resolved.RefPath())
		}
		defer loader.unvisitRef("Example", ref, component.Value)
		applyExampleRefMetadata(component.Value, component, isOpenAPI31OrLater)
	}
	return nil
}

func (loader *Loader) resolveCallbackRef(doc *T, component *CallbackRef, documentPath *url.URL) (err error) {
	if component.isEmpty() {
		return errMUSTCallback
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, targetDoc, nextPath, unvisit, err := resolveCachedSingleElement(
				loader, "Callback", doc, ref, documentPath, errMUSTCallback,
				func(value *Callback, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				nil,
				func(resolvedPath *url.URL) (*Callback, *url.URL, *T, error) {
					var resolved CallbackRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the Callback itself or a $ref to it, to follow from there.
					if err := loader.resolveCallbackRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if err != nil || done {
				return err
			}
			doc = targetDoc
			documentPath = nextPath
			defer unvisit()
		} else {
			if !loader.shouldVisitRef("Callback", ref, func(value any) {
				component.Value = value.(*Callback)
				refPath, _ := loader.resolveRefPath(ref, documentPath)
				component.setRefPath(refPath)
			}) {
				return nil
			}
			loader.visitRef("Callback", ref)
			var resolved CallbackRef
			doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
			if err != nil {
				return err
			}
			if err := loader.resolveCallbackRef(doc, &resolved, componentPath); err != nil {
				if err == errMUSTCallback {
					return nil
				}
				return err
			}
			if component.Value = resolved.Value; component.Value != nil {
				component.setRefPath(resolved.RefPath())
			}
			defer loader.unvisitRef("Callback", ref, component.Value)
		}
	}
	value := component.Value
	if value == nil {
		return nil
	}

	pathItems := value.Map()
	for _, name := range componentNames(pathItems) {
		pathItem := pathItems[name]
		if err = loader.resolvePathItemRef(doc, pathItem, documentPath); err != nil {
			return err
		}
	}
	return nil
}

func applyLinkRefMetadata(value *Link, component *LinkRef, isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || value == nil || component.Description == nil {
		return
	}

	// The target is shared with every other $ref to it: what is written next
	// to this one applies to a copy, as the Reference Object says.
	copied := *value
	value = &copied
	component.Value = value

	value.Description = *component.Description
}

func (loader *Loader) resolveLinkRef(doc *T, component *LinkRef, documentPath *url.URL) (err error) {
	isOpenAPI31OrLater := doc.IsOpenAPI31OrLater()

	if component.isEmpty() {
		return errMUSTLink
	}

	if ref := component.Ref; ref != "" {
		if component.Value != nil {
			return nil
		}
		if isSingleRefElement(ref) {
			done, _, _, unvisit, err := resolveCachedSingleElement(
				loader, "Link", doc, ref, documentPath, errMUSTLink,
				func(value *Link, refPath *url.URL) {
					component.Value = value
					component.setRefPath(refPath)
				},
				func(value *Link) {
					applyLinkRefMetadata(value, component, isOpenAPI31OrLater)
				},
				func(resolvedPath *url.URL) (*Link, *url.URL, *T, error) {
					var resolved LinkRef
					if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &resolved); err != nil {
						return nil, nil, nil, err
					}
					// The file holds the Link itself or a $ref to it, to follow from there.
					if err := loader.resolveLinkRef(doc, &resolved, resolvedPath); err != nil {
						return nil, nil, nil, err
					}
					return resolved.Value, resolved.RefPath(), doc, nil
				},
			)
			if !done {
				unvisit()
			}
			return err
		}
		if !loader.shouldVisitRef("Link", ref, func(value any) {
			component.Value = value.(*Link)
			applyLinkRefMetadata(component.Value, component, isOpenAPI31OrLater)
			refPath, _ := loader.resolveRefPath(ref, documentPath)
			component.setRefPath(refPath)
		}) {
			return nil
		}
		loader.visitRef("Link", ref)
		var resolved LinkRef
		doc, componentPath, err := loader.resolveComponent(doc, ref, documentPath, &resolved)
		if err != nil {
			return err
		}
		if err := loader.resolveLinkRef(doc, &resolved, componentPath); err != nil {
			if err == errMUSTLink {
				return nil
			}
			return err
		}
		if component.Value = resolved.Value; component.Value != nil {
			component.setRefPath(resolved.RefPath())
		}
		defer loader.unvisitRef("Link", ref, component.Value)
		applyLinkRefMetadata(component.Value, component, isOpenAPI31OrLater)
	}
	return nil
}

func (loader *Loader) resolvePathItemRef(doc *T, pathItem *PathItem, documentPath *url.URL) (err error) {
	if pathItem == nil {
		err = errMUSTPathItem
		return
	}

	if ref := pathItem.Ref; ref != "" {
		if pathItem.refResolved {
			return
		}
		// The fields written next to $ref used to stop it from being resolved.
		// They are merged with the item it points to instead; see mergeRefSiblings.
		var siblings *PathItem
		if !pathItem.isEmpty() || len(pathItem.Extensions) != 0 {
			local := *pathItem
			local.Ref = ""
			siblings = &local
		}
		resolvedTo := func(resolved PathItem) {
			*pathItem = resolved
			pathItem.Ref = ref
			pathItem.refResolved = true
			pathItem.refSiblings = siblings
			if siblings != nil {
				pathItem.mergeRefSiblings(siblings)
			}
		}
		if isSingleRefElement(ref) {
			resolvedPath, err := loader.resolveSingleElementURI(ref, documentPath)
			if err != nil {
				return err
			}
			if siblings != nil {
				if err := loader.resolvePathItemRef(doc, siblings, documentPath); err != nil {
					return err
				}
			}
			uri := singleElementURI(resolvedPath)
			key := singleElementKey{kind: "PathItem", doc: doc, uri: uri}
			if cached, ok := loader.lookupSingleElement(key); ok {
				resolvedTo(*cached.value.(*PathItem))
				return nil
			}
			if !loader.shouldVisitSingleRef("PathItem", ref, uri, func(value any) {
				resolvedTo(*value.(*PathItem))
			}) {
				return nil
			}
			loader.visitSingleRef("PathItem", ref, uri)
			var p PathItem
			if _, err := loader.unmarshalSingleElementFromURI(resolvedPath, &p); err != nil {
				loader.unvisitSingleRef("PathItem", ref, uri, nil)
				return err
			}
			if err := loader.resolvePathItemRef(doc, &p, resolvedPath); err != nil {
				loader.unvisitSingleRef("PathItem", ref, uri, nil)
				return err
			}
			var cachedP PathItem
			if p.Ref == "" || p.refResolved {
				cachedP = p
				cachedP.Ref = ""
				cachedP.refResolved = false
				cachedP.refSiblings = nil
				loader.storeSingleElement(key, &cachedP, resolvedPath)
			}
			resolvedTo(p)
			documentPath = resolvedPath
			if p.Ref == "" || p.refResolved {
				defer loader.unvisitSingleRef("PathItem", ref, uri, &cachedP)
			} else {
				defer loader.unvisitSingleRef("PathItem", ref, uri, nil)
			}
		} else {
			if !loader.shouldVisitRef("PathItem", ref, func(value any) {
				resolvedTo(*value.(*PathItem))
			}) {
				return nil
			}
			loader.visitRef("PathItem", ref)
			var resolved PathItem
			if doc, documentPath, err = loader.resolveComponent(doc, ref, documentPath, &resolved); err != nil {
				if err == errMUSTPathItem {
					return nil
				}
				return
			}
			resolvedTo(resolved)
			defer loader.unvisitRef("PathItem", ref, pathItem)
		}
	}

	for _, parameter := range pathItem.Parameters {
		if err = loader.resolveParameterRef(doc, parameter, documentPath); err != nil {
			return
		}
	}
	operations := pathItem.Operations()
	for _, name := range componentNames(operations) {
		operation := operations[name]
		for _, parameter := range operation.Parameters {
			if err = loader.resolveParameterRef(doc, parameter, documentPath); err != nil {
				return
			}
		}
		if requestBody := operation.RequestBody; requestBody != nil {
			if err = loader.resolveRequestBodyRef(doc, requestBody, documentPath); err != nil {
				return
			}
		}
		responses := operation.Responses.Map()
		for _, name := range componentNames(responses) {
			response := responses[name]
			if err = loader.resolveResponseRef(doc, response, documentPath); err != nil {
				return
			}
		}
		for _, name := range componentNames(operation.Callbacks) {
			callback := operation.Callbacks[name]
			if err = loader.resolveCallbackRef(doc, callback, documentPath); err != nil {
				return
			}
		}
	}
	return
}

// refSiblingAnnotations are the keywords that, written next to a $ref, replace
// the referenced schema's own. They describe the instance rather than constrain
// it, so the one closest to where it is used wins, as summary and description
// do on a Reference Object.
var refSiblingAnnotations = map[string]struct{}{
	"$comment":        {},
	"allowEmptyValue": {},
	"default":         {},
	"deprecated":      {},
	"description":     {},
	"discriminator":   {},
	"example":         {},
	"examples":        {},
	"externalDocs":    {},
	"nullable":        {},
	"readOnly":        {},
	"title":           {},
	"writeOnly":       {},
	"xml":             {},
}

// applyRefSiblings applies the sibling keywords of an OAS 3.1 $ref to its
// resolved value, and does nothing for OAS 3.0, where $ref replaces its object.
//
// In JSON Schema 2020-12 the keywords next to a $ref apply alongside it: an
// instance must satisfy both the referenced schema and its siblings. So the
// annotations above override the referenced schema's, while every other
// keyword is added as one more allOf entry rather than replacing the
// referenced schema's own: a sibling maxLength: 10 next to a $ref to a schema
// with maxLength: 3 still rejects "abcd". Value thus keeps the shape of the
// referenced schema, with its properties, type and so on.
//
// It works on a copy so a schema shared by other references is not mutated.
func (component *SchemaRef) applyRefSiblings(isOpenAPI31OrLater bool) {
	if !isOpenAPI31OrLater || component.Value == nil {
		return
	}
	// An extension can be the only thing written next to the $ref, in which
	// case there is no sibling schema but there is still something to apply.
	if component.sibling == nil && len(component.Extensions) == 0 {
		return
	}
	component.target = component.Value
	var annotations, assertions []string
	for _, field := range component.extra {
		// An extension describes the member carrying the $ref and asserts
		// nothing about the value, so it belongs on the copy rather than in
		// a conjunct, and applySiblingSchemaFields has no field to set for it.
		if strings.HasPrefix(field, "x-") {
			continue
		}
		if _, ok := refSiblingAnnotations[field]; ok {
			annotations = append(annotations, field)
		} else {
			assertions = append(assertions, field)
		}
	}
	schemaCopy := *component.Value
	if component.sibling != nil {
		applySiblingSchemaFields(&schemaCopy, component.sibling, annotations)
	}
	if len(component.Extensions) != 0 {
		extensions := make(map[string]any, len(schemaCopy.Extensions)+len(component.Extensions))
		maps.Copy(extensions, schemaCopy.Extensions)
		// The nearer extension wins, as the annotations above do.
		maps.Copy(extensions, component.Extensions)
		schemaCopy.Extensions = extensions
	}
	if component.sibling != nil && len(assertions) != 0 {
		var conjunct Schema
		applySiblingSchemaFields(&conjunct, component.sibling, assertions)
		// Only a conjunct the siblings set nothing on, as when they are all
		// unknown keywords, is left out. One that merely constrains nothing,
		// such as a property whose schema has no keyword known, still holds
		// schemas, and their $refs, to validate and to write out.
		if !reflect.ValueOf(conjunct).IsZero() {
			// The siblings sit in the same object as the $ref, so they share its origin.
			conjunct.Origin = component.Origin
			conjunct.inheritDialect(component.sibling.Dialect())
			allOf := make(SchemaRefs, 0, len(schemaCopy.AllOf)+1)
			allOf = append(allOf, schemaCopy.AllOf...)
			schemaCopy.AllOf = append(allOf, &SchemaRef{Value: &conjunct})
		}
	}
	component.Value = &schemaCopy
}

// isOpenAPI31OrLater tells whether doc follows OAS 3.1 or later. A document
// that does not say, such as a file of bare schemas a $ref points into, follows
// the version of the document that refers to it.
func (loader *Loader) isOpenAPI31OrLater(doc *T) bool {
	if doc.OpenAPI == "" && loader.rootDoc != nil {
		doc = loader.rootDoc
	}
	return doc.IsOpenAPI31OrLater()
}

func unescapeRefString(ref string) string {
	return strings.ReplaceAll(strings.ReplaceAll(ref, "~1", "/"), "~0", "~")
}

// applySiblingSchemaFields overlays the fields listed in presentFields from sibling onto dst.
// It is used to honour keyword siblings of $ref in OpenAPI 3.1 / JSON Schema 2020-12, where
// sibling keywords are applied in addition to (not instead of) the referenced schema.
// Only fields that were explicitly present in the original YAML/JSON are applied; the presentFields
// slice (derived from SchemaRef.extra) carries this information.
func applySiblingSchemaFields(dst, sibling *Schema, presentFields []string) {
	for _, field := range presentFields {
		switch field {
		case "oneOf":
			dst.OneOf = sibling.OneOf
		case "anyOf":
			dst.AnyOf = sibling.AnyOf
		case "allOf":
			dst.AllOf = sibling.AllOf
		case "not":
			dst.Not = sibling.Not
		case "type":
			dst.Type = sibling.Type
		case "title":
			dst.Title = sibling.Title
		case "format":
			dst.Format = sibling.Format
		case "description":
			dst.Description = sibling.Description
		case "enum":
			dst.Enum = sibling.Enum
		case "default":
			dst.Default = sibling.Default
		case "example":
			dst.Example = sibling.Example
		case "externalDocs":
			dst.ExternalDocs = sibling.ExternalDocs
		case "uniqueItems":
			dst.UniqueItems = sibling.UniqueItems
		case "exclusiveMinimum":
			dst.ExclusiveMin = sibling.ExclusiveMin
		case "exclusiveMaximum":
			dst.ExclusiveMax = sibling.ExclusiveMax
		case "nullable":
			dst.Nullable = sibling.Nullable
		case "readOnly":
			dst.ReadOnly = sibling.ReadOnly
		case "writeOnly":
			dst.WriteOnly = sibling.WriteOnly
		case "allowEmptyValue":
			dst.AllowEmptyValue = sibling.AllowEmptyValue
		case "deprecated":
			dst.Deprecated = sibling.Deprecated
		case "xml":
			dst.XML = sibling.XML
		case "minimum":
			dst.Min = sibling.Min
		case "maximum":
			dst.Max = sibling.Max
		case "multipleOf":
			dst.MultipleOf = sibling.MultipleOf
		case "minLength":
			dst.MinLength = sibling.MinLength
		case "maxLength":
			dst.MaxLength = sibling.MaxLength
		case "pattern":
			dst.Pattern = sibling.Pattern
		case "minItems":
			dst.MinItems = sibling.MinItems
		case "maxItems":
			dst.MaxItems = sibling.MaxItems
		case "items":
			dst.Items = sibling.Items
		case "required":
			dst.Required = sibling.Required
		case "properties":
			dst.Properties = sibling.Properties
		case "minProperties":
			dst.MinProps = sibling.MinProps
		case "maxProperties":
			dst.MaxProps = sibling.MaxProps
		case "additionalProperties":
			dst.AdditionalProperties = sibling.AdditionalProperties
		case "discriminator":
			dst.Discriminator = sibling.Discriminator
		case "const":
			dst.Const = sibling.Const
		case "examples":
			dst.Examples = sibling.Examples
		case "prefixItems":
			dst.PrefixItems = sibling.PrefixItems
		case "contains":
			dst.Contains = sibling.Contains
		case "minContains":
			dst.MinContains = sibling.MinContains
		case "maxContains":
			dst.MaxContains = sibling.MaxContains
		case "patternProperties":
			dst.PatternProperties = sibling.PatternProperties
		case "dependentSchemas":
			dst.DependentSchemas = sibling.DependentSchemas
		case "propertyNames":
			dst.PropertyNames = sibling.PropertyNames
		case "unevaluatedItems":
			dst.UnevaluatedItems = sibling.UnevaluatedItems
		case "unevaluatedProperties":
			dst.UnevaluatedProperties = sibling.UnevaluatedProperties
		case "if":
			dst.If = sibling.If
		case "then":
			dst.Then = sibling.Then
		case "else":
			dst.Else = sibling.Else
		case "dependentRequired":
			dst.DependentRequired = sibling.DependentRequired
		case "$defs":
			dst.Defs = sibling.Defs
		case "$schema":
			dst.SchemaDialect = sibling.SchemaDialect
		case "$comment":
			dst.Comment = sibling.Comment
		case "$id":
			dst.SchemaID = sibling.SchemaID
		case "$anchor":
			dst.Anchor = sibling.Anchor
		case "$dynamicRef":
			dst.DynamicRef = sibling.DynamicRef
		case "$dynamicAnchor":
			dst.DynamicAnchor = sibling.DynamicAnchor
		case "contentMediaType":
			dst.ContentMediaType = sibling.ContentMediaType
		case "contentEncoding":
			dst.ContentEncoding = sibling.ContentEncoding
		case "contentSchema":
			dst.ContentSchema = sibling.ContentSchema
		}
	}
}
