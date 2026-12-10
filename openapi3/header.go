package openapi3

import (
	"context"

	"github.com/go-openapi/jsonpointer"
)

// Header is specified by OpenAPI/Swagger 3.0 standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.0.3.md#header-object
type Header struct {
	Parameter
}

var _ jsonpointer.JSONPointable = (*Header)(nil)

// JSONLookup implements https://pkg.go.dev/github.com/go-openapi/jsonpointer#JSONPointable
func (header Header) JSONLookup(token string) (any, error) {
	return header.Parameter.JSONLookup(token)
}

// MarshalJSON returns the JSON encoding of Header.
func (header Header) MarshalJSON() ([]byte, error) {
	return header.Parameter.MarshalJSON()
}

// UnmarshalJSON sets Header to a copy of data.
func (header *Header) UnmarshalJSON(data []byte) error {
	return header.Parameter.UnmarshalJSON(data)
}

// MarshalYAML returns the JSON encoding of Header.
func (header Header) MarshalYAML() (any, error) {
	return header.Parameter, nil
}

// SerializationMethod returns a header's serialization method.
func (header *Header) SerializationMethod() (*SerializationMethod, error) {
	style := header.Style
	if style == "" {
		style = SerializationSimple
	}
	explode := false
	if header.Explode != nil {
		explode = *header.Explode
	}
	return &SerializationMethod{Style: style, Explode: explode}, nil
}

// Validate returns an error if Header does not comply with the OpenAPI spec.
func (header *Header) Validate(ctx context.Context, opts ...ValidationOption) error {
	ctx = WithValidationOptions(ctx, opts...)

	if header.Name != "" {
		return newHeaderNameForbidden(header.Origin)
	}
	if header.In != "" {
		return newHeaderInForbidden(header.Origin)
	}

	// A header's location is fixed, so the Parameter Object fields that only
	// mean something in another location are forbidden here. Both 3.0.4 and
	// 3.1.1 say so in the sentence that also pins style to simple:
	// "allowEmptyValue and allowReserved MUST NOT be used".
	if header.AllowEmptyValue {
		return newHeaderAllowEmptyValueForbidden(header.Origin)
	}
	if header.AllowReserved {
		return newHeaderAllowReservedForbidden(header.Origin)
	}

	// Validate a parameter's serialization method.
	sm, err := header.SerializationMethod()
	if err != nil {
		return err
	}
	if smSupported := false ||
		sm.Style == SerializationSimple && !sm.Explode ||
		sm.Style == SerializationSimple && sm.Explode; !smSupported {
		e := newInvalidSerializationMethod("header", sm.Style, sm.Explode, header.Origin)
		return &HeaderFieldValidationError{Field: "schema", Cause: e}
	}

	if (header.Schema == nil) == (len(header.Content) == 0) {
		return &HeaderFieldValidationError{Field: "schema",
			Cause: newHeaderContentSchemaExactlyOne(header.Origin)}
	}
	if schema := header.Schema; schema != nil {
		if err := schema.Validate(ctx); err != nil {
			return &HeaderFieldValidationError{Field: "schema", Cause: err}
		}

		// The Header Object carries the same two example rules as the
		// Parameter Object, under its own "Fixed Fields for use with
		// schema": the example SHOULD match the schema, and "The example
		// and examples fields are mutually exclusive". 3.0.4 and 3.1.1
		// word both the same way.
		if header.Example != nil && header.Examples != nil {
			return newHeaderExampleExamplesExclusive(header.Origin)
		}
		if vo := getValidationOptions(ctx); !vo.examplesValidationDisabled {
			if example := header.Example; example != nil {
				if err := validateExampleValue(ctx, example, schema.Value); err != nil {
					return newSchemaValueError("example", err, header.Origin)
				}
			} else if examples := header.Examples; examples != nil {
				for _, k := range componentNames(examples) {
					v := examples[k]
					if err := v.Validate(ctx); err != nil {
						return &HeaderExampleValidationError{ExampleName: k, Cause: err}
					}
					if err := validateExampleValue(ctx, v.Value.Value, schema.Value); err != nil {
						return newSchemaValueError("example",
							&HeaderExampleValidationError{ExampleName: k, Cause: err},
							exampleValueOrigin(v.Value, header.Origin))
					}
				}
			}
		}
	}

	if content := header.Content; content != nil {
		if len(content) > 1 {
			return &HeaderFieldValidationError{Field: "content",
				Cause: newHeaderContentSingleEntry(header.Origin)}
		}

		if err := content.Validate(ctx); err != nil {
			return &HeaderFieldValidationError{Field: "content", Cause: err}
		}
	}
	return nil
}
