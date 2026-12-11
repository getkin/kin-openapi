package openapi3

import (
	"reflect"
	"sync"
)

// SchemaValidationOption describes options a user has when validating request / response bodies.
type SchemaValidationOption func(*schemaValidationSettings)

type RegexCompilerFunc func(expr string) (RegexMatcher, error)

type RegexMatcher interface {
	MatchString(s string) bool
}

type schemaValidationSettings struct {
	failfast                    bool
	multiError                  bool
	asreq, asrep                bool // exclusive (XOR) fields
	formatValidationEnabled     bool
	patternValidationDisabled   bool
	readOnlyValidationDisabled  bool
	writeOnlyValidationDisabled bool
	useJSONSchema2020           bool // Use JSON Schema 2020-12 validator for OpenAPI 3.1
	jsonSchema2020Cache         *JSONSchema2020Cache

	regexCompiler RegexCompilerFunc

	onceSettingDefaults sync.Once
	defaultsSet         func()

	customizeMessageError      func(err *SchemaError) string
	schemaErrorDetailsDisabled bool

	// Per-validation format validators (checked before global ones)
	stringFormats  map[string]StringFormatValidator
	numberFormats  map[string]NumberFormatValidator
	integerFormats map[string]IntegerFormatValidator

	// visitedSchemas provides pointer-identity cycle detection for runtime
	// validation, matching the stack-based detection in Schema.validate().
	// Only visitedSchemas[visitedSchemasStart:] were visited for the current value.
	visitedSchemas []*Schema
	visitedBase    int

	// visited records whether an object or array fits a schema, so that it is
	// checked once per schema, not once per path leading to it.
	visited map[visitKey]bool
	// inSubschema counts the allOf, anyOf, oneOf and not subschemas being visited.
	// Only inside one can a value meet the same schema twice.
	inSubschema int
}

// visitKey identifies an object or array by its address, so it must not be copied or changed.
type visitKey struct {
	schema *Schema
	value  uintptr
	n      int
}

// visitKeyOf returns the key to record the result of visiting value with schema, if there is one.
func (s *schemaValidationSettings) visitKeyOf(schema *Schema, value any) (visitKey, bool) {
	if s.inSubschema == 0 || s.setsDefaults() {
		return visitKey{}, false
	}
	switch v := value.(type) {
	case map[string]any:
		return visitKey{schema: schema, value: reflect.ValueOf(v).Pointer()}, true
	case []any:
		return visitKey{schema: schema, value: reflect.ValueOf(v).Pointer(), n: len(v)}, true
	}
	return visitKey{}, false
}

// setsDefaults says whether the visit writes defaults into the value.
// If not, anyOf and oneOf need not copy it, and copying would change its address.
func (s *schemaValidationSettings) setsDefaults() bool {
	return s.defaultsSet != nil && (s.asreq || s.asrep)
}

// FailFast returns schema validation errors quicker.
func FailFast() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.failfast = true }
}

func MultiErrors() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.multiError = true }
}

func VisitAsRequest() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.asreq, s.asrep = true, false }
}

func VisitAsResponse() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.asreq, s.asrep = false, true }
}

// EnableFormatValidation setting makes Validate not return an error when validating documents that mention schema formats that are not defined by the OpenAPIv3 specification.
func EnableFormatValidation() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.formatValidationEnabled = true }
}

// DisablePatternValidation setting makes Validate not return an error when validating patterns that are not supported by the Go regexp engine.
func DisablePatternValidation() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.patternValidationDisabled = true }
}

// DisableReadOnlyValidation setting makes Validate not return an error when validating properties marked as read-only
func DisableReadOnlyValidation() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.readOnlyValidationDisabled = true }
}

// DisableWriteOnlyValidation setting makes Validate not return an error when validating properties marked as write-only
func DisableWriteOnlyValidation() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.writeOnlyValidationDisabled = true }
}

// DefaultsSet executes the given callback (once) IFF schema validation set default values.
func DefaultsSet(f func()) SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.defaultsSet = f }
}

// SetSchemaErrorMessageCustomizer allows to override the schema error message.
// If the passed function returns an empty string, it returns to the previous Error() implementation.
func SetSchemaErrorMessageCustomizer(f func(err *SchemaError) string) SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.customizeMessageError = f }
}

// DisableSchemaErrorDetails leaves the schema and the value out of the message of schema errors,
// so that it presents only the reason. Values may hold sensitive inputs, such as secrets.
//
// It also applies to the SchemaErrors that format validators return, wrapped or not.
//
// It cannot be used together with EnableJSONSchema2020 (hence with openapi3filter on
// OpenAPI 3.1+ documents): validation then fails with ErrSchemaErrorDetailsWithJSONSchema2020.
func DisableSchemaErrorDetails() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.schemaErrorDetailsDisabled = true }
}

