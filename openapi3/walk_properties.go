package openapi3

import (
	"maps"
	"slices"
)

// PropertyVisit is one property visited by WalkProperties.
type PropertyVisit struct {
	// Name is the name of the property.
	Name string
	// Parent is the schema that declares the property, so that a callback
	// can tell, for example, whether the property is required.
	Parent *Schema
	// Property is non-nil and Property.Value is non-nil. The callback may
	// modify Property.Value in place.
	Property *SchemaRef
}

// WalkPropertiesFunc is called once for each property visited by
// WalkProperties.
//
// jsonPointer is the RFC 6901 JSON Pointer of the property within the
// document, e.g. "/components/schemas/Pet/properties/tag".
//
// Returning a non-nil error aborts the walk and is returned by
// WalkProperties.
type WalkPropertiesFunc func(jsonPointer string, visit PropertyVisit) error

// WalkProperties visits every property of every schema that WalkSchemas
// visits, invoking fn for each. A schema is visited once, so each of its
// properties is visited once, at the first position of the schema, and
// components are visited first. Properties are visited in sorted order of
// their names.
//
// A property whose schema is a $ref is visited at the property, with
// Property.Ref set: two properties that reference the same schema are two
// visits.
func (doc *T) WalkProperties(fn WalkPropertiesFunc) error {
	return doc.WalkSchemas(func(jsonPointer string, schema *SchemaRef) error {
		properties := schema.Value.Properties
		for _, name := range slices.Sorted(maps.Keys(properties)) {
			property := properties[name]
			if property == nil || property.Value == nil {
				continue
			}
			visit := PropertyVisit{Name: name, Parent: schema.Value, Property: property}
			if err := fn(jsonPointer+"/properties/"+escapeRefString(name), visit); err != nil {
				return err
			}
		}
		return nil
	})
}
