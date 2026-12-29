package openapi3

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPattern(t *testing.T) {
	t.Parallel()

	_, err := regexp.Compile("^[a-zA-Z\\u0080-\\u024F\\s\\/\\-\\)\\(\\`\\.\\\"\\']+$") //nolint:staticcheck
	require.EqualError(t, err, "error parsing regexp: invalid escape sequence: `\\u`")

	_, err = regexp.Compile(`^[a-zA-Z\x{0080}-\x{024F}]+$`)
	require.NoError(t, err)

	require.Equal(t, `^[a-zA-Z\x{0080}-\x{024F}]+$`, intoGoRegexp(`^[a-zA-Z\u0080-\u024F]+$`))
	require.Equal(t, `^[6789a-zA-Z\x{0080}-\x{024F}]+$`, intoGoRegexp(`^[6789a-zA-Z\u0080-\u024F]+$`))
	require.Equal(t, `^[\x{4e00}-\x{9fa5}\x{00E9}]+$`, intoGoRegexp(`^[\u4e00-\u9fa5\u00E9]+$`))
	require.Equal(t, `^\\u00ab\\\x{00ab}$`, intoGoRegexp(`^\\u00ab\\\u00ab$`))

	schema := NewStringSchema().WithPattern(`^[\u4e00-\u9fa5]+$`)
	require.NoError(t, schema.Validate(t.Context()))
	require.NoError(t, schema.VisitJSON("中文"))
	require.Error(t, schema.VisitJSON("abc"))

	// A surrogate pair is one code point above the BMP in ECMA-262, so the
	// pair must become a single Go escape: two surrogate escapes compile in
	// Go but match nothing a JSON string can hold.
	require.Equal(t, `^\x{1f600}$`, intoGoRegexp(`^\uD83D\uDE00$`))
	schema = NewStringSchema().WithPattern(`^\uD83D\uDE00$`)
	require.NoError(t, schema.VisitJSON("\U0001f600"))
	require.Error(t, schema.VisitJSON("a"))

	schema = NewStringSchema().WithPattern(`^\\u00AB$`)
	require.NoError(t, schema.VisitJSON(`\u00AB`))
	require.Error(t, schema.VisitJSON("\\«"))
}

func TestSchemaPatternCache(t *testing.T) {
	t.Parallel()

	var schema Schema

	schema.Pattern = `^[a-zA-Z\x{0080}-\x{024F}]+$`
	cp, err := schema.compilePattern(nil, nil)
	require.NoError(t, err)
	require.NotNil(t, cp)

	// The compiled pattern should be cached
	v, ok := compiledPatterns.Load(schema.Pattern)
	require.True(t, ok)
	require.Equal(t, cp, v)
}
