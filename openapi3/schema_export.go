package openapi3

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ToJSONSchema exports an OpenAPI 3.1 Schema Object as a standalone JSON
// Schema Draft 2020-12 document. Pass the source document's Components.Schemas
// to resolve component references. OpenAPI annotations and extensions are
// retained as annotations; discriminator mappings are not rewritten. The source
// document is not modified.
//
//	schemas := doc.Components.Schemas
//	data, err := schemas["CreateThingRequest"].ToJSONSchema(schemas)
//
// Only references to schema nodes in components of that document are bundled.
// Non-component references, $dynamicRef, nested $id resources and unsupported
// dialects (including inherited dialects) are rejected. Relative $id values
// are valid JSON Schema, but this standalone export cannot preserve the source
// document base, so a root $id must be an absolute URI without a fragment.
// Repeated anchors within the root or a single component are rejected.
// When separately copied components share an anchor, later copies omit that
// anchor because all exported references use JSON pointers.
// This method is for OpenAPI 3.1 only; it cannot infer a source document's
// OpenAPI version. Legacy nullable: true and boolean exclusiveMinimum or
// exclusiveMaximum are rejected, but other OpenAPI 3.0 schemas may export
// with different semantics (including active $ref siblings).
// The Schema representation does not distinguish an absent const from an
// explicitly null const; this export cannot recover information it has lost.
// This method is not a complete schema validator.
//
// This is a JSON Schema export, not an MCP inputSchema adapter. If a consumer
// requires an explicit root type, export the component declaring that type;
// a pure $ref stays a $ref.
func (sr *SchemaRef) ToJSONSchema(components Schemas) (json.RawMessage, error) {
	root, err := schemaExportValue(sr)
	if err != nil {
		return nil, err
	}
	object, ok := root.(map[string]any)
	if !ok {
		if _, boolean := root.(bool); !boolean {
			return nil, errors.New("expected an object or boolean schema")
		}
		return json.Marshal(root) // boolean schemas have no keywords
	}
	// Keep the allocation table distinct from the input definitions. Reserved
	// slots for discovered components are not schema nodes to traverse.
	defs := make(map[string]any)
	if value, exists := object["$defs"]; exists {
		existing, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("$defs must be an object of schemas")
		}
		maps.Copy(defs, existing)
	}
	b := schemaExport{
		components:   components,
		names:        make(map[string]string),
		defs:         defs,
		anchors:      make(map[string]bool),
		localAnchors: make(map[string]bool),
		exported:     make(map[string]bool),
	}
	for name, component := range components {
		if component == sr {
			b.names[name] = ""
		}
	}
	if err := b.rewrite(object, "", true); err != nil {
		return nil, err
	}
	for i := 0; i < len(b.targets); i++ {
		b.localAnchors = make(map[string]bool)
		name := b.targets[i]
		// Read the component as written. A loader's resolved Value can
		// represent the target and its $ref siblings as an allOf, which
		// changes the scope of unevaluatedProperties when exported.
		node, err := schemaExportValue(components[name])
		if err != nil {
			return nil, err
		}
		if err = b.rewrite(node, "/$defs/"+escapeRefString(b.names[name]), false); err != nil {
			return nil, err
		}
		defs[b.names[name]] = node
	}
	object["$schema"] = jsonSchema2020URL
	if len(defs) != 0 {
		object["$defs"] = defs
	}
	for _, path := range b.nested {
		if !b.exported[path] {
			return nil, fmt.Errorf("reference does not point to an exported schema: #%s", path)
		}
	}
	return json.Marshal(object)
}

func schemaExportValue(ref *SchemaRef) (any, error) {
	value, err := schemaExportObject(ref)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber() // keep numbers in enum, const, defaults, and extensions exact
	var node any
	err = d.Decode(&node)
	return node, err
}

