package openapi3

import (
	"context"
	"fmt"
	"strings"
)

// unmarshalExtensions decodes the JSON object data into ext. Like the YAML
// path does, it rejects a $ref whose value is not a string: a $ref is a
// directive, and the document would no longer load once written as YAML.
func unmarshalExtensions(data []byte, ext *map[string]any) error {
	if err := unmarshalJSON(data, ext); err != nil {
		return err
	}
	if ref, ok := (*ext)["$ref"]; ok {
		if _, ok := ref.(string); !ok {
			return fmt.Errorf("$ref must be a string, got %s", jsonKind(ref))
		}
	}
	return nil
}

// jsonKind names the JSON kind of a decoded value.
func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "number"
	}
}

// validateExtensions reports any non-`x-` keys in the given extensions
// map that are not explicitly allowed by the validation context. The
// origin argument is attached to the resulting ExtraSiblingFieldsError
// so callers can pin the finding to the parent object that carries the
// unknown keys; pass nil when the parent has no Origin (the loader was
// run with IncludeOrigin = false, or the parent was constructed
// programmatically without an Origin set).
func validateExtensions(ctx context.Context, extensions map[string]any, origin *Origin) error { // FIXME: newtype + Validate(...)
	allowed := getValidationOptions(ctx).extraSiblingFieldsAllowed

	var unknowns []string
	for _, k := range componentNames(extensions) {
		if strings.HasPrefix(k, "x-") {
			continue
		}
		if allowed != nil {
			if _, ok := allowed[k]; ok {
				continue
			}
		}
		unknowns = append(unknowns, k)
	}

	if len(unknowns) != 0 {
		return newExtraSiblingFields(unknowns, origin)
	}

	return nil
}
