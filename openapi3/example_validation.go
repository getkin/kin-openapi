package openapi3

import "context"

func validateNamedExampleValue(ctx context.Context, example *Example, schema *Schema) error {
	// externalValue points to a literal outside the document. The absence
	// of an embedded value does not mean the example is JSON null.
	if example.ExternalValue != "" {
		return nil
	}
	return validateExampleValue(ctx, example.Value, schema)
}

func validateExampleValue(ctx context.Context, input any, schema *Schema) error {
	opts := []SchemaValidationOption{MultiErrors()}

	vo := getValidationOptions(ctx)
	if vo.examplesValidationAsReq {
		opts = append(opts, VisitAsRequest())
	} else if vo.examplesValidationAsRes {
		opts = append(opts, VisitAsResponse())
	}

	if vo.jsonSchema2020ValidationEnabled {
		opts = append(opts, EnableJSONSchema2020())
	}

	return schema.VisitJSON(input, opts...)
}