// Marshal the same schema fields as SchemaRef.MarshalYAML, but preserve an
// explicitly empty enum for the export only. Process schema-valued fields
// before JSON encoding erases the difference between an empty and a nil enum.
func schemaExportObject(ref *SchemaRef) (any, error) {
	if ref == nil || (ref.Value == nil && ref.Ref == "") {
		return nil, errors.New("an OpenAPI schema is required")
	}
	if ref.siblingErr != nil {
		return nil, fmt.Errorf("cannot export invalid schema reference siblings: %w", ref.siblingErr)
	}
	for _, s := range []*Schema{ref.Value, ref.sibling} {
		if s == nil {
			continue
		}
		if d := s.Dialect(); d != "" && d != jsonSchema2020URL && !isOASDialect(d) {
			return nil, fmt.Errorf("cannot export JSON Schema dialect %q as Draft 2020-12", d)
		}
	}
	node, err := ref.MarshalYAML()
	if err != nil {
		return nil, err
	}
	obj, ok := node.(map[string]any)
	if !ok {
		return node, nil
	}
	schema := ref.Value
	if ref.Ref != "" {
		schema = ref.sibling
	}
	if schema != nil && schema.Enum != nil && len(schema.Enum) == 0 {
		if _, written := obj["enum"]; ref.Ref == "" || written {
			obj["enum"] = schema.Enum
		}
	}
	for _, keywords := range [][]string{schemaExportMapKeywords, schemaExportListKeywords, schemaExportSingleKeywords} {
		for _, key := range keywords {
			switch value := obj[key].(type) {
			case Schemas:
				children := make(map[string]any, len(value))
				for _, name := range slices.Sorted(maps.Keys(value)) {
					child, err := schemaExportObject(value[name])
					if err != nil {
						return nil, err
					}
					children[name] = child
				}
				obj[key] = children
			case SchemaRefs:
				children := make([]any, len(value))
				for i, ref := range value {
					child, err := schemaExportObject(ref)
					if err != nil {
						return nil, err
					}
					children[i] = child
				}
				obj[key] = children
			case *SchemaRef:
				child, err := schemaExportObject(value)
				if err != nil {
					return nil, err
				}
				obj[key] = child
			case *BoolSchema:
				if value != nil && value.Has == nil && value.Schema != nil {
					child, err := schemaExportObject(value.Schema)
					if err != nil {
						return nil, err
					}
					obj[key] = child
				}
			}
		}
	}
	return obj, nil
}

var (
	schemaExportMapKeywords    = []string{"properties", "patternProperties", "dependentSchemas", "$defs"}
	schemaExportListKeywords   = []string{"allOf", "anyOf", "oneOf", "prefixItems"}
	schemaExportSingleKeywords = []string{"not", "if", "then", "else", "items", "contains", "additionalProperties", "propertyNames", "unevaluatedProperties", "unevaluatedItems", "contentSchema"}
	schemaExportAnchorPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	// Known typed keywords must not retain null from raw reference siblings.
	// Literal-valued annotations (default/example), const, and unknown
	// extension keywords may contain any JSON value.
	schemaExportNonNullKeywords = []string{
		"type", "enum", "required", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum",
		"multipleOf", "minLength", "maxLength", "pattern", "format", "minItems", "maxItems",
		"uniqueItems", "minProperties", "maxProperties", "dependentRequired", "minContains", "maxContains",
		"title", "description", "readOnly", "writeOnly", "deprecated", "examples", "$comment",
		"contentEncoding", "contentMediaType", "$vocabulary",
	}
)

type schemaExport struct {
	components   Schemas
	names        map[string]string // empty for the root; otherwise the allocated $defs key
	defs         map[string]any
	targets      []string
	nested       []string
	anchors      map[string]bool // names retained across exported components
	localAnchors map[string]bool // names declared in the current source component
	exported     map[string]bool // only actual schema-node pointers
}

func (b *schemaExport) pointer(ref string) (string, error) {
	fragment, err := url.PathUnescape(strings.TrimPrefix(ref, "#"))
	const prefix = "/components/schemas/"
	if err != nil || !strings.HasPrefix(ref, "#") || !strings.HasPrefix(fragment, prefix) {
		return "", fmt.Errorf("cannot bundle non-component schema reference %q", ref)
	}
	token, tail, nested := strings.Cut(strings.TrimPrefix(fragment, prefix), "/")
	name := unescapeRefString(token)
	if b.components[name] == nil {
		return "", fmt.Errorf("unresolved schema reference %q", ref)
	}
	key, seen := b.names[name]
	if !seen {
		key = name
		if key == "" {
			key = "_"
		}
		for {
			if _, used := b.defs[key]; !used {
				break
			}
			key += "_"
		}
		b.defs[key] = nil // reserve before discovering any further references
		b.names[name] = key
		b.targets = append(b.targets, name)
	}
	var ptr string
	if key != "" {
		ptr = "/$defs/" + escapeRefString(key)
	}
	if nested {
		ptr += "/" + tail
		b.nested = append(b.nested, ptr)
	}
	if ptr == "" {
		return "#", nil
	}
	return (&url.URL{Fragment: ptr}).String(), nil
}

