package openapi3

import (
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const jsonSchemaCompilationURL = "https://example.com/schema.json"

type unsupportedJSONSchemaDialectError struct {
	dialect string
}

func (e unsupportedJSONSchemaDialectError) Error() string {
	return fmt.Sprintf("unsupported json schema dialect %q", e.dialect)
}

func isUnsupportedJSONSchemaDialectError(err error) bool {
	_, ok := err.(unsupportedJSONSchemaDialectError)
	return ok
}

// schemaDialectDraft maps the dialect a schema is written in to the draft
// used to compile it. An empty dialect, or an OAS dialect, is JSON Schema
// 2020-12. Any other non-empty URI that is not a supported draft is an error.
func schemaDialectDraft(dialect string) (*jsonschema.Draft, error) {
	if dialect == "" || isOASDialect(strings.TrimSuffix(dialect, "#")) {
		return jsonschema.Draft2020, nil
	}
	switch strings.TrimSuffix(dialect, "#") {
	case "http://json-schema.org/schema",
		"https://json-schema.org/schema",
		"http://json-schema.org/draft/2020-12/schema",
		"https://json-schema.org/draft/2020-12/schema":
		return jsonschema.Draft2020, nil
	case "http://json-schema.org/draft/2019-09/schema",
		"https://json-schema.org/draft/2019-09/schema":
		return jsonschema.Draft2019, nil
	case "http://json-schema.org/draft-07/schema",
		"https://json-schema.org/draft-07/schema":
		return jsonschema.Draft7, nil
	case "http://json-schema.org/draft-06/schema",
		"https://json-schema.org/draft-06/schema":
		return jsonschema.Draft6, nil
	case "http://json-schema.org/draft-04/schema",
		"https://json-schema.org/draft-04/schema":
		return jsonschema.Draft4, nil
	default:
		return nil, unsupportedJSONSchemaDialectError{dialect: dialect}
	}
}

func compiledSchemaDraft(schema *Schema) (*jsonschema.Draft, error) {
	if schema == nil {
		return jsonschema.Draft2020, nil
	}
	if err := classifyCompiledSchemaDialects(schema); err != nil {
		return nil, err
	}
	return schemaDialectDraft(schema.Dialect())
}

func classifyCompiledSchemaDialects(schema *Schema) error {
	return NewSchemaRef("", schema).WalkSubtree(func(_ string, ref *SchemaRef) error {
		if ref == nil || ref.Value == nil {
			return nil
		}
		_, err := schemaDialectDraft(ref.Value.Dialect())
		return err
	})
}

func schemaUsesNonDefaultDialect(schema *Schema) (bool, error) {
	if schema == nil {
		return false, nil
	}
	nonDefault := false
	err := NewSchemaRef("", schema).WalkSubtree(func(_ string, ref *SchemaRef) error {
		if ref == nil || ref.Value == nil {
			return nil
		}
		draft, err := schemaDialectDraft(ref.Value.Dialect())
		if err != nil {
			return err
		}
		if draft != jsonschema.Draft2020 {
			nonDefault = true
			return errJSONSchema2020FeatureFound
		}
		return nil
	})
	if err != nil && err != errJSONSchema2020FeatureFound {
		return false, err
	}
	return nonDefault, nil
}

func compilationResourceIDKey(schema *Schema) string {
	draft, err := schemaDialectDraft(schema.Dialect())
	if err == nil && draft == jsonschema.Draft4 {
		return "id"
	}
	return "$id"
}

func compilationSchemaURI(schema *Schema) string {
	dialect := schema.Dialect()
	if dialect == "" {
		return jsonSchema2020URL
	}
	return dialect
}

func ensureCompilationSchemaKeyword(obj map[string]any, schema *Schema) {
	if obj == nil || schema == nil {
		return
	}
	if _, exists := obj["$schema"]; exists {
		return
	}
	obj["$schema"] = compilationSchemaURI(schema)
}

func injectCompilationDialects(schema *Schema, schemaDocument any, defs map[string]*Schema) {
	schemaMap, _ := schemaDocument.(map[string]any)
	if schemaMap == nil || schema == nil {
		return
	}
	if schema.Dialect() != "" {
		ensureCompilationSchemaKeyword(schemaMap, schema)
	}
	injectNestedResourceDialects(schema, schemaMap)

	if len(defs) == 0 {
		return
	}
	defsJSON, _ := schemaMap["$defs"].(map[string]any)
	if defsJSON == nil {
		return
	}
	for id, target := range defs {
		copyJSON, _ := defsJSON[id].(map[string]any)
		if copyJSON == nil || target == nil {
			continue
		}
		idKey := compilationResourceIDKey(target)
		if _, hasID := copyJSON[idKey]; !hasID {
			copyJSON[idKey] = jsonSchemaCompilationURL + "/defs/" + id
		}
		ensureCompilationSchemaKeyword(copyJSON, target)
		injectNestedResourceDialects(target, copyJSON)
	}
}

func injectNestedResourceDialects(schema *Schema, node any) {
	obj, _ := node.(map[string]any)
	if schema == nil || obj == nil {
		return
	}
	if schema.SchemaID != "" {
		ensureCompilationSchemaKeyword(obj, schema)
	}
	injectNestedResourceDialectsRef(schema.Items, obj["items"])
	if schema.AdditionalProperties.Schema != nil {
		injectNestedResourceDialectsRef(schema.AdditionalProperties.Schema, obj["additionalProperties"])
	}
	injectNestedResourceDialectsRef(schema.Not, obj["not"])
	injectNestedResourceDialectsRef(schema.Contains, obj["contains"])
	injectNestedResourceDialectsRef(schema.PropertyNames, obj["propertyNames"])
	injectNestedResourceDialectsRef(schema.If, obj["if"])
	injectNestedResourceDialectsRef(schema.Then, obj["then"])
	injectNestedResourceDialectsRef(schema.Else, obj["else"])
	injectNestedResourceDialectsRef(schema.ContentSchema, obj["contentSchema"])
	if schema.UnevaluatedItems.Schema != nil {
		injectNestedResourceDialectsRef(schema.UnevaluatedItems.Schema, obj["unevaluatedItems"])
	}
	if schema.UnevaluatedProperties.Schema != nil {
		injectNestedResourceDialectsRef(schema.UnevaluatedProperties.Schema, obj["unevaluatedProperties"])
	}
	injectNestedResourceDialectsMap(schema.Properties, obj["properties"])
	injectNestedResourceDialectsMap(schema.PatternProperties, obj["patternProperties"])
	injectNestedResourceDialectsMap(schema.DependentSchemas, obj["dependentSchemas"])
	injectNestedResourceDialectsMap(schema.Defs, obj["$defs"])
	injectNestedResourceDialectsList(schema.PrefixItems, obj["prefixItems"])
	injectNestedResourceDialectsList(schema.AllOf, obj["allOf"])
	injectNestedResourceDialectsList(schema.AnyOf, obj["anyOf"])
	injectNestedResourceDialectsList(schema.OneOf, obj["oneOf"])
}

func injectNestedResourceDialectsRef(ref *SchemaRef, node any) {
	if ref == nil || ref.Value == nil || ref.Ref != "" {
		return
	}
	injectNestedResourceDialects(ref.Value, node)
}

func injectNestedResourceDialectsMap(schemas Schemas, node any) {
	obj, _ := node.(map[string]any)
	if obj == nil {
		return
	}
	for name, ref := range schemas {
		injectNestedResourceDialectsRef(ref, obj[name])
	}
}

func injectNestedResourceDialectsList(refs SchemaRefs, node any) {
	list, _ := node.([]any)
	if list == nil {
		return
	}
	for i, ref := range refs {
		if i >= len(list) {
			return
		}
		injectNestedResourceDialectsRef(ref, list[i])
	}
}
