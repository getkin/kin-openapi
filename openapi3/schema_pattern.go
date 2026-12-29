package openapi3

import (
	"fmt"
	"regexp"
	"strconv"
)

// The first alternative consumes escaped backslashes, so that \\u0041 stays a backslash then "u0041".
// The second matches a surrogate pair, which ECMA-262 reads as the single code
// point above the BMP the pair encodes; rewritten as two surrogate escapes it
// would compile in Go but match nothing a JSON string can hold.
var patRewriteCodepoints = regexp.MustCompile(`\\\\|\\u[dD][89aAbB][0-9A-Fa-f]{2}\\u[dD][c-fC-F][0-9A-Fa-f]{2}|\\u[0-9A-Fa-f]{4}`)

// See https://pkg.go.dev/regexp/syntax
func intoGoRegexp(re string) string {
	return patRewriteCodepoints.ReplaceAllStringFunc(re, func(m string) string {
		if m == `\\` {
			return m
		}
		if len(m) == len(`\uD83D\uDE00`) {
			high, _ := strconv.ParseInt(m[2:6], 16, 32)
			low, _ := strconv.ParseInt(m[8:12], 16, 32)
			codePoint := 0x10000 + (high-0xD800)<<10 + (low - 0xDC00)
			return `\x{` + strconv.FormatInt(codePoint, 16) + `}`
		}
		return `\x{` + m[len(`\u`):] + `}`
	})
}

// NOTE: racey WRT [writes to schema.Pattern] vs [reads schema.Pattern then writes to compiledPatterns]
// settings may be nil, as when validating the schema itself.
func (schema *Schema) compilePattern(settings *schemaValidationSettings, c RegexCompilerFunc) (cp RegexMatcher, err error) {
	pattern := schema.Pattern
	if c != nil {
		cp, err = c(pattern)
	} else {
		cp, err = regexp.Compile(intoGoRegexp(pattern))
	}
	if err != nil {
		schemaErr := settings.newSchemaError(schema, nil).
			withField("pattern").
			withReason(fmt.Sprintf("cannot compile pattern %q: %v", pattern, err)).
			withOrigin(err)
		// A failed compile can yield a typed nil, which no call site's nil check catches.
		cp = nil
		err = newSchemaPatternRegexError(pattern, schemaErr, schema.Origin)
		return
	}

	// compiledPatterns is keyed by the pattern alone and records nothing about the
	// compiler, so only the default compiler's matchers may go in it. Caching a
	// custom compiler's matcher would hand it to callers that did not ask for one.
	if c == nil {
		compiledPatterns.Store(pattern, cp)
	}
	return
}