// Visit only schema-valued keywords. A literal object in an example, const,
// or enumeration may contain a property named "$ref".
func (b *schemaExport) rewrite(node any, path string, root bool) error {
	if _, ok := node.(bool); ok {
		b.exported[path] = true
		return nil
	}
	obj, ok := node.(map[string]any)
	if !ok {
		return fmt.Errorf("expected an object or boolean schema at #%s", path)
	}
	b.exported[path] = true
	if value, exists := obj["$id"]; exists {
		if !root {
			return errors.New("cannot relocate a nested schema resource with $id")
		}
		id, ok := value.(string)
		u, err := url.Parse(id)
		if !ok || err != nil || !u.IsAbs() || strings.Contains(id, "#") {
			return errors.New("root schema $id must be an absolute URI without a fragment")
		}
	}
	if _, ok := obj["$dynamicRef"]; ok {
		return errors.New("cannot relocate a schema with $dynamicRef")
	}
	// An inline root can reference its enclosing component, and multiple
	// copied components can contain the same anchor. Keep the first name
	// in deterministic traversal order. Exported references use pointers.
	for _, keyword := range []string{"$anchor", "$dynamicAnchor"} {
		if value, exists := obj[keyword]; exists {
			name, ok := value.(string)
			if !ok {
				return fmt.Errorf("%s must be a string", keyword)
			}
			if !schemaExportAnchorPattern.MatchString(name) {
				return fmt.Errorf("invalid schema anchor %q", name)
			}
			if b.localAnchors[name] {
				return fmt.Errorf("duplicate schema anchor %q", name)
			}
			b.localAnchors[name] = true
			if b.anchors[name] {
				delete(obj, keyword)
			} else {
				b.anchors[name] = true
			}
		}
	}
	if value, exists := obj["$schema"]; exists {
		d, ok := value.(string)
		if !ok {
			return errors.New("$schema must be a string")
		}
		if d != jsonSchema2020URL && !isOASDialect(d) {
			return fmt.Errorf("cannot export JSON Schema dialect %q as Draft 2020-12", d)
		}
		if root {
			obj["$schema"] = jsonSchema2020URL
		} else {
			delete(obj, "$schema")
		}
	}
	if nullable, _ := obj["nullable"].(bool); nullable {
		return errors.New("cannot export OpenAPI 3.0 nullable: true as JSON Schema Draft 2020-12")
	}
	for _, keyword := range []string{"exclusiveMinimum", "exclusiveMaximum"} {
		if _, legacy := obj[keyword].(bool); legacy {
			return fmt.Errorf("cannot export OpenAPI 3.0 boolean %s as JSON Schema Draft 2020-12", keyword)
		}
	}
	for _, keyword := range schemaExportNonNullKeywords {
		if value, exists := obj[keyword]; exists && value == nil {
			return fmt.Errorf("%s must not be null", keyword)
		}
	}
	if types, ok := obj["type"].([]any); ok && len(types) == 0 {
		return errors.New("type must not be an empty array")
	}
	if deps, ok := obj["dependentRequired"].(map[string]any); ok {
		for _, name := range slices.Sorted(maps.Keys(deps)) {
			if deps[name] == nil {
				return fmt.Errorf("dependentRequired entry %q must not be null", name)
			}
		}
	}
	if value, exists := obj["$ref"]; exists {
		ref, ok := value.(string)
		if !ok {
			return errors.New("$ref must be a string")
		}
		ptr, err := b.pointer(ref)
		if err != nil {
			return err
		}
		obj["$ref"] = ptr
	}
	// Snapshot child locations before discovering more components. The
	// traversal records only schema-valued locations, never annotations.
	type childSchema struct {
		node any
		path string
	}
	var children []childSchema
	for _, key := range schemaExportMapKeywords {
		if value, exists := obj[key]; exists {
			m, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("%s must be an object of schemas", key)
			}
			for _, name := range slices.Sorted(maps.Keys(m)) {
				children = append(children, childSchema{m[name], path + "/" + key + "/" + escapeRefString(name)})
			}
		}
	}
	for _, key := range schemaExportListKeywords {
		if value, exists := obj[key]; exists {
			list, ok := value.([]any)
			if !ok || len(list) == 0 {
				return fmt.Errorf("%s must be a non-empty array of schemas", key)
			}
			for i, child := range list {
				children = append(children, childSchema{child, path + "/" + key + "/" + strconv.Itoa(i)})
			}
		}
	}
	for _, key := range schemaExportSingleKeywords {
		if child, ok := obj[key]; ok {
			children = append(children, childSchema{child, path + "/" + key})
		}
	}
	for _, child := range children {
		if err := b.rewrite(child.node, child.path, false); err != nil {
			return err
		}
	}
	return nil
}
