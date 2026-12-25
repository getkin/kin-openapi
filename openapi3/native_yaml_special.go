package openapi3

// UnmarshalYAML for the maplike collections, whose entries are components
// rather than declared fields, and for the union-typed values.

import (
	"reflect"
	"strings"

	"go.yaml.in/yaml/v4"
)

// unmarshalMaplikeYAML decodes a mapping whose x- keys are extensions and whose
// remaining entries are components, stamping each entry's origin from the key
// that heads it.
func unmarshalMaplikeYAML[V any](node *yaml.Node, ext *map[string]any, out *map[string]*V) error {
	if node.Kind != yaml.MappingNode {
		return node.Decode(out)
	}
	*ext = make(map[string]any)
	*out = make(map[string]*V, len(node.Content)/2)
	for _, kv := range mappingPairs(node) {
		k, v := kv[0].Value, kv[1]
		if strings.HasPrefix(k, "x-") {
			a, err := decodeAny(v)
			if err != nil {
				return err
			}
			(*ext)[k] = a
			continue
		}
		var vv V
		if err := v.Decode(&vv); err != nil {
			return err
		}
		(*out)[k] = &vv
		// The key node is in hand here, so no reflection is needed to find it.
		setOriginKey(reflect.ValueOf(&vv), kv[0], kv[1], nativeOriginFile())
	}
	return nil
}

func (responses *Responses) UnmarshalYAML(node *yaml.Node) error {
	var x Responses
	if err := unmarshalMaplikeYAML(node, &x.Extensions, &x.m); err != nil {
		return err
	}
	*responses = x
	return nil
}

func (callback *Callback) UnmarshalYAML(node *yaml.Node) error {
	var x Callback
	if err := unmarshalMaplikeYAML(node, &x.Extensions, &x.m); err != nil {
		return err
	}
	*callback = x
	return nil
}

func (paths *Paths) UnmarshalYAML(node *yaml.Node) error {
	var x Paths
	if err := unmarshalMaplikeYAML(node, &x.Extensions, &x.m); err != nil {
		return err
	}
	*paths = x
	return nil
}

// Header embeds Parameter and carries no fields of its own.
func (header *Header) UnmarshalYAML(node *yaml.Node) error {
	return header.Parameter.UnmarshalYAML(node)
}

// Types is a string or a list of strings. Swagger 2 and OpenAPI 3.0 documents
// always write `type` as a scalar, so the single-string case is what decoding
// such a document into openapi2.T or openapi3.T relies on.
func (types *Types) UnmarshalYAML(node *yaml.Node) error {
	// One type, which is how nearly every schema writes it. Asking for a list
	// first makes the decoder build an error per schema only to discard it,
	// which was 15% of the objects a load allocated. A null is left to the
	// list below, where it decodes to no types rather than to one empty name.
	if node.Kind == yaml.ScalarNode && node.Tag != nullTag {
		var s string
		if err := node.Decode(&s); err != nil {
			return err
		}
		*types = []string{s}
		return nil
	}

	var list []string
	if err := node.Decode(&list); err != nil {
		var s string
		if err := node.Decode(&s); err != nil {
			return err
		}
		list = []string{s}
	}
	*types = list
	return nil
}

// BoolSchema is `true`/`false` or a schema.
func (bs *BoolSchema) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		if node.Tag == nullTag {
			return nil
		}
		var b bool
		if err := node.Decode(&b); err == nil {
			bs.Has = &b
			return nil
		}
	}
	var sr SchemaRef
	if err := node.Decode(&sr); err != nil {
		return err
	}
	bs.Schema = &sr
	return nil
}

// Schema is `true`/`false` or a mapping. JSON Schema 2020-12, which OpenAPI 3.1
// adopts, allows a boolean wherever a schema is expected.
//
// The mapping branch is what the generator emits for the other declared-field
// types; only the scalar case is particular to Schema.
func (schema *Schema) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!bool" {
		var b bool
		if err := node.Decode(&b); err != nil {
			return err
		}
		schema.Always, schema.Origin = &b, originFromNode(node, nativeOriginFile())
		return nil
	}

	type bis Schema
	ext, err := decodeMapping[Schema](node, (*bis)(schema))
	if err != nil {
		return err
	}
	schema.Extensions, schema.Origin = ext, originFromNode(node, nativeOriginFile())
	if schema.Const == nil && mappingValue(node, "const") != nil {
		schema.Const = new(any) // const: null
	}
	setChildOriginKeys(node, schema, nativeOriginFile())
	return nil
}

// ExclusiveBound is a bool in OAS 3.0, where it modifies minimum/maximum, or a
// number in 3.1, where it is the bound itself.
func (eb *ExclusiveBound) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.Tag == nullTag {
		return nil
	}
	var b bool
	if err := node.Decode(&b); err == nil {
		eb.Bool = &b
		return nil
	}
	var f float64
	if err := node.Decode(&f); err != nil {
		return err
	}
	eb.Value = &f
	return nil
}

// Operation distinguishes an omitted responses from an explicitly null one:
// the first is allowed in OAS 3.1 and later, the second never is. A null node
// decodes to an empty Responses, which is indistinguishable from `{}` without
// the flag.
func (operation *Operation) UnmarshalYAML(node *yaml.Node) error {
	type bis Operation
	ext, err := decodeMapping[Operation](node, (*bis)(operation))
	if err != nil {
		return err
	}
	operation.Extensions, operation.Origin = ext, originFromNode(node, nativeOriginFile())
	if v := mappingValue(node, "responses"); v != nil && v.Tag == nullTag {
		operation.Responses = &Responses{explicitlyNull: true}
	}
	setChildOriginKeys(node, operation, nativeOriginFile())
	return nil
}

// T is the document root, so no parent stamps its Origin.Key. It takes its own
// first key instead, the same rule a sequence item follows.
func (doc *T) UnmarshalYAML(node *yaml.Node) error {
	type bis T
	ext, err := decodeMapping[T](node, (*bis)(doc))
	if err != nil {
		return err
	}
	doc.Extensions = ext
	doc.Origin = originFromNode(node, nativeOriginFile())
	if doc.Origin != nil && node.Kind == yaml.MappingNode && len(node.Content) > 0 {
		first := node.Content[0]
		doc.Origin.Key = &Location{
			File:   nativeOriginFile(),
			Line:   first.Line,
			Column: first.Column,
			Name:   first.Value,
		}
	}
	setChildOriginKeys(node, doc, nativeOriginFile())
	return nil
}

// UnmarshalYAML sets SecurityRequirement from node.
//
// A scheme's scopes are a list of strings, and decoding one directly drops a
// null from it rather than keeping its place, which is what stringList is for.
func (sr *SecurityRequirement) UnmarshalYAML(node *yaml.Node) error {
	type bis SecurityRequirement
	if err := node.Decode((*bis)(sr)); err != nil {
		return err
	}
	if node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	for _, kv := range mappingPairs(node) {
		scopes, ok, err := stringList(kv[1], kv[0].Value)
		if err != nil {
			return err
		}
		if ok {
			(*sr)[kv[0].Value] = scopes
		}
	}
	return nil
}
