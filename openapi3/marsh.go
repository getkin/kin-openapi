package openapi3

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/nodeend"

	"github.com/getkin/kin-openapi/internal/nodeindex"
)

func unmarshalError(jsonUnmarshalErr error) error {
	if before, after, found := strings.Cut(jsonUnmarshalErr.Error(), "Bis"); found && before != "" {
		before = strings.ReplaceAll(before, " Go struct ", " ")
		before = strings.ReplaceAll(before, " Go ", " ")
		return fmt.Errorf("%s%s", before, strings.ReplaceAll(after, "Bis", ""))
	}
	return jsonUnmarshalErr
}

// unmarshal decodes data into v, trying yaml first and json for what the yaml
// parser will not accept. It returns the document's parsed node tree when
// origins were asked for and the data took the yaml path (json input carries
// none), so the caller can retain it (see Loader.originTrees).
func unmarshal(data []byte, v any, includeOrigin bool, location *url.URL) (*originTree, error) {
	var file string
	if location != nil {
		file = location.String()
	}

	if readAsJSON(data) {
		if unmarshalJSON(data, v) == nil {
			return nil, nil
		}
	}

	tree, yamlErr := unmarshalYAML(data, v, includeOrigin, file)
	if yamlErr == nil {
		return tree, nil
	}

	// Most importantly duplicate keys, which json resolves last-one-wins and
	// yaml rejects. Such documents load as they always did, without origins.
	// See https://github.com/getkin/kin-openapi/issues/680
	var jsonErr error
	if mayBeJSON(data) {
		if jsonErr = unmarshalJSON(data, v); jsonErr == nil {
			return nil, nil
		}
	}

	// Every attempt failed: return what each one said
	return nil, unmarshalErrors(jsonErr, yamlErr)
}

// readAsJSON reports whether data, if it is json, is to be read by the json
// path even though it parses as yaml. A raw U+0085 is a character to json and
// a line break to yaml, which folds it into a space, so a json document
// holding one is read as json and carries no origins. It is the only
// character json leaves raw that yaml breaks a line on: json escapes every
// other one, U+2028 included, and yaml reads U+00A0 as content.
func readAsJSON(data []byte) bool {
	return bytes.Contains(data, []byte("\u0085")) && mayBeJSON(data)
}

// mayBeJSON reports whether data could hold a JSON value: whether its first
// byte past JSON's whitespace can start one. Data that cannot is not tried as
// JSON, so a YAML document's error is not followed by the JSON parser's
// complaint about its first byte.
func mayBeJSON(data []byte) bool {
	data = bytes.TrimLeft(data, " \t\r\n")
	return len(data) != 0 && strings.IndexByte(`{["-0123456789tfn`, data[0]) >= 0
}

// unmarshalErrors wraps the error of each decode that was attempted.
func unmarshalErrors(jsonErr, yamlErr error) error {
	if jsonErr == nil {
		return fmt.Errorf("failed to unmarshal data: yaml error: %w", yamlErr)
	}
	return fmt.Errorf("failed to unmarshal data: json error: %w, yaml error: %w", jsonErr, yamlErr)
}

// parseYAML parses data into root. Documents are UTF-8: the YAML parser would
// read one starting with a UTF-16 byte order mark as UTF-16, which neither
// the JSON path nor the line numbers of origins account for.
//
// The parser reports where each node ends to ends, when it is not nil.
func parseYAML(data []byte, root *yaml.Node, ends *nodeend.Plugin) error {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		return errors.New("only UTF-8 documents are supported, not UTF-16")
	}
	opts := []yaml.Option{yaml.WithV3Defaults()}
	if ends != nil {
		opts = append(opts, yaml.WithPlugin(ends))
	}
	// yaml.Unmarshal takes no options. A loader that is read once does what
	// Unmarshal does: it decodes the first document, and nothing when the
	// input holds none.
	loader, err := yaml.NewLoader(bytes.NewReader(data), opts...)
	if err != nil {
		return err
	}
	if err := loader.Load(root); err != nil && err != io.EOF {
		return err
	}
	return nil
}

// unmarshalYAML decodes data into v in one parse, straight into the types via
// UnmarshalYAML, with origins read off the nodes. A JSON document gets origins
// too, since JSON parses as YAML.
func unmarshalYAML(data []byte, v any, includeOrigin bool, file string) (*originTree, error) {
	var root yaml.Node
	var nodeEnds *nodeend.Plugin
	if includeOrigin {
		nodeEnds = nodeend.New()
	}
	if err := parseYAML(data, &root, nodeEnds); err != nil {
		return nil, err
	}
	if err := prepareScalars(&root); err != nil {
		return nil, err
	}

	var ends *nodeindex.Index
	if includeOrigin {
		var release func()
		ends, release = installOriginState(&root, nodeEnds, file)
		defer release()
	}

	if err := root.Decode(v); err != nil {
		return nil, nameFields(err, &root)
	}
	if !includeOrigin {
		return nil, nil
	}

	// Retained so a $ref to an arbitrary top-level key can be decoded from its
	// own node; that path resolves through plain data, which carries no
	// positions.
	node := &root
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		node = root.Content[0]
	}
	stampRootOrigin(v, node)
	return &originTree{node: node, file: file, ends: ends}, nil
}

// installOriginState gives the decode about to run the file and index its
// UnmarshalYAML calls read, and returns the index along with the release to
// call when the decode ends.
//
// The state is the only thing a decode shares with another, so it is held under
// the lock, and a decode that produces no origins neither installs nor takes
// it. Releasing matters beyond the lock: the state holds an index over the
// whole node tree, which leaving it set would pin until the next decode
// replaced it, whether or not anything kept the tree. A caller that does need
// it gets it on the returned originTree.
func installOriginState(root *yaml.Node, nodeEnds *nodeend.Plugin, file string) (*nodeindex.Index, func()) {
	originMu.Lock()
	ends := nodeindex.New(root, nodeEnds)
	originState.Store(&originDecode{file: file, ends: ends})
	return ends, func() {
		originState.Store(nil)
		originMu.Unlock()
	}
}
