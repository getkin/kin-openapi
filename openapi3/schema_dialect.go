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

// inheritDialect sets the dialect that the schema has when it declares none.
func (schema *Schema) inheritDialect(dialect string) {
	schema.inheritedDialect = ""
	if schema.SchemaDialect == "" {
		schema.inheritedDialect = dialect
	}
}
