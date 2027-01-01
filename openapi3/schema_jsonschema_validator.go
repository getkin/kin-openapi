package openapi3

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/go-openapi/jsonpointer"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// jsonSchemaValidator wraps the santhosh-tekuri/jsonschema validator
type jsonSchemaValidator struct {
	schema          *jsonschema.Schema
	hasInternalRefs bool
	root            *Schema
	defs            map[string]*Schema
}

// newJSONSchemaValidator creates a new validator using JSON Schema 2020-12
func newJSONSchemaValidator(schema *Schema, settings *schemaValidationSettings) (*jsonSchemaValidator, error) {
	// Convert OpenAPI Schema to JSON Schema format
	schemaBytes, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal schema: %w", err)
	}

	var schemaDocument any
	if err := json.Unmarshal(schemaBytes, &schemaDocument); err != nil {
		return nil, fmt.Errorf("failed to unmarshal schema: %w", err)
	}

	// Boolean schemas are valid JSON Schema resources as well.
	schemaMap, _ := schemaDocument.(map[string]any)
	hasInternalRefs := containsInternalSchemaRef(schemaDocument)
	defs, err := addInternalSchemaRefs(schemaMap, schema)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare schema references: %w", err)
	}

	draft, err := compiledSchemaDraft(schema)
	if err != nil {
		return nil, err
	}
	injectCompilationDialects(schema, schemaDocument, defs)

	// Create compiler
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(draft)
	compiler.UseLoader(oasDialectLoader{})

	// Keep enforcing the formats the built-in validator enforces
	registerFormatValidators(compiler, schemaMap, settings)

	// Add the schema
	schemaURL := jsonSchemaCompilationURL
	if err := compiler.AddResource(schemaURL, schemaDocument); err != nil {
		return nil, fmt.Errorf("failed to add schema resource: %w", err)
	}

	// Compile the schema
	compiledSchema, err := compiler.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("failed to compile schema: %w", err)
	}

	return &jsonSchemaValidator{
		schema:          compiledSchema,
		hasInternalRefs: hasInternalRefs,
		root:            schema,
		defs:            defs,
	}, nil
}

func containsInternalSchemaRef(node any) bool {
	switch node := node.(type) {
	case map[string]any:
		if ref, ok := node["$ref"].(string); ok && strings.HasPrefix(ref, "#/components/schemas/") {
			return true
		}
		for _, value := range node {
			if containsInternalSchemaRef(value) {
				return true
			}
		}
	case []any:
		if slices.ContainsFunc(node, containsInternalSchemaRef) {
			return true
		}
	}
	return false
}

// addInternalSchemaRefs preserves document-relative references present on a
// resolved Schema. VisitJSON receives a subtree rather than the containing
// OpenAPI document, so copy each resolved target into local $defs and rewrite
// its reference. This also handles references to a nested property or item.
func addInternalSchemaRefs(schemaMap map[string]any, schema *Schema) (map[string]*Schema, error) {
	if schemaMap == nil || schema == nil {
		return nil, nil
	}
	refs := make(map[string]any)
	values := make(map[string]*Schema)
	// Recursive schemas reference an already-visited target, which WalkSubtree would not report.
	err := NewSchemaRef("", schema).walkSubtreeRefs(func(_ string, ref *SchemaRef) error {
		if ref.Ref == "" || !strings.HasPrefix(ref.Ref, "#/components/schemas/") || ref.Value == nil {
			return nil
		}
		if _, ok := refs[ref.Ref]; ok {
			return nil
		}
		resolved := ref.Value
		if ref.target != nil {
			resolved = ref.target
		}
		var target any
		bytes, err := json.Marshal(resolved)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(bytes, &target); err != nil {
			return err
		}
		refs[ref.Ref] = target
		values[ref.Ref] = resolved
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return nil, nil
	}
	defs := make(map[string]any, len(refs))
	ids := make(map[string]string, len(refs))
	defValues := make(map[string]*Schema, len(refs))
	for ref := range refs {
		ids[ref] = fmt.Sprintf("ref%d", len(ids))
		defValues[ids[ref]] = values[ref]
	}
	rewriteInternalSchemaRefs(schemaMap, refs, ids, defs, false)
	if len(defs) > 0 {
		schemaMap["$defs"] = defs
		rewriteInternalSchemaRefs(defs, refs, ids, defs, true)
	}
	return defValues, nil
}

// rewriteInternalSchemaRefs rewrites document-relative component references to
// local $defs entries, copying every referenced target into defs.
//
// A copied target is itself rewritten, so the traversal keeps a worklist of
// nodes still to visit instead of ranging over defs: defs grows while it is
// being walked, and Go's map iteration visits the entries added during a range
// only by chance, which would leave a transitive reference dangling.
func rewriteInternalSchemaRefs(node any, refs map[string]any, ids map[string]string, defs map[string]any, inCopy bool) {
	type pendingNode struct {
		node   any
		inCopy bool
	}
	pending := []pendingNode{{node: node, inCopy: inCopy}}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch node := current.node.(type) {
		case map[string]any:
			if ref, ok := node["$ref"].(string); ok {
				if id, exists := ids[ref]; exists {
					rewritten := "#/$defs/" + id
					if current.inCopy {
						// A copied target with a compilation $id is its own
						// resource, so a fragment would resolve inside the copy.
						rewritten = jsonSchemaCompilationURL + rewritten
					}
					node["$ref"] = rewritten
					if _, added := defs[id]; !added {
						defs[id] = refs[ref]
						pending = append(pending, pendingNode{node: refs[ref], inCopy: true})
					}
				}
			}
			for key, value := range node {
				if isJSONSchemaLiteralKeyword(key) {
					continue
				}
				pending = append(pending, pendingNode{node: value, inCopy: current.inCopy})
			}
		case []any:
			for _, value := range node {
				pending = append(pending, pendingNode{node: value, inCopy: current.inCopy})
			}
		}
	}
}

