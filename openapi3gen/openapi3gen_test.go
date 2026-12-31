package openapi3gen_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3gen"
)

func ExampleGenerator_SchemaRefs() {
	type SomeOtherType string
	type Embedded struct {
		Z string `json:"z"`
	}
	type Embedded2 struct {
		A string `json:"a"`
	}
	type EmbeddedNonStruct string
	type EmbeddedNonStructPtr string
	type Embedded3 struct {
		EmbeddedNonStruct
		*EmbeddedNonStructPtr
	}
	type SomeStruct struct {
		Bool    bool                      `json:"bool"`
		Int     int                       `json:"int"`
		Int64   int64                     `json:"int64"`
		Float64 float64                   `json:"float64"`
		String  string                    `json:"string"`
		Bytes   []byte                    `json:"bytes"`
		JSON    json.RawMessage           `json:"json"`
		Time    time.Time                 `json:"time"`
		Slice   []SomeOtherType           `json:"slice"`
		Map     map[string]*SomeOtherType `json:"map"`

		Struct struct {
			X string `json:"x"`
		} `json:"struct"`

		EmptyStruct struct {
			Y string
		} `json:"structWithoutFields"`

		Embedded `json:"embedded"`

		Embedded2

		Embedded3 `json:"embedded3"`

		Ptr *SomeOtherType `json:"ptr"`
	}

	g := openapi3gen.NewGenerator()
	schemaRef, err := g.NewSchemaRefForValue(&SomeStruct{}, nil)
	if err != nil {
		panic(err)
	}

	fmt.Printf("g.SchemaRefs: %d\n", len(g.SchemaRefs))
	var data []byte
	if data, err = json.MarshalIndent(&schemaRef, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf("schemaRef: %s\n", data)
	// Output:
	// g.SchemaRefs: 17
	// schemaRef: {
	//   "properties": {
	//     "a": {
	//       "type": "string"
	//     },
	//     "bool": {
	//       "type": "boolean"
	//     },
	//     "bytes": {
	//       "format": "byte",
	//       "type": "string"
	//     },
	//     "embedded": {
	//       "properties": {
	//         "z": {
	//           "type": "string"
	//         }
	//       },
	//       "type": "object"
	//     },
	//     "embedded3": {},
	//     "float64": {
	//       "format": "double",
	//       "type": "number"
	//     },
	//     "int": {
	//       "type": "integer"
	//     },
	//     "int64": {
	//       "format": "int64",
	//       "type": "integer"
	//     },
	//     "json": {},
	//     "map": {
	//       "additionalProperties": {
	//         "nullable": true,
	//         "type": "string"
	//       },
	//       "type": "object"
	//     },
	//     "ptr": {
	//       "nullable": true,
	//       "type": "string"
	//     },
	//     "slice": {
	//       "items": {
	//         "type": "string"
	//       },
	//       "type": "array"
	//     },
	//     "string": {
	//       "type": "string"
	//     },
	//     "struct": {
	//       "properties": {
	//         "x": {
	//           "type": "string"
	//         }
	//       },
	//       "type": "object"
	//     },
	//     "structWithoutFields": {},
	//     "time": {
	//       "format": "date-time",
	//       "type": "string"
	//     }
	//   },
	//   "type": "object"
	// }
}

func ExampleThrowErrorOnCycle() {
	type CyclicType0 struct {
		CyclicField *struct {
			CyclicField *CyclicType0 `json:"b"`
		} `json:"a"`
	}

	schemas := make(openapi3.Schemas)
	schemaRef, err := openapi3gen.NewSchemaRefForValue(&CyclicType0{}, schemas, openapi3gen.ThrowErrorOnCycle())
	if schemaRef != nil || err == nil {
		panic(`With option ThrowErrorOnCycle, an error is returned when a schema reference cycle is found`)
	}
	if _, ok := err.(*openapi3gen.CycleError); !ok {
		panic(`With option ThrowErrorOnCycle, an error of type CycleError is returned`)
	}
	if len(schemas) != 0 {
		panic(`No references should have been collected at this point`)
	}

	if schemaRef, err = openapi3gen.NewSchemaRefForValue(&CyclicType0{}, schemas); err != nil {
		panic(err)
	}

	var data []byte
	if data, err = json.MarshalIndent(schemaRef, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf("schemaRef: %s\n", data)
	if data, err = json.MarshalIndent(schemas, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf("schemas: %s\n", data)
	// Output:
	// schemaRef: {
	//   "properties": {
	//     "a": {
	//       "nullable": true,
	//       "properties": {
	//         "b": {
	//           "$ref": "#/components/schemas/CyclicType0"
	//         }
	//       },
	//       "type": "object"
	//     }
	//   },
	//   "type": "object"
	// }
	// schemas: {
	//   "CyclicType0": {
	//     "properties": {
	//       "a": {
	//         "nullable": true,
	//         "properties": {
	//           "b": {
	//             "$ref": "#/components/schemas/CyclicType0"
	//           }
	//         },
	//         "type": "object"
	//       }
	//     },
	//     "type": "object"
	//   }
	// }
}

func TestExportedNonTagged(t *testing.T) {
	t.Parallel()

	type Bla struct {
		A          string
		Another    string `json:"another"`
		yetAnother string //nolint:unused // unused because unexported
		EvenAYaml  string `yaml:"even_a_yaml"`
	}

	schemaRef, err := openapi3gen.NewSchemaRefForValue(&Bla{}, nil, openapi3gen.UseAllExportedFields())
	require.NoError(t, err)
	require.Equal(t, &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type: &openapi3.Types{"object"},
		Properties: map[string]*openapi3.SchemaRef{
			"A":           {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
			"another":     {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
			"even_a_yaml": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
		}}}, schemaRef)
}

func ExampleUseAllExportedFields() {
	type UnsignedIntStruct struct {
		UnsignedInt uint `json:"uint"`
	}

	schemaRef, err := openapi3gen.NewSchemaRefForValue(&UnsignedIntStruct{}, nil, openapi3gen.UseAllExportedFields())
	if err != nil {
		panic(err)
	}

	var data []byte
	if data, err = json.MarshalIndent(schemaRef, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf("schemaRef: %s\n", data)
	// Output:
	// schemaRef: {
	//   "properties": {
	//     "uint": {
	//       "minimum": 0,
	//       "type": "integer"
	//     }
	//   },
	//   "type": "object"
	// }
}

func ExampleGenerator_GenerateSchemaRef() {
	type EmbeddedStruct struct {
		ID string
	}

	type ContainerStruct struct {
		Name string
		EmbeddedStruct
	}

	generator := openapi3gen.NewGenerator(openapi3gen.UseAllExportedFields())

	schemaRef, err := generator.GenerateSchemaRef(reflect.TypeFor[*ContainerStruct]())
	if err != nil {
		panic(err)
	}

	var data []byte
	if data, err = json.MarshalIndent(schemaRef.Value.Properties["Name"].Value, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf(`schemaRef.Value.Properties["Name"].Value: %s`, data)
	fmt.Println()
	if data, err = json.MarshalIndent(schemaRef.Value.Properties["ID"].Value, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf(`schemaRef.Value.Properties["ID"].Value: %s`, data)
	fmt.Println()
	// Output:
	// schemaRef.Value.Properties["Name"].Value: {
	//   "type": "string"
	// }
	// schemaRef.Value.Properties["ID"].Value: {
	//   "type": "string"
	// }
}

func TestEmbeddedPointerStructs(t *testing.T) {
	t.Parallel()

	type EmbeddedStruct struct {
		ID string
	}

	type ContainerStruct struct {
		Name string
		*EmbeddedStruct
	}

	generator := openapi3gen.NewGenerator(openapi3gen.UseAllExportedFields())

	schemaRef, err := generator.GenerateSchemaRef(reflect.TypeFor[*ContainerStruct]())
	require.NoError(t, err)

	var ok bool
	_, ok = schemaRef.Value.Properties["Name"]
	require.Equal(t, true, ok)

	_, ok = schemaRef.Value.Properties["ID"]
	require.Equal(t, true, ok)
}

func TestEmbeddedStructsWithNamelessJSONTag(t *testing.T) {
	t.Parallel()

	type NestedStruct struct {
		Field1 string `json:"field1"`
		Field2 string `json:"field2"`
	}

	type PointerContainerStruct struct {
		*NestedStruct `json:",omitempty"`
	}

	type ValueContainerStruct struct {
		NestedStruct `json:",omitempty"`
	}

	generator := openapi3gen.NewGenerator(openapi3gen.UseAllExportedFields())
	for _, typ := range []reflect.Type{
		reflect.TypeFor[*PointerContainerStruct](),
		reflect.TypeFor[*ValueContainerStruct](),
	} {
		schemaRef, err := generator.GenerateSchemaRef(typ)
		require.NoError(t, err)
		require.Contains(t, schemaRef.Value.Properties, "field1")
		require.Contains(t, schemaRef.Value.Properties, "field2")
		require.NotContains(t, schemaRef.Value.Properties, "NestedStruct")
	}
}

// See: https://github.com/getkin/kin-openapi/issues/500
func TestEmbeddedPointerStructsWithSchemaCustomizer(t *testing.T) {
	t.Parallel()

	type EmbeddedStruct struct {
		ID string
	}

	type ContainerStruct struct {
		Name string
		*EmbeddedStruct
	}

	customizerFn := func(name string, t reflect.Type, tag reflect.StructTag, schema *openapi3.Schema) error {
		return nil
	}
	customizerOpt := openapi3gen.SchemaCustomizer(customizerFn)

	generator := openapi3gen.NewGenerator(openapi3gen.UseAllExportedFields(), customizerOpt)

	schemaRef, err := generator.GenerateSchemaRef(reflect.TypeFor[*ContainerStruct]())
	require.NoError(t, err)

	var ok bool
	_, ok = schemaRef.Value.Properties["Name"]
	require.Equal(t, true, ok)

	_, ok = schemaRef.Value.Properties["ID"]
	require.Equal(t, true, ok)
}

func TestCyclicReferences(t *testing.T) {
	t.Parallel()

	type ObjectDiff struct {
		FieldCycle *ObjectDiff
		SliceCycle []*ObjectDiff
		MapCycle   map[*ObjectDiff]*ObjectDiff
	}

	generator := openapi3gen.NewGenerator(openapi3gen.UseAllExportedFields())

	schemaRef, err := generator.GenerateSchemaRef(reflect.TypeFor[*ObjectDiff]())
	require.NoError(t, err)

	require.NotNil(t, schemaRef.Value.Properties["FieldCycle"])
	require.Equal(t, "#/components/schemas/ObjectDiff", schemaRef.Value.Properties["FieldCycle"].Ref)

	require.NotNil(t, schemaRef.Value.Properties["SliceCycle"])
	require.Equal(t, &openapi3.Types{"array"}, schemaRef.Value.Properties["SliceCycle"].Value.Type)
	require.Equal(t, "#/components/schemas/ObjectDiff", schemaRef.Value.Properties["SliceCycle"].Value.Items.Ref)

	require.NotNil(t, schemaRef.Value.Properties["MapCycle"])
	require.Equal(t, &openapi3.Types{"object"}, schemaRef.Value.Properties["MapCycle"].Value.Type)
	require.Equal(t, "#/components/schemas/ObjectDiff", schemaRef.Value.Properties["MapCycle"].Value.AdditionalProperties.Schema.Ref)
}

func ExampleSchemaCustomizer() {
	type NestedInnerBla struct {
		Enum1Field string `json:"enum1" myenumtag:"a,b"`
	}

	type InnerBla struct {
		UntaggedStringField string
		AnonStruct          struct {
			InnerFieldWithoutTag int
			InnerFieldWithTag    int `mymintag:"-1" mymaxtag:"50"`
			NestedInnerBla
		}
		Enum2Field string          `json:"enum2" myenumtag:"c,d"`
		JsonField  json.RawMessage `json:"rawmsg" myjsontag:"raw"`
	}

	type Bla struct {
		InnerBla
		EnumField3 string `json:"enum3" myenumtag:"e,f"`
	}

	customizer := openapi3gen.SchemaCustomizer(func(name string, ft reflect.Type, tag reflect.StructTag, schema *openapi3.Schema) error {
		if tag.Get("mymintag") != "" {
			minVal, err := strconv.ParseFloat(tag.Get("mymintag"), 64)
			if err != nil {
				return err
			}
			schema.Min = &minVal
		}
		if tag.Get("mymaxtag") != "" {
			maxVal, err := strconv.ParseFloat(tag.Get("mymaxtag"), 64)
			if err != nil {
				return err
			}
			schema.Max = &maxVal
		}
		if tag.Get("myenumtag") != "" {
			for s := range strings.SplitSeq(tag.Get("myenumtag"), ",") {
				schema.Enum = append(schema.Enum, s)
			}
		}
		if tag.Get("myjsontag") != "" {
			schema.Description = "description"
		}
		return nil
	})

	schemaRef, err := openapi3gen.NewSchemaRefForValue(&Bla{}, nil, openapi3gen.UseAllExportedFields(), customizer)
	if err != nil {
		panic(err)
	}

	var data []byte
	if data, err = json.MarshalIndent(schemaRef, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf("schemaRef: %s\n", data)
	// Output:
	// schemaRef: {
	//   "properties": {
	//     "AnonStruct": {
	//       "properties": {
	//         "InnerFieldWithTag": {
	//           "maximum": 50,
	//           "minimum": -1,
	//           "type": "integer"
	//         },
	//         "InnerFieldWithoutTag": {
	//           "type": "integer"
	//         },
	//         "enum1": {
	//           "enum": [
	//             "a",
	//             "b"
	//           ],
	//           "type": "string"
	//         }
	//       },
	//       "type": "object"
	//     },
	//     "UntaggedStringField": {
	//       "type": "string"
	//     },
	//     "enum2": {
	//       "enum": [
	//         "c",
	//         "d"
	//       ],
	//       "type": "string"
	//     },
	//     "enum3": {
	//       "enum": [
	//         "e",
	//         "f"
	//       ],
	//       "type": "string"
	//     },
	//     "rawmsg": {
	//       "description": "description"
	//     }
	//   },
	//   "type": "object"
	// }
}

func TestSchemaCustomizerError(t *testing.T) {
	t.Parallel()

	customizer := openapi3gen.SchemaCustomizer(func(name string, ft reflect.Type, tag reflect.StructTag, schema *openapi3.Schema) error {
		return errors.New("test error")
	})

	type Bla struct{}
	_, err := openapi3gen.NewSchemaRefForValue(&Bla{}, nil, openapi3gen.UseAllExportedFields(), customizer)
	require.EqualError(t, err, "test error")
}

func TestSchemaCustomizerExcludeSchema(t *testing.T) {
	t.Parallel()

	type Bla struct {
		Str string
	}

	customizer := openapi3gen.SchemaCustomizer(func(name string, ft reflect.Type, tag reflect.StructTag, schema *openapi3.Schema) error {
		return nil
	})
	schema, err := openapi3gen.NewSchemaRefForValue(&Bla{}, nil, openapi3gen.UseAllExportedFields(), customizer)
	require.NoError(t, err)
	require.Equal(t, &openapi3.SchemaRef{Value: &openapi3.Schema{
		Type: &openapi3.Types{"object"},
		Properties: map[string]*openapi3.SchemaRef{
			"Str": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}}},
		}}}, schema)

	customizer = openapi3gen.SchemaCustomizer(func(name string, ft reflect.Type, tag reflect.StructTag, schema *openapi3.Schema) error {
		return &openapi3gen.ExcludeSchemaSentinel{}
	})
	schema, err = openapi3gen.NewSchemaRefForValue(&Bla{}, nil, openapi3gen.UseAllExportedFields(), customizer)
	require.NoError(t, err)
	require.Nil(t, schema)
}

func ExampleNewSchemaRefForValue_recursive() {
	type RecursiveType struct {
		Field1     string           `json:"field1"`
		Field2     string           `json:"field2"`
		Field3     string           `json:"field3"`
		Components []*RecursiveType `json:"children,omitempty"`
	}

	schemas := make(openapi3.Schemas)
	schemaRef, err := openapi3gen.NewSchemaRefForValue(&RecursiveType{}, schemas)
	if err != nil {
		panic(err)
	}

	var data []byte
	if data, err = json.MarshalIndent(&schemas, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf("schemas: %s\n", data)
	if data, err = json.MarshalIndent(&schemaRef, "", "  "); err != nil {
		panic(err)
	}
	fmt.Printf("schemaRef: %s\n", data)
	// Output:
	// schemas: {
	//   "RecursiveType": {
	//     "properties": {
	//       "children": {
	//         "items": {
	//           "$ref": "#/components/schemas/RecursiveType"
	//         },
	//         "type": "array"
	//       },
	//       "field1": {
	//         "type": "string"
	//       },
	//       "field2": {
	//         "type": "string"
	//       },
	//       "field3": {
	//         "type": "string"
	//       }
	//     },
	//     "type": "object"
	//   }
	// }
	// schemaRef: {
	//   "properties": {
	//     "children": {
	//       "items": {
	//         "$ref": "#/components/schemas/RecursiveType"
	//       },
	//       "type": "array"
	//     },
	//     "field1": {
	//       "type": "string"
	//     },
	//     "field2": {
	//       "type": "string"
	//     },
	//     "field3": {
	//       "type": "string"
	//     }
	//   },
	//   "type": "object"
	// }
}

type ID [16]byte

// T implements SetSchemar, allowing it to set an OpenAPI schema.
type T struct {
	ID ID `json:"id"`
}

func (_ *ID) SetSchema(schema *openapi3.Schema) {
	schema.Type = &openapi3.Types{"string"} // Assuming this matches your custom implementation
	schema.Format = "uuid"
}

func ExampleSetSchemar() {
	schemas := make(openapi3.Schemas)
	instance := &T{
		ID: ID{},
	}

	// Generate the schema for the instance
	schemaRef, err := openapi3gen.NewSchemaRefForValue(instance, schemas)
	if err != nil {
		panic(err)
	}
	data, err := json.MarshalIndent(schemaRef, "", "  ")
	if err != nil {
		panic(err)
	}
	fmt.Printf("schemaRef: %s\n", data)
	// Output:
	// schemaRef: {
	//   "properties": {
	//     "id": {
	//       "format": "uuid",
	//       "type": "string"
	//     }
	//   },
	//   "type": "object"
	// }
}

func TestJSONNumber(t *testing.T) {
	t.Parallel()

	type Label string
	type Reading struct {
		Display  json.Number   `json:"display,string"`
		Value    json.Number   `json:"value"`
		Previous *json.Number  `json:"previous"`
		Quoted   *json.Number  `json:"quoted,string"`
		History  []json.Number `json:"history"`
		Label    Label         `json:"label"`
	}
	n := json.Number("12.5")
	reading := Reading{
		Display: n, Value: n, Previous: &n, Quoted: &n,
		History: []json.Number{"0", "1e5"}, Label: "sample",
	}
	ref, err := openapi3gen.NewSchemaRefForValue(reading, nil)
	require.NoError(t, err)
	require.NoError(t, ref.Validate(t.Context()))

	data, err := json.Marshal(reading)
	require.NoError(t, err)
	var decoded any
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.NoError(t, ref.Value.VisitJSON(decoded))

	props := ref.Value.Properties
	assert.Equal(t, &openapi3.Types{"number"}, props["value"].Value.Type)
	assert.Empty(t, props["value"].Value.Format)
	assert.True(t, props["previous"].Value.Nullable)
	assert.True(t, props["quoted"].Value.Nullable)
	assert.Error(t, props["value"].Value.VisitJSON("12.5"))
	assert.Error(t, props["display"].Value.VisitJSON(12.5))
}

func TestExportComponentSchemasForTimeProp(t *testing.T) {
	t.Parallel()

	type Some struct {
		Name      string
		CreatedAt time.Time
	}

	schemas := make(openapi3.Schemas)
	g := openapi3gen.NewGenerator(
		openapi3gen.UseAllExportedFields(),
		openapi3gen.CreateComponentSchemas(openapi3gen.ExportComponentSchemasOptions{
			ExportComponentSchemas: true,
		}),
	)

	ref, err := g.NewSchemaRefForValue(&Some{}, schemas)
	require.NoError(t, err)

	schema, err := json.MarshalIndent(ref, "", "  ")
	require.NoError(t, err)

	assert.Condition(t, func() bool {
		return !strings.Contains(string(schema), "#/components/schemas/Time")
	}, "Expected no schema for time.Time property but got one: %s", schema)
}

func TestExportComponentSchemasResolved(t *testing.T) {
	t.Parallel()

	type Node struct {
		Children []*Node `json:"children"`
	}
	type Wrapper struct {
		Root  Node  `json:"root"`
		Other *Node `json:"other"`
	}

	schemas := make(openapi3.Schemas)
	ref, err := openapi3gen.NewSchemaRefForValue(&Wrapper{}, schemas,
		openapi3gen.CreateComponentSchemas(openapi3gen.ExportComponentSchemasOptions{ExportComponentSchemas: true}),
	)
	require.NoError(t, err)
	require.NoError(t, ref.Validate(t.Context()))

	require.Contains(t, schemas, "Node")
	node := schemas["Node"].Value
	require.Same(t, node, ref.Value.Properties["root"].Value)
	require.Same(t, node, ref.Value.Properties["other"].Value)
	require.Same(t, node, node.Properties["children"].Value.Items.Value)

	data, err := json.Marshal(ref.Value.Properties["root"])
	require.NoError(t, err)
	require.JSONEq(t, `{"$ref":"#/components/schemas/Node"}`, string(data))
}

// TestExportComponentSchemasNoNullableOnBody verifies that a struct reached
// via *T (e.g. as the Data field of `Response[*Channel]`) does not pollute
// its exported component definition with `nullable: true`. The component
// body is shared by every reference site, so a nullable component breaks
// codegen tools (e.g. Orval emits `interface Channel {...} | null`).
func TestExportComponentSchemasNoNullableOnBody(t *testing.T) {
	t.Parallel()

	type Channel struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	type Wrapper struct {
		Data *Channel `json:"data"`
	}

	schemas := make(openapi3.Schemas)
	g := openapi3gen.NewGenerator(
		openapi3gen.UseAllExportedFields(),
		openapi3gen.CreateComponentSchemas(openapi3gen.ExportComponentSchemasOptions{
			ExportComponentSchemas: true,
		}),
	)

	_, err := g.NewSchemaRefForValue(&Wrapper{}, schemas)
	require.NoError(t, err)

	channel, ok := schemas["Channel"]
	require.True(t, ok, "Channel must be registered as a component")
	require.NotNil(t, channel.Value)
	assert.False(t, channel.Value.Nullable, "exported component body must not carry the nullable flag from a *T reference site")
}

// TestExportComponentSchemasSkipsAnonymousType verifies that anonymous struct
// types (whose reflect.Type.Name() is "") are inlined rather than registered
// as components, so the resulting spec has no "#/components/schemas/" entry
// or ref (which would violate the OpenAPI component-key pattern).
func TestExportComponentSchemasSkipsAnonymousType(t *testing.T) {
	t.Parallel()

	type Outer struct {
		Inline struct {
			X int
		}
	}

	schemas := make(openapi3.Schemas)
	g := openapi3gen.NewGenerator(
		openapi3gen.UseAllExportedFields(),
		openapi3gen.CreateComponentSchemas(openapi3gen.ExportComponentSchemasOptions{
			ExportComponentSchemas: true,
			ExportTopLevelSchema:   true,
		}),
	)

	_, err := g.NewSchemaRefForValue(&Outer{}, schemas)
	require.NoError(t, err)

	require.NotEmpty(t, schemas, "outer named struct should still be registered as a component")

	_, hasEmptyKey := schemas[""]
	assert.False(t, hasEmptyKey, "anonymous nested struct should not be registered as a component")

	for key := range schemas {
		assert.NotEmpty(t, key, "every component schema must have a non-empty key")
	}
}

func TestEmbeddedFieldGeneratedOnce(t *testing.T) {
	t.Parallel()

	type Embedded struct {
		Field string
	}
	type Container struct {
		Embedded
	}

	calls := 0
	g := openapi3gen.NewGenerator(
		openapi3gen.UseAllExportedFields(),
		openapi3gen.SchemaCustomizer(func(name string, _ reflect.Type, _ reflect.StructTag, _ *openapi3.Schema) error {
			if name == "Field" {
				calls++
			}
			return nil
		}),
	)

	schemaRef, err := g.GenerateSchemaRef(reflect.TypeFor[Container]())
	require.NoError(t, err)
	require.Contains(t, schemaRef.Value.Properties, "Field")
	require.Equal(t, 1, calls)
}

func TestFieldNameGenerator(t *testing.T) {
	t.Parallel()

	type Embedded struct {
		EmbeddedField string
	}
	type Container struct {
		PlainField  string
		JSONField   string `json:"json_name"`
		YAMLField   string `yaml:"yaml_name"`
		TaggedField string `property:"custom_name"`
		Embedded
	}

	tests := []struct {
		name          string
		generator     openapi3gen.FieldNameGenerator
		wantFields    []string
		wantDefaults  map[string]string
		wantGoFields  []string
		wantFieldTags map[string]string
		wantErr       bool
	}{
		{
			name:      "customizes untagged fields",
			generator: func(_ reflect.StructField, defaultName string) string { return strings.ToLower(defaultName) },
			wantFields: []string{
				"plainfield",
				"json_name",
				"yaml_name",
				"taggedfield",
				"embeddedfield",
			},
		},
		{
			name:      "customizes explicit json and yaml names",
			generator: func(_ reflect.StructField, defaultName string) string { return "prefix_" + defaultName },
			wantFields: []string{
				"prefix_PlainField",
				"prefix_json_name",
				"prefix_yaml_name",
				"prefix_TaggedField",
				"prefix_EmbeddedField",
			},
		},
		{
			name: "uses custom struct tag",
			generator: func(f reflect.StructField, defaultName string) string {
				if name := f.Tag.Get("property"); name != "" {
					return name
				}
				return defaultName
			},
			wantFields:    []string{"PlainField", "json_name", "yaml_name", "custom_name", "EmbeddedField"},
			wantFieldTags: map[string]string{"TaggedField": "custom_name"},
		},
		{
			name:      "receives promoted embedded field",
			generator: func(_ reflect.StructField, defaultName string) string { return defaultName },
			wantFields: []string{
				"PlainField",
				"json_name",
				"yaml_name",
				"TaggedField",
				"EmbeddedField",
			},
			wantGoFields: []string{"EmbeddedField"},
		},
		{
			name:      "receives resolved default names",
			generator: func(field reflect.StructField, defaultName string) string { return defaultName },
			wantFields: []string{
				"PlainField",
				"json_name",
				"yaml_name",
				"TaggedField",
				"EmbeddedField",
			},
			wantDefaults: map[string]string{
				"JSONField":     "json_name",
				"PlainField":    "PlainField",
				"YAMLField":     "yaml_name",
				"EmbeddedField": "EmbeddedField",
			},
		},
		{
			name:      "empty field names are rejected",
			generator: func(field reflect.StructField, defaultName string) string { return "" },
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotDefaults := make(map[string]string)
			gotTags := make(map[string]string)
			gotGoFields := make(map[string]bool)

			g := openapi3gen.NewGenerator(
				openapi3gen.UseAllExportedFields(),
				openapi3gen.CreateFieldNameGenerator(func(f reflect.StructField, defaultName string) string {
					gotDefaults[f.Name] = defaultName
					gotTags[f.Name] = f.Tag.Get("property")
					gotGoFields[f.Name] = true
					return tt.generator(f, defaultName)
				}),
			)

			schemaRef, err := g.GenerateSchemaRef(reflect.TypeFor[Container]())
			if tt.wantErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)

			require.ElementsMatch(t, tt.wantFields, slices.Collect(maps.Keys(schemaRef.Value.Properties)))

			for field, want := range tt.wantDefaults {
				require.Equal(t, want, gotDefaults[field])
			}

			for field, want := range tt.wantFieldTags {
				require.Equal(t, want, gotTags[field])
			}

			for _, field := range tt.wantGoFields {
				require.True(t, gotGoFields[field], "field name generator was not called for %s", field)
			}
		})
	}
}

// A type reached via two sibling fields gets regenerated once per field, each with its own
// SchemaCustomizer-set description. Both share a component name, so whichever one wins used to
// depend on Go's randomized map iteration order; this checks it's always the same one.
func TestSchemaCustomizerRecursiveTypeDescriptionIsDeterministic(t *testing.T) {
	t.Parallel()

	type Node struct {
		Sub []*Node `json:"sub,omitempty"`
	}
	type Wrapper struct {
		Left  []*Node `json:"left,omitempty" desctag:"left-desc"`
		Right []*Node `json:"right,omitempty" desctag:"right-desc"`
	}

	customizer := openapi3gen.SchemaCustomizer(func(name string, ft reflect.Type, tag reflect.StructTag, schema *openapi3.Schema) error {
		if d := tag.Get("desctag"); d != "" {
			schema.Description = d
		}
		return nil
	})

	var first string
	for i := range 200 {
		schemas := make(openapi3.Schemas)
		_, err := openapi3gen.NewSchemaRefForValue(&Wrapper{}, schemas, openapi3gen.UseAllExportedFields(), customizer)
		require.NoError(t, err)
		require.Contains(t, schemas, "Node")

		desc := schemas["Node"].Value.Description
		require.Contains(t, []string{"left-desc", "right-desc"}, desc)
		if i == 0 {
			first = desc
		} else {
			require.Equal(t, first, desc, "Node schema description must be stable across repeated generations, not depend on map iteration order (iteration %d)", i)
		}
	}
}

type mutualFirstRef struct {
	Ref   string           `json:"ref"`
	Value *mutualSecondRef `json:"value"`
}

type mutualSecondRef struct {
	Ref   string          `json:"ref"`
	Value *mutualFirstRef `json:"value"`
}

// A type whose name ends in "Ref" and that has Ref and Value fields is handled like openapi3.SchemaRef.
// When such a type contains itself, the cycle has to become a reference to the type, not a nil schema.
func TestCyclicRefLikeTypes(t *testing.T) {
	// Not parallel: NewSchemaRefForValue clears the Ref of the shared openapi3gen.RefSchemaRef.
	type selfRef struct {
		Self  *selfRef `json:"self"`
		Ref   *selfRef `json:"ref"`
		Value *selfRef `json:"value"`
	}
	type sliceRef struct {
		Ref   string      `json:"ref"`
		Value []*sliceRef `json:"value"`
	}
	type mapRef struct {
		Ref   string             `json:"ref"`
		Value map[string]*mapRef `json:"value"`
	}

	type holder struct {
		Item *selfRef `json:"item"`
	}

	// oneOfValue returns the second alternative of a Ref-like schema: the first one is the {"$ref": ...} object.
	oneOfValue := func(t *testing.T, schemaRef *openapi3.SchemaRef) *openapi3.SchemaRef {
		t.Helper()
		require.NotNil(t, schemaRef.Value)
		require.Len(t, schemaRef.Value.OneOf, 2)
		return schemaRef.Value.OneOf[1]
	}

	for _, tc := range []struct {
		name  string
		typ   reflect.Type
		check func(t *testing.T, schemaRef *openapi3.SchemaRef)
	}{
		{
			name: "pointer to itself",
			typ:  reflect.TypeFor[*selfRef](),
			check: func(t *testing.T, schemaRef *openapi3.SchemaRef) {
				require.Equal(t, "#/components/schemas/selfRef", schemaRef.Ref)
			},
		},
		{
			name: "slice of itself",
			typ:  reflect.TypeFor[*sliceRef](),
			check: func(t *testing.T, schemaRef *openapi3.SchemaRef) {
				items := oneOfValue(t, schemaRef)
				require.Equal(t, &openapi3.Types{"array"}, items.Value.Type)
				require.Equal(t, "#/components/schemas/sliceRef", items.Value.Items.Ref)
			},
		},
		{
			name: "map of itself",
			typ:  reflect.TypeFor[*mapRef](),
			check: func(t *testing.T, schemaRef *openapi3.SchemaRef) {
				values := oneOfValue(t, schemaRef)
				require.Equal(t, &openapi3.Types{"object"}, values.Value.Type)
				require.Equal(t, "#/components/schemas/mapRef", values.Value.AdditionalProperties.Schema.Ref)
			},
		},
		{
			name: "field of another struct",
			typ:  reflect.TypeFor[*holder](),
			check: func(t *testing.T, schemaRef *openapi3.SchemaRef) {
				require.NotNil(t, schemaRef.Value)
				item := schemaRef.Value.Properties["item"]
				require.NotNil(t, item)
				require.Equal(t, "#/components/schemas/selfRef", item.Ref)
			},
		},
		{
			name: "two types containing each other",
			typ:  reflect.TypeFor[*mutualFirstRef](),
			check: func(t *testing.T, schemaRef *openapi3.SchemaRef) {
				require.Equal(t, "#/components/schemas/mutualFirstRef", oneOfValue(t, schemaRef).Ref)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			generator := openapi3gen.NewGenerator(openapi3gen.UseAllExportedFields())
			schemaRef, err := generator.GenerateSchemaRef(tc.typ)
			require.NoError(t, err)
			require.NotNil(t, schemaRef)
			tc.check(t, schemaRef)
			for tracked := range generator.SchemaRefs {
				require.NotNil(t, tracked)
			}

			schemas := make(openapi3.Schemas)
			schemaRef, err = openapi3gen.NewSchemaRefForValue(reflect.New(tc.typ.Elem()).Interface(), schemas, openapi3gen.UseAllExportedFields())
			require.NoError(t, err)
			tc.check(t, schemaRef)

			// With ThrowErrorOnCycle the cycle is still reported as an error.
			generator = openapi3gen.NewGenerator(openapi3gen.UseAllExportedFields(), openapi3gen.ThrowErrorOnCycle())
			_, err = generator.GenerateSchemaRef(tc.typ)
			var cycleErr *openapi3gen.CycleError
			require.ErrorAs(t, err, &cycleErr)
		})
	}
}

// Only a struct can be handled like openapi3.SchemaRef: other kinds have no Ref and Value fields to look up.
func TestNonStructTypesWithRefSuffix(t *testing.T) {
	t.Parallel()

	type stringRef string
	type intRef int
	type boolRef bool
	type floatRef float64
	type sliceRef []string
	type arrayRef [2]int
	type mapRef map[string]string
	type interfaceRef interface{ Method() }

	stringSchema := &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}

	for _, tc := range []struct {
		name     string
		typ      reflect.Type
		expected *openapi3.Schema
	}{
		{"string", reflect.TypeFor[stringRef](), openapi3.NewStringSchema()},
		{"int", reflect.TypeFor[intRef](), openapi3.NewIntegerSchema()},
		{"bool", reflect.TypeFor[boolRef](), openapi3.NewBoolSchema()},
		{"float", reflect.TypeFor[floatRef](), &openapi3.Schema{Type: &openapi3.Types{"number"}, Format: "double"}},
		{"slice", reflect.TypeFor[sliceRef](), &openapi3.Schema{Type: &openapi3.Types{"array"}, Items: stringSchema}},
		{"array", reflect.TypeFor[arrayRef](), &openapi3.Schema{}},
		{"map", reflect.TypeFor[mapRef](), &openapi3.Schema{
			Type:                 &openapi3.Types{"object"},
			AdditionalProperties: openapi3.AdditionalProperties{Schema: stringSchema},
		}},
		{"interface", reflect.TypeFor[interfaceRef](), &openapi3.Schema{}},
		{"slice of strings", reflect.TypeFor[[]stringRef](), &openapi3.Schema{Type: &openapi3.Types{"array"}, Items: stringSchema}},
		{"struct field", reflect.TypeFor[struct {
			User *stringRef `json:"user"`
		}](), &openapi3.Schema{
			Type: &openapi3.Types{"object"},
			Properties: openapi3.Schemas{
				"user": {Value: &openapi3.Schema{Type: &openapi3.Types{"string"}, Nullable: true}},
			},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			schemaRef, err := openapi3gen.NewSchemaRefForValue(reflect.New(tc.typ).Interface(), nil)
			require.NoError(t, err)
			require.Equal(t, tc.expected, schemaRef.Value)
		})
	}
}

func TestYAMLTagOptions(t *testing.T) {
	type Config struct {
		Host    string `yaml:"host,omitempty"`
		Port    int    `yaml:",omitempty"`
		Timeout int    `yaml:"timeout"`
	}

	schemaRef, err := openapi3gen.NewSchemaRefForValue(&Config{}, nil, openapi3gen.UseAllExportedFields())
	require.NoError(t, err)
	require.Len(t, schemaRef.Value.Properties, 3)
	require.Contains(t, schemaRef.Value.Properties, "host")
	require.Contains(t, schemaRef.Value.Properties, "Port")
	require.Contains(t, schemaRef.Value.Properties, "timeout")
}
