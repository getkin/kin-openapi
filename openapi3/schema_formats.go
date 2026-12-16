package openapi3

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

// FormatValidator is an interface for custom format validators.
type FormatValidator[T any] interface {
	Validate(value T) error
}

// StringFormatValidator is a type alias for FormatValidator[string]
type StringFormatValidator = FormatValidator[string]

// NumberFormatValidator is a type alias for FormatValidator[float64]
type NumberFormatValidator = FormatValidator[float64]

// IntegerFormatValidator is a type alias for FormatValidator[int64]
type IntegerFormatValidator = FormatValidator[int64]

var (
	// SchemaStringFormats is a map of custom string format validators.
	SchemaStringFormats = make(map[string]StringFormatValidator)
	// SchemaNumberFormats is a map of custom number format validators.
	SchemaNumberFormats = make(map[string]NumberFormatValidator)
	// SchemaIntegerFormats is a map of custom integer format validators.
	SchemaIntegerFormats = make(map[string]IntegerFormatValidator)
)

const (
	// FormatOfStringForUUIDOfRFC4122 is an optional predefined format for UUID v1-v5 as specified by RFC4122
	FormatOfStringForUUIDOfRFC4122 = `^(?:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-5][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}|00000000-0000-0000-0000-000000000000)$`

	// FormatOfStringForUUIDOfRFC9562 is an optional predefined format for UUID v1-v8 as specified by RFC9562,
	// which obsoletes RFC4122. In addition to the versioned layout it also accepts the special Nil UUID
	// (all zeroes) and Max UUID (all ones) defined in sections 5.9 and 5.10 of the RFC.
	FormatOfStringForUUIDOfRFC9562 = `^(?:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}|00000000-0000-0000-0000-000000000000|[fF]{8}-[fF]{4}-[fF]{4}-[fF]{4}-[fF]{12})$`

	// FormatOfStringForEmail pattern catches only some suspiciously wrong-looking email addresses.
	// Use DefineStringFormat(...) if you need something stricter.
	FormatOfStringForEmail = `^[^@]+@[^@<>",\s]+$`

	// FormatOfStringByte is a regexp for base64-encoded characters, for example, "U3dhZ2dlciByb2Nrcw=="
	FormatOfStringByte = `(^$|^[a-zA-Z0-9+/\-_]*=*$)`

	// FormatOfStringDate is a RFC3339 date format regexp, for example "2017-07-21".
	FormatOfStringDate = `^[0-9]{4}-(0[1-9]|10|11|12)-(0[1-9]|[12][0-9]|3[01])$`

	// FormatOfStringDateTime is a RFC3339 date-time format regexp, for example "2017-07-21T17:32:28Z".
	// RFC 3339 section 5.6 allows the "T" and "Z" separators to alternatively be lowercase.
	FormatOfStringDateTime = `^[0-9]{4}-(0[1-9]|10|11|12)-(0[1-9]|[12][0-9]|3[01])[Tt]([0-1][0-9]|2[0-3]):[0-5][0-9]:([0-5][0-9]|60)(\.[0-9]+)?([Zz]|(\+|-)([0-1][0-9]|2[0-3]):[0-5][0-9])$`
)

func init() {
	DefineStringFormatValidator("byte", NewRegexpFormatValidator(FormatOfStringByte))
	DefineStringFormatValidator("date", newDateFormatValidator(FormatOfStringDate))
	DefineStringFormatValidator("date-time", newDateFormatValidator(FormatOfStringDateTime))
	DefineIntegerFormatValidator("int32", NewRangeFormatValidator(int64(math.MinInt32), int64(math.MaxInt32)))
	DefineIntegerFormatValidator("int64", NewRangeFormatValidator(int64(math.MinInt64), int64(math.MaxInt64)))
}

// DefineIPv4Format opts in ipv4 format validation on top of OAS 3 spec
func DefineIPv4Format() {
	DefineStringFormatValidator("ipv4", NewIPValidator(true))
}

// DefineIPv6Format opts in ipv6 format validation on top of OAS 3 spec
func DefineIPv6Format() {
	DefineStringFormatValidator("ipv6", NewIPValidator(false))
}

type stringRegexpFormatValidator struct {
	re *regexp.Regexp
}

func (s stringRegexpFormatValidator) Validate(value string) error {
	if !s.re.MatchString(value) {
		return fmt.Errorf(`string doesn't match pattern "%s"`, s.re.String())
	}
	return nil
}

type callbackValidator[T any] struct {
	fn func(T) error
}

func (c callbackValidator[T]) Validate(value T) error {
	return c.fn(value)
}

type rangeFormat[T int64 | float64] struct {
	min, max T
}

func (r rangeFormat[T]) Validate(value T) error {
	if value < r.min || value > r.max {
		return fmt.Errorf("value should be between %v and %v", r.min, r.max)
	}
	return nil
}

// NewRangeFormatValidator creates a new FormatValidator that validates the value is within a given range.
func NewRangeFormatValidator[T int64 | float64](min, max T) FormatValidator[T] {
	return rangeFormat[T]{min: min, max: max}
}

// validateIntegerFormat converts a JSON number for an integer format validator. A float64
// outside the int64 range wraps back into it on conversion, so it is rejected here instead.
func validateIntegerFormat(validator IntegerFormatValidator, value float64) error {
	switch {
	case value == float64(math.MaxInt64): // math.MaxInt64 has no float64 representation: it rounds up to 2^63
		return validator.Validate(math.MaxInt64)
	case value >= float64(math.MinInt64) && value < float64(math.MaxInt64):
		return validator.Validate(int64(value))
	default:
		return fmt.Errorf("value should be between %v and %v", int64(math.MinInt64), int64(math.MaxInt64))
	}
}

