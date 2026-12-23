package openapi3

import "cmp"

// Dialect returns the URI of the JSON Schema dialect the schema is written
// in: its own $schema, or else that of the schema it is written inside, or
// else the jsonSchemaDialect of its document. It is empty when none of them
// names one, and the schema is then in the Schema Object dialect of its
// document's OpenAPI version.
//
// A schema reached through a $ref is in the dialect of the place it is
// written at, not of the place that refers to it. The keywords written next
// to a $ref in OpenAPI 3.1 become an allOf entry of the referring value, and
// that entry is in the dialect of the referring place.
//
// The enclosing schema and the document are known to a schema that a Loader
// resolved. For any other schema, Dialect returns the schema's own $schema.
func (schema *Schema) Dialect() string {
	return cmp.Or(schema.SchemaDialect, schema.inheritedDialect)
}

// inheritDialect records the dialect of the place the schema is written at.
// The schema is in it unless it has a $schema of its own.
func (schema *Schema) inheritDialect(dialect string) {
	schema.inheritedDialect = dialect
}

// inheritDialect sets the dialect of the schema at this place in the
// document: the inline schema, or the keywords next to a $ref. The schema a
// $ref points to keeps the dialect of the place it is written at.
func (ref *SchemaRef) inheritDialect(dialect string) {
	schema := ref.Value
	if ref.Ref != "" {
		schema = ref.sibling
	}
	if schema != nil {
		schema.inheritDialect(dialect)
	}
}