func isJSONSchemaLiteralKeyword(key string) bool {
	switch key {
	case "const", "enum", "default", "example", "examples":
		return true
	default:
		return false
	}
}

func registerFormatValidators(compiler *jsonschema.Compiler, schemaMap map[string]any, settings *schemaValidationSettings) {
	formats := make(map[string]struct{})
	collectFormats(schemaMap, formats)
	if len(formats) == 0 {
		return
	}

	// Only the format maps: a cached validator must not keep the settings of the
	// validation that compiled it, nor what they hold (a DefaultsSet func, ...).
	pv := perValidationFormats{
		strings:  settings.stringFormats,
		numbers:  settings.numberFormats,
		integers: settings.integerFormats,
	}
	for format := range formats {
		compiler.RegisterFormat(&jsonschema.Format{
			Name:     format,
			Validate: formatValidator(format, pv),
		})
	}
	compiler.AssertFormat() // has to be explicitly asserted
}

func collectFormats(node any, formats map[string]struct{}) {
	switch node := node.(type) {
	case map[string]any:
		if format, ok := node["format"].(string); ok && format != "" {
			formats[format] = struct{}{}
		}
		for _, value := range node {
			collectFormats(value, formats)
		}
	case []any:
		for _, value := range node {
			collectFormats(value, formats)
		}
	}
}

// perValidationFormats are the format validators given for one validation,
// which take precedence over the global ones.
type perValidationFormats struct {
	strings  map[string]StringFormatValidator
	numbers  map[string]NumberFormatValidator
	integers map[string]IntegerFormatValidator
}

func formatValidator(format string, pv perValidationFormats) func(any) error {
	return func(value any) error {
		switch value := value.(type) {
		case string:
			f, ok := pv.strings[format]
			if !ok {
				if f, ok = SchemaStringFormats[format]; !ok {
					return nil
				}
			}
			return f.Validate(value)
		case json.Number:
			if number, err := value.Float64(); err == nil {
				return validateNumberFormat(format, pv, number)
			}
		case float64:
			return validateNumberFormat(format, pv, value)
		case float32:
			return validateNumberFormat(format, pv, float64(value))
		case int:
			return validateNumberFormat(format, pv, float64(value))
		case int32:
			return validateNumberFormat(format, pv, float64(value))
		case int64:
			return validateNumberFormat(format, pv, float64(value))
		}
		return nil
	}
}

func validateNumberFormat(format string, pv perValidationFormats, value float64) error {
	if value == math.Trunc(value) && !math.IsInf(value, 0) {
		f, ok := pv.integers[format]
		if !ok {
			f, ok = SchemaIntegerFormats[format]
		}
		if ok {
			return validateIntegerFormat(f, value)
		}
	}

	f, ok := pv.numbers[format]
	if !ok {
		if f, ok = SchemaNumberFormats[format]; !ok {
			return nil
		}
	}
	return f.Validate(value)
}

// validate validates a value against the compiled JSON Schema
func (v *jsonSchemaValidator) validate(settings *schemaValidationSettings, value any) error {
	if err := v.schema.Validate(value); err != nil {
		// Convert jsonschema error to SchemaError
		return v.convertJSONSchemaError(settings, err, value)
	}
	return nil
}

