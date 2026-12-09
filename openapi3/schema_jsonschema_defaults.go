package openapi3

import (
	"maps"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// setDefaults gives the absent properties of a value that validated the defaults its schema
// declares, as visitJSON does for OpenAPI 3.0, and reports whether it set any. A property that is
// present and null keeps its value: from OpenAPI 3.1 on, null is a value a schema may allow.
//
// It walks the compiled schema that validated the value, and picks the oneOf and anyOf members
// and the then or else schema that the value as sent matches, before setting anything, so a
// default cannot change which of them applies.
func (v *jsonSchemaValidator) setDefaults(settings *schemaValidationSettings, value any) []insertion {
	d := &defaulter{settings: settings}
	d.plan(v.schema, value, nil, false)
	var set []insertion
	for _, ins := range d.insertions {
		if _, present := ins.into[ins.key]; !present {
			ins.into[ins.key] = ins.value
			set = append(set, ins)
		}
	}
	return set
}

type insertion struct {
	into  map[string]any
	key   string
	value any
}

type defaulter struct {
	settings   *schemaValidationSettings
	insertions []insertion
}

// plan records, in the order visitJSON would set them, the defaults value lacks. chain holds the
// schemas already applied to value, and within a default's content every schema that led to
// it, so a schema whose default refers back to itself ends instead of recursing forever.
func (d *defaulter) plan(schema *jsonschema.Schema, value any, chain []*jsonschema.Schema, inDefault bool) {
	if schema == nil || slices.Contains(chain, schema) {
		return
	}
	chain = append(chain, schema)
	var childChain []*jsonschema.Schema
	if inDefault {
		childChain = chain
	}

	d.plan(schema.Ref, value, chain, inDefault)
	for _, branch := range schema.OneOf {
		if branch.Validate(value) == nil {
			d.plan(branch, value, chain, inDefault)
			break
		}
	}
	for _, branch := range schema.AnyOf {
		if branch.Validate(value) == nil {
			d.plan(branch, value, chain, inDefault)
			break
		}
	}
	for _, branch := range schema.AllOf {
		d.plan(branch, value, chain, inDefault)
	}
	if schema.If != nil && (schema.Then != nil || schema.Else != nil) {
		if schema.If.Validate(value) == nil {
			d.plan(schema.Then, value, chain, inDefault)
		} else {
			d.plan(schema.Else, value, chain, inDefault)
		}
	}

	switch value := value.(type) {
	case map[string]any:
		for _, name := range componentNames(schema.DependentSchemas) {
			if _, present := value[name]; present {
				d.plan(schema.DependentSchemas[name], value, chain, inDefault)
			}
		}
		for _, name := range componentNames(schema.Properties) {
			prop := schema.Properties[name]
			if item, present := value[name]; present {
				d.plan(prop, item, childChain, inDefault)
				continue
			}
			dflt := defaultOf(prop)
			if dflt == nil || d.skips(prop) {
				continue
			}
			copied := deepCopyJSONValue(*dflt)
			d.plan(prop, copied, chain, true)
			d.insertions = append(d.insertions, insertion{into: value, key: name, value: copied})
		}
		patterns := slices.SortedFunc(maps.Keys(schema.PatternProperties), func(a, b jsonschema.Regexp) int {
			return strings.Compare(a.String(), b.String())
		})
		for name, item := range value {
			if _, declared := schema.Properties[name]; declared {
				continue
			}
			matched := false
			for _, pattern := range patterns {
				if pattern.MatchString(name) {
					matched = true
					d.plan(schema.PatternProperties[pattern], item, childChain, inDefault)
				}
			}
			if additional, ok := schema.AdditionalProperties.(*jsonschema.Schema); ok && !matched {
				d.plan(additional, item, childChain, inDefault)
			}
		}
	case []any:
		for i, item := range value {
			if i < len(schema.PrefixItems) {
				d.plan(schema.PrefixItems[i], item, childChain, inDefault)
			} else {
				d.plan(schema.Items2020, item, childChain, inDefault)
			}
		}
	}
}

// defaultOf is the default of schema, or of the schema its $ref leads to.
func defaultOf(schema *jsonschema.Schema) *any {
	for ; schema != nil; schema = schema.Ref {
		if schema.Default != nil {
			return schema.Default
		}
	}
	return nil
}

func (d *defaulter) skips(prop *jsonschema.Schema) bool {
	for ; prop != nil; prop = prop.Ref {
		if (d.settings.asreq && prop.ReadOnly && !d.settings.readOnlyValidationDisabled) ||
			(d.settings.asrep && prop.WriteOnly && !d.settings.writeOnlyValidationDisabled) {
			return true
		}
	}
	return false
}
