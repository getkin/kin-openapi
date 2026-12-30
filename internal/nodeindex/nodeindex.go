// Package nodeindex holds, for a YAML node tree, the two things a node does
// not carry: where it ends, and which key an anchor was defined under.
package nodeindex

import (
	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/nodeend"
)

// Index answers questions about the nodes of one tree.
type Index struct {
	// ends is what the parser reported while it composed the tree.
	ends *nodeend.Plugin
	// nodes is every node of the tree, which is how a decode tells its own
	// tree from another one.
	nodes map[*yaml.Node]struct{}
	// anchorKey is the key heading each anchored node, so an alias can report
	// where the content it points at is defined.
	anchorKey map[*yaml.Node]*yaml.Node
}

// New indexes the tree under root. ends is the plugin the tree was parsed
// with. Ends are per file: a $ref into another document is decoded
// separately, with its own plugin.
func New(root *yaml.Node, ends *nodeend.Plugin) *Index {
	if root == nil {
		return nil
	}
	ix := &Index{ends: ends, nodes: map[*yaml.Node]struct{}{}, anchorKey: map[*yaml.Node]*yaml.Node{}}
	ix.add(root)
	return ix
}

// add records n and the nodes under it.
func (ix *Index) add(n *yaml.Node) {
	if n == nil {
		return
	}
	ix.nodes[n] = struct{}{}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if v := n.Content[i+1]; v.Anchor != "" {
				ix.anchorKey[v] = n.Content[i]
			}
		}
	}
	for _, c := range n.Content {
		ix.add(c)
	}
}

// isImplicitNull reports whether n is a value the document never wrote: the
// parser represents it as an empty null scalar. One written as null or ~ has
// text, and a position of its own.
func isImplicitNull(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag == "!!null" && n.Value == ""
}

// EndOf returns the position just past the last character of node, or zeros
// for a node with no extent.
func (ix *Index) EndOf(node *yaml.Node) (int, int) {
	if ix == nil || node == nil || ix.ends == nil {
		return 0, 0
	}
	if isImplicitNull(node) {
		// The parser gives a value that was never written the position of the
		// next token. A node with no text of its own has no extent.
		return 0, 0
	}
	if node.Kind == yaml.DocumentNode {
		// The parser reports no end for a document: it ends where its content
		// does.
		if len(node.Content) == 0 {
			return 0, 0
		}
		return ix.EndOf(node.Content[0])
	}
	line, column, ok := ix.ends.End(node)
	if !ok {
		return 0, 0
	}
	return line, column
}

// AnchorKey returns the key the anchored node was defined under.
func (ix *Index) AnchorKey(anchored *yaml.Node) (*yaml.Node, bool) {
	if ix == nil {
		return nil, false
	}
	k, ok := ix.anchorKey[anchored]
	return k, ok
}

// Has reports whether node is part of the tree this index was built from.
func (ix *Index) Has(node *yaml.Node) bool {
	if ix == nil || node == nil {
		return false
	}
	_, ok := ix.nodes[node]
	return ok
}