// NewRegexpFormatValidator creates a new FormatValidator that uses a regular expression to validate the value.
func NewRegexpFormatValidator(pattern string) StringFormatValidator {
	re, err := regexp.Compile(pattern)
	if err != nil {
		err := fmt.Errorf("string regexp format has invalid pattern %q: %w", pattern, err)
		panic(err)
	}
	return stringRegexpFormatValidator{re: re}
}

// newDateFormatValidator matches the value against pattern, which only matches strings starting with
// a YYYY-MM-DD date, then checks that its month has this day, as RFC 3339 requires (section 5.7).
// For a date-time, it also checks that a leap second (second 60) falls on the last minute of a UTC day.
func newDateFormatValidator(pattern string) StringFormatValidator {
	re := NewRegexpFormatValidator(pattern)
	return NewCallbackValidator(func(value string) error {
		if err := re.Validate(value); err != nil {
			return err
		}
		if _, err := time.Parse(time.DateOnly, value[:len(time.DateOnly)]); err != nil {
			return err
		}
		if len(value) > len(time.DateOnly) && value[17:19] == "60" {
			// time.Parse rejects second 60, so parse the time with second 59 to apply the offset.
			t, err := time.Parse(time.RFC3339, strings.ToUpper(value[:17]+"59"+value[19:]))
			if err != nil {
				return err
			}
			if t = t.UTC(); t.Hour() != 23 || t.Minute() != 59 {
				return errors.New("second 60 is only allowed at 23:59 UTC")
			}
		}
		return nil
	})
}

// NewCallbackValidator creates a new FormatValidator that uses a callback function to validate the value.
func NewCallbackValidator[T any](fn func(T) error) FormatValidator[T] {
	return callbackValidator[T]{fn: fn}
}

// DefineStringFormatValidator defines a custom format validator for a given string format.
func DefineStringFormatValidator(name string, validator StringFormatValidator) {
	SchemaStringFormats[name] = validator
}

// DefineNumberFormatValidator defines a custom format validator for a given number format.
func DefineNumberFormatValidator(name string, validator NumberFormatValidator) {
	SchemaNumberFormats[name] = validator
}

// DefineIntegerFormatValidator defines a custom format validator for a given integer format.
func DefineIntegerFormatValidator(name string, validator IntegerFormatValidator) {
	SchemaIntegerFormats[name] = validator
}

func isNumberFormat(format string) bool {
	switch format {
	case "float", "double":
		return true
	}
	_, ok := SchemaNumberFormats[format]
	return ok
}

func isIntegerFormat(format string) bool {
	switch format {
	case "int32", "int64":
		return true
	}
	_, ok := SchemaIntegerFormats[format]
	return ok
}

func isStringFormat(format string) bool {
	switch format {
	// Supported by OpenAPIv3.0.3:
	// https://spec.openapis.org/oas/v3.0.3
	case "byte", "binary", "date", "date-time", "password":
		return true
	// In JSON Draft-07 (not validated yet though):
	// https://json-schema.org/draft-07/json-schema-release-notes.html#formats
	case "iri", "iri-reference", "uri-template", "idn-email", "idn-hostname":
		return true
	case "json-pointer", "relative-json-pointer", "regex", "time":
		return true
	// In JSON Draft 2019-09 (not validated yet though):
	// https://json-schema.org/draft/2019-09/release-notes.html#format-vocabulary
	case "duration", "uuid":
		return true
	// Defined in some other specification
	case "email", "hostname", "ipv4", "ipv6", "uri", "uri-reference":
		return true
	}
	_, ok := SchemaStringFormats[format]
	return ok
}

// DefineStringFormat defines a regexp pattern for a given string format
//
// Deprecated: Use openapi3.DefineStringFormatValidator(name, NewRegexpFormatValidator(pattern)) instead.
func DefineStringFormat(name string, pattern string) {
	DefineStringFormatValidator(name, NewRegexpFormatValidator(pattern))
}

// DefineStringFormatCallback defines a callback function for a given string format
//
// Deprecated: Use openapi3.DefineStringFormatValidator(name, NewCallbackValidator(fn)) instead.
func DefineStringFormatCallback(name string, callback func(string) error) {
	DefineStringFormatValidator(name, NewCallbackValidator(callback))
}

// NewIPValidator creates a new FormatValidator that validates the value is an IP address.
func NewIPValidator(isIPv4 bool) FormatValidator[string] {
	return callbackValidator[string]{fn: func(ip string) error {
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			return newSchemaError(nil, ip).withReason("Not an IP address")
		}
		if isIPv4 && !addr.Is4() {
			return newSchemaError(nil, ip).withReason("Not an IPv4 address (it's IPv6)")
		}
		if !isIPv4 && !addr.Is6() {
			return newSchemaError(nil, ip).withReason("Not an IPv6 address (it's IPv4)")
		}
		// netip.ParseAddr accepts a scoped address such as "fe80::1%eth0", but a zone
		// is not part of the address syntax of RFC 4291, section 2.2.
		if addr.Zone() != "" {
			return newSchemaError(nil, ip).withReason("Not an IPv6 address (it has a zone)")
		}
		return nil
	}}
}