// convertJSONSchemaError converts a jsonschema validation error to OpenAPI SchemaError format.
// root is the validated value, from which the failing value is looked up.
func (v *jsonSchemaValidator) convertJSONSchemaError(settings *schemaValidationSettings, err error, root any) error {
	if validationErr, ok := errors.AsType[*jsonschema.ValidationError](err); ok {
		return v.formatValidationError(settings, validationErr, "", root)
	}
	return err
}

// formatValidationError recursively formats validation errors into SchemaErrors
// that carry the same structure as the ones of the built-in validator: the path
// of the failing value (JSONPointer), the failing keyword (SchemaField), the
// failing schema (Schema) and the failing value (Value). The jsonschema error
// itself stays reachable with errors.As.
func (v *jsonSchemaValidator) formatValidationError(settings *schemaValidationSettings, verr *jsonschema.ValidationError, parentPath string, root any) error {
	// Build the path from InstanceLocation slice
	path := "/" + strings.Join(verr.InstanceLocation, "/")
	if parentPath != "" && path != "/" {
		path = parentPath + path
	} else if path == "/" {
		path = parentPath
	}

	// Build error message using the Error() method
	var msg strings.Builder
	if path != "" {
		fmt.Fprintf(&msg, `error at "%s": `, path)
	}
	msg.WriteString(verr.Error())

	// A wrapper with a single chain of causes (the schema itself, a $ref) is
	// about the value its innermost cause is about.
	failing := verr
	for len(failing.Causes) == 1 && isWrapperErrorKind(failing.ErrorKind) {
		failing = failing.Causes[0]
	}

	value, _ := valueAt(root, failing.InstanceLocation)
	schemaErr := settings.newSchemaError(v.schemaAt(failing.SchemaURL), value).
		withReason(msg.String()).
		withCause(verr)
	for _, key := range slices.Backward(failing.InstanceLocation) {
		schemaErr.withPathKey(key)
	}
	if keywords := failing.ErrorKind.KeywordPath(); len(keywords) > 0 {
		schemaErr.withField(keywords[len(keywords)-1])
	}

	// If there are sub-errors, format them too
	if len(verr.Causes) > 0 {
		// The library reports the causes in the random order of its maps
		// of properties: sort them, by where they are and what they say.
		causes := slices.Clone(verr.Causes)
		slices.SortStableFunc(causes, func(a, b *jsonschema.ValidationError) int {
			if c := slices.Compare(a.InstanceLocation, b.InstanceLocation); c != 0 {
				return c
			}
			return strings.Compare(a.Error(), b.Error())
		})
		var subErrors MultiError
		for _, cause := range causes {
			if subErr := v.formatValidationError(settings, cause, path, root); subErr != nil {
				subErrors = append(subErrors, subErr)
			}
		}
		if len(subErrors) > 0 {
			schemaErr.withOrigin(fmt.Errorf("validation failed due to: %w", subErrors))
		}
	}

	return schemaErr
}

// schemaAt is the schema at schemaURL, the location of a schema of the
// compiled document, or nil when it is not one of v's schemas.
func (v *jsonSchemaValidator) schemaAt(schemaURL string) *Schema {
	_, fragment, _ := strings.Cut(schemaURL, "#")
	root := v.root
	if rest, ok := strings.CutPrefix(fragment, "/$defs/"); ok {
		id, rest, _ := strings.Cut(rest, "/")
		if root = v.defs[id]; root == nil {
			return nil
		}
		fragment = strings.TrimSuffix("/"+rest, "/")
	}
	ptr, err := jsonpointer.New(fragment)
	if err != nil {
		return nil
	}
	found, _, err := ptr.Get(root)
	if err != nil {
		return nil
	}
	schema, _ := found.(*Schema)
	return schema
}

// isWrapperErrorKind reports whether k only groups the errors of its causes.
func isWrapperErrorKind(k jsonschema.ErrorKind) bool {
	switch k.(type) {
	case *kind.Schema, *kind.Group, *kind.Reference:
		return true
	}
	return false
}

// valueAt is the value at location (unescaped JSON pointer tokens) inside root.
func valueAt(root any, location []string) (any, bool) {
	value := root
	for _, token := range location {
		switch v := value.(type) {
		case map[string]any:
			next, ok := v[token]
			if !ok {
				return nil, false
			}
			value = next
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			value = v[i]
		default:
			return nil, false
		}
	}
	return value, true
}

