package nodeindex_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/nodeend"

	"github.com/getkin/kin-openapi/internal/nodeindex"
)

// parse returns the node tree of src and the ends the parser reported for it.
func parse(t *testing.T, src string) (*yaml.Node, *nodeend.Plugin) {
	t.Helper()

	var root yaml.Node
	ends := nodeend.New()
	require.NoError(t, yaml.Load([]byte(src), &root, yaml.WithPlugin(ends)))
	return &root, ends
}

// index returns the node tree of src with its index.
func index(t *testing.T, src string) (*yaml.Node, *nodeindex.Index) {
	t.Helper()

	root, ends := parse(t, src)
	return root, nodeindex.New(root, ends)
}

// A block ends where its last descendant does, and a block scalar at the end
// of its last line.
func TestEndOf(t *testing.T) {
	t.Parallel()

	const src = "a:\n  b: 1\n  c: |\n    text\n    more\nd: 2\n"
	root, ix := index(t, src)

	mapping := root.Content[0]
	aValue := mapping.Content[1]
	line, column := ix.EndOf(aValue)
	require.Equal(t, 5, line, lastLineOfTheBlockScalar)
	require.Equal(t, 9, column, pastTheLastCharacter)

	line, column = ix.EndOf(mapping.Content[3])
	require.Equal(t, 6, line)
	require.Equal(t, 5, column, pastTheLastCharacter)

	line, _ = ix.EndOf(root)
	require.Equal(t, 6, line, "a document ends where its content does")
}

// A value the document never wrote has no extent.
func TestEndOfImplicitNull(t *testing.T) {
	t.Parallel()

	root, ix := index(t, "a:\nb: 1\n")

	line, column := ix.EndOf(root.Content[0].Content[1])
	require.Zero(t, line)
	require.Zero(t, column)
}

const (
	lastLineOfTheBlockScalar = "the block ends at the last line of its scalar"
	pastTheLastCharacter     = "the column is one past the last character"
	aTreeThisIndexNeverSaw   = "a node from another tree is not in this index"
)

// A node the index never saw gets nothing, which is how a decode tells its own
// tree from another one.
func TestHas(t *testing.T) {
	t.Parallel()

	const src = "a: 1\n"
	_, ix := index(t, src)

	foreign, _ := parse(t, src)
	require.False(t, ix.Has(foreign.Content[0]), aTreeThisIndexNeverSaw)
	require.False(t, ix.Has(nil))

	root, own := index(t, src)
	require.True(t, own.Has(root.Content[0]))
}

// An alias reports the key its anchor was defined under, not where it is used.
func TestAnchorKey(t *testing.T) {
	t.Parallel()

	const src = "base: &anchor\n  x: 1\nuse: *anchor\n"
	root, ix := index(t, src)

	mapping := root.Content[0]
	anchored := mapping.Content[1]
	key, ok := ix.AnchorKey(anchored)
	require.True(t, ok)
	require.Equal(t, 1, key.Line)

	_, ok = ix.AnchorKey(mapping.Content[0])
	require.False(t, ok)
}

// Every method is safe on a nil index, which is what a decode without origins
// carries.
func TestNilIndex(t *testing.T) {
	t.Parallel()

	var ix *nodeindex.Index
	root, _ := parse(t, "a: 1\n")
	line, column := ix.EndOf(root)
	require.Zero(t, line)
	require.Zero(t, column)
	require.False(t, ix.Has(root))
	_, ok := ix.AnchorKey(root)
	require.False(t, ok)
	require.Nil(t, nodeindex.New(nil, nil))
}

// A line break is not a character on the line it ends, so the same document
// ends its nodes in the same place with either ending. Git checks files out
// with CRLF endings on Windows.
func TestEndOfWithEitherLineEnding(t *testing.T) {
	t.Parallel()

	const src = "a:\n  c: |\n    text\n\n    more\nb: 2\n"
	for ending, text := range map[string]string{
		"lf":   src,
		"crlf": strings.ReplaceAll(src, "\n", "\r\n"),
	} {
		t.Run(ending, func(t *testing.T) {
			t.Parallel()

			root, ix := index(t, text)

			line, column := ix.EndOf(root.Content[0].Content[1])
			require.Equal(t, 5, line, lastLineOfTheBlockScalar)
			require.Equal(t, 9, column, pastTheLastCharacter)
		})
	}
}
