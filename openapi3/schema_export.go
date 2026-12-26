package openapi3

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/go-openapi/jsonpointer"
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
// Only references to components in that document are bundled. Other
// references, nested resources with their own $id, $dynamicRef, and dialects
// other than Draft 2020-12 and the OpenAPI dialect are not supported. Legacy
// nullable: true and boolean exclusiveMinimum/exclusiveMaximum are rejected.
func (sr *SchemaRef) ToJSONSchema(components Schemas) (json.RawMessage, error) {
	root, err := schemaExportValue(sr)
	if err != nil {
		return nil, err
	}
	object, ok := root.(map[string]any)
	if !ok {
		return json.Marshal(root) // boolean schemas have no keywords
	}
	defs, _ := object["$defs"].(map[string]any)
	if defs == nil {
		defs = make(map[string]any)
	}
	b := schemaExport{components: components, names: make(map[string]string), defs: defs, rootAnchors: make(map[string]bool)}
	for name, component := range components {
		if component == sr {
			b.names[name] = ""
		}
	}
	if err := b.rewrite(object, true); err != nil {
		return nil, err
	}
	b.copying = true
	for i := 0; i < len(b.targets); i++ {
		name := b.targets[i]
		// Read the component as written. A loader's resolved Value can
		// represent the target and its $ref siblings as an allOf, which
		// changes the scope of unevaluatedProperties when exported.
		node, err := schemaExportValue(components[name])
		if err != nil {
			return nil, err
		}
		if err = b.rewrite(node, false); err != nil {
			return nil, err
		}
		defs[b.names[name]] = node
	}
	object["$schema"] = jsonSchema2020URL
	if len(defs) != 0 {
		object["$defs"] = defs
	}
	for _, path := range b.nested {
		if p, err := jsonpointer.New(path); err == nil {
			if value, _, err := p.Get(object); err == nil {
				switch value.(type) {
				case bool, map[string]any:
					continue
				}
			}
		}
		return nil, fmt.Errorf("reference does not point to an exported schema: #%s", path)
	}
	return json.Marshal(object)
}

func schemaExportValue(ref *SchemaRef) (any, error) {
	if ref == nil || (ref.Value == nil && ref.Ref == "") {
		return nil, errors.New("an OpenAPI schema is required")
	}
	for _, s := range []*Schema{ref.Value, ref.sibling} {
		if s == nil {
			continue
		}
		if d := s.Dialect(); d != "" && d != jsonSchema2020URL && !isOASDialect(d) {
			return nil, fmt.Errorf("cannot export JSON Schema dialect %q as Draft 2020-12", d)
		}
	}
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
	if ref == nil {
		return nil, nil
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
)

type schemaExport struct {
	components  Schemas
	names       map[string]string // empty for the root; otherwise the allocated $defs key
	defs        map[string]any
	targets     []string
	nested      []string
	rootAnchors map[string]bool
	copying     bool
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
func (b *schemaExport) rewrite(node any, root bool) error {
	obj, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	if _, ok := obj["$id"]; ok && !root {
		return errors.New("cannot relocate a nested schema resource with $id")
	}
	if _, ok := obj["$dynamicRef"]; ok {
		return errors.New("cannot relocate a schema with $dynamicRef")
	}
	// An inline root can reference its enclosing component. Its subtree
	// then occurs in both places, but an anchor belongs to the resource
	// only once. All exported references use pointers rather than anchors.
	for _, keyword := range []string{"$anchor", "$dynamicAnchor"} {
		if name, ok := obj[keyword].(string); ok {
			if !b.copying {
				b.rootAnchors[name] = true
			} else if b.rootAnchors[name] {
				delete(obj, keyword)
			}
		}
	}
	if d, ok := obj["$schema"].(string); ok {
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
	if ref, ok := obj["$ref"].(string); ok {
		ptr, err := b.pointer(ref)
		if err != nil {
			return err
		}
		obj["$ref"] = ptr
	}
	var children []any
	for _, key := range schemaExportMapKeywords {
		m, _ := obj[key].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(m)) {
			children = append(children, m[name])
		}
	}
	for _, key := range schemaExportListKeywords {
		list, _ := obj[key].([]any)
		children = append(children, list...)
	}
	for _, key := range schemaExportSingleKeywords {
		if child, ok := obj[key]; ok {
			children = append(children, child)
		}
	}
	for _, child := range children {
		if err := b.rewrite(child, false); err != nil {
			return err
		}
	}
	return nil
}