// useJSONSchema2020 validates using the JSON Schema 2020-12 validator
func (schema *Schema) useJSONSchema2020(settings *schemaValidationSettings, value any) error {
	cache := settings.jsonSchema2020Cache
	if cache != nil && settings.hasPerValidationFormats() {
		// The compiled validator closes over these format validators.
		cache = nil
	}
	if cache != nil {
		if cached, ok := cache.validators.Load(schema); ok {
			if validator := cached.(*jsonSchemaValidator); validator != nil {
				return validator.validate(settings, value)
			}
			return schema.visitJSON(settings, value)
		}
	}
	validator, err := schema.compileJSONSchema2020(settings)
	if err != nil {
		return err
	}
	if cache != nil {
		cache.validators.Store(schema, validator)
	}
	if validator == nil {
		return schema.visitJSON(settings, value)
	}
	return validator.validate(settings, value)
}

// compileJSONSchema2020 returns a nil validator when the built-in validator is to be used instead.
func (schema *Schema) compileJSONSchema2020(settings *schemaValidationSettings) (*jsonSchemaValidator, error) {
	usesJSONSchema2020Features := schemaUsesJSONSchema2020Features(schema)
	validator, err := newJSONSchemaValidator(schema, settings)
	if err != nil {
		if isUnsupportedJSONSchemaDialectError(err) {
			return nil, err
		}
		if !usesJSONSchema2020Features {
			return nil, nil
		}
		// A resolved OpenAPI component reference can be registered above. If a
		// reference still cannot be resolved, do not silently drop its constraints.
		// Keep the existing fallback for other compiler limitations (for example,
		// regex syntax accepted by OpenAPI but rejected by Go's regexp package).
		if strings.Contains(err.Error(), "json-pointer") && strings.Contains(err.Error(), "not found") {
			return nil, err
		}
		return nil, nil
	}
	if validator.hasInternalRefs && !usesJSONSchema2020Features {
		nonDefault, err := schemaUsesNonDefaultDialect(schema)
		if err != nil {
			return nil, err
		}
		if !nonDefault {
			return nil, nil
		}
	}
	return validator, nil
}

// schemaUsesJSONSchema2020Features checks the keywords that guard the legacy
// fallback. Annotations such as examples must not turn an ordinary reference
// into a compilation error instead of a fallback.
func schemaUsesJSONSchema2020Features(schema *Schema) bool {
	if schema == nil {
		return false
	}
	// WalkSubtree follows resolved refs and guards against cycles. Stop at the
	// first validation keyword rather than serializing the schema just to inspect it.
	err := NewSchemaRef("", schema).WalkSubtree(func(_ string, ref *SchemaRef) error {
		if schemaHasJSONSchema2020FallbackGuardKeyword(ref.Value) {
			return errJSONSchema2020FeatureFound
		}
		return nil
	})
	return errors.Is(err, errJSONSchema2020FeatureFound)
}

var errJSONSchema2020FeatureFound = errors.New("json schema 2020 validation keyword found")

func schemaHasJSONSchema2020FallbackGuardKeyword(schema *Schema) bool {
	return schema.Const != nil ||
		len(schema.PrefixItems) != 0 || schema.Contains != nil ||
		len(schema.PatternProperties) != 0 ||
		len(schema.DependentSchemas) != 0 || schema.PropertyNames != nil ||
		schema.UnevaluatedItems.Has != nil || schema.UnevaluatedItems.Schema != nil ||
		schema.UnevaluatedProperties.Has != nil || schema.UnevaluatedProperties.Schema != nil ||
		schema.If != nil || schema.Then != nil || schema.Else != nil ||
		len(schema.DependentRequired) != 0 || len(schema.Defs) != 0 ||
		schema.ContentSchema != nil
}

// oasDialectLoader answers a request for an OAS dialect's metaschema with one
// that declares JSON Schema 2020-12, so that a schema naming the dialect in
// $schema compiles. Any other URL goes to jsonschema.FileLoader, which is the
// loader a compiler has when none is set.
type oasDialectLoader struct{}

func (oasDialectLoader) Load(url string) (any, error) {
	if isOASDialect(url) {
		// An OAS dialect is JSON Schema 2020-12 with annotations added.
		return map[string]any{"$schema": jsonSchema2020URL, "$id": url}, nil
	}
	return jsonschema.FileLoader{}.Load(url)
}

const jsonSchema2020URL = "https://json-schema.org/draft/2020-12/schema"

// isOASDialect tells whether url identifies the Schema Object dialect of an
// OpenAPI version, such as https://spec.openapis.org/oas/3.1/dialect/base.
func isOASDialect(url string) bool {
	version, ok := strings.CutPrefix(url, "https://spec.openapis.org/oas/")
	return ok && strings.Contains(version, "/dialect/")
}