// SetSchemaRegexCompiler allows to override the regex implementation used to validate field "pattern".
func SetSchemaRegexCompiler(c RegexCompilerFunc) SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.regexCompiler = c }
}

// WithStringFormatValidators adds per-validation string format validators.
// These validators are checked before global SchemaStringFormats and allow
// different validations for the same format name across different specs.
func WithStringFormatValidators(validators map[string]StringFormatValidator) SchemaValidationOption {
	return func(s *schemaValidationSettings) {
		s.stringFormats = validators
	}
}

// WithStringFormatValidator adds a single per-validation string format validator.
// This validator is checked before global SchemaStringFormats and allows
// different validations for the same format name across different specs.
func WithStringFormatValidator(name string, validator StringFormatValidator) SchemaValidationOption {
	return func(s *schemaValidationSettings) {
		if s.stringFormats == nil {
			s.stringFormats = make(map[string]StringFormatValidator)
		}
		s.stringFormats[name] = validator
	}
}

// WithNumberFormatValidators adds per-validation number format validators.
// These validators are checked before global SchemaNumberFormats and allow
// different validations for the same format name across different specs.
func WithNumberFormatValidators(validators map[string]NumberFormatValidator) SchemaValidationOption {
	return func(s *schemaValidationSettings) {
		s.numberFormats = validators
	}
}

// WithNumberFormatValidator adds a single per-validation number format validator.
// This validator is checked before global SchemaNumberFormats and allows
// different validations for the same format name across different specs.
func WithNumberFormatValidator(name string, validator NumberFormatValidator) SchemaValidationOption {
	return func(s *schemaValidationSettings) {
		if s.numberFormats == nil {
			s.numberFormats = make(map[string]NumberFormatValidator)
		}
		s.numberFormats[name] = validator
	}
}

// WithIntegerFormatValidators adds per-validation integer format validators.
// These validators are checked before global SchemaIntegerFormats and allow
// different validations for the same format name across different specs.
func WithIntegerFormatValidators(validators map[string]IntegerFormatValidator) SchemaValidationOption {
	return func(s *schemaValidationSettings) {
		s.integerFormats = validators
	}
}

// WithIntegerFormatValidator adds a single per-validation integer format validator.
// This validator is checked before global SchemaIntegerFormats and allows
// different validations for the same format name across different specs.
func WithIntegerFormatValidator(name string, validator IntegerFormatValidator) SchemaValidationOption {
	return func(s *schemaValidationSettings) {
		if s.integerFormats == nil {
			s.integerFormats = make(map[string]IntegerFormatValidator)
		}
		s.integerFormats[name] = validator
	}
}

// EnableJSONSchema2020 enables JSON Schema 2020-12 compliant validation.
// This enables support for OpenAPI 3.1 and JSON Schema 2020-12 features.
// When enabled, validation uses the jsonschema library instead of the built-in validator.
// When JSON Schema 2020-12 keywords are used, unresolved schema references are
// returned to the caller instead of being silently ignored by falling back to
// the built-in validator.
func EnableJSONSchema2020() SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.useJSONSchema2020 = true }
}

// JSONSchema2020Cache keeps the validators that EnableJSONSchema2020 compiles,
// one per *Schema, so that each schema is compiled once rather than on every
// validation. The caller decides its lifetime: a cache holds on to every schema
// it was used with until the cache itself is dropped. A schema must not be
// modified once it was validated through a cache.
// The zero value is ready to use. A JSONSchema2020Cache is safe for concurrent use.
type JSONSchema2020Cache struct {
	validators sync.Map // map[*Schema]*jsonSchemaValidator, nil for the built-in validator
}

// WithJSONSchema2020Cache makes EnableJSONSchema2020 validation reuse the
// validators kept in cache. It has no effect together with per-validation
// format validators (WithStringFormatValidator and the like).
// With openapi3filter, pass it in Options.SchemaValidationOptions.
func WithJSONSchema2020Cache(cache *JSONSchema2020Cache) SchemaValidationOption {
	return func(s *schemaValidationSettings) { s.jsonSchema2020Cache = cache }
}

func (s *schemaValidationSettings) hasPerValidationFormats() bool {
	return len(s.stringFormats) != 0 || len(s.numberFormats) != 0 || len(s.integerFormats) != 0
}

func newSchemaValidationSettings(opts ...SchemaValidationOption) *schemaValidationSettings {
	settings := &schemaValidationSettings{}
	for _, opt := range opts {
		opt(settings)
	}
	return settings
}
