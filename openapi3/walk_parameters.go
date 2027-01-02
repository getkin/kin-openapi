package openapi3

import (
	"maps"
	"slices"
	"strconv"
)

// WalkParametersFunc is called once for each parameter visited by
// WalkParameters.
//
// jsonPointer is the RFC 6901 JSON Pointer of the parameter within the
// document, e.g. "/components/parameters/Limit" or
// "/paths/~1pets/get/parameters/0". For a parameter referenced from several
// places it is the pointer of the first visit, and components are visited
// first, so a shared parameter is reported at its definition. param is
// non-nil and param.Value is non-nil; the callback may modify param.Value in
// place, so WalkParameters serves transformers and not only read-only
// inspection.
//
// Returning a non-nil error aborts the walk and is returned by
// WalkParameters.
type WalkParametersFunc func(jsonPointer string, param *ParameterRef) error

// WalkParameters visits every parameter reachable from the document exactly
// once, invoking fn for each. It follows resolved $ref targets (param.Value),
// so each distinct *Parameter is visited a single time regardless of how many
// references point at it. Maps are visited in sorted key order, so the
// traversal is deterministic.
//
// It covers components.parameters, path items, operations, callbacks, and
// webhooks. It is the parameter counterpart of WalkSchemas: useful for
// validation, linting, parameter transformation, and documentation, without
// re-deriving the (easy to get wrong) traversal.
func (doc *T) WalkParameters(fn WalkParametersFunc) error {
	if doc == nil {
		return nil
	}
	w := parameterWalker{fn: fn, seen: make(map[*Parameter]struct{})}
	if c := doc.Components; c != nil {
		for _, name := range slices.Sorted(maps.Keys(c.Parameters)) {
			if err := w.parameter("/components/parameters/"+escapeRefString(name), c.Parameters[name]); err != nil {
				return err
			}
		}
	}
	items := pathItemWalker{
		pathItem: func(ptr string, item *PathItem) error {
			return w.parameters(ptr, item.Parameters)
		},
		operation: func(ptr string, visit OperationVisit) error {
			return w.parameters(ptr, visit.Operation.Parameters)
		},
	}
	return items.document(doc)
}

type parameterWalker struct {
	fn   WalkParametersFunc
	seen map[*Parameter]struct{}
}

func (w *parameterWalker) parameters(ptr string, parameters Parameters) error {
	for i, pr := range parameters {
		if err := w.parameter(ptr+"/parameters/"+strconv.Itoa(i), pr); err != nil {
			return err
		}
	}
	return nil
}

func (w *parameterWalker) parameter(ptr string, pr *ParameterRef) error {
	if pr == nil || pr.Value == nil {
		return nil
	}
	if _, ok := w.seen[pr.Value]; ok {
		return nil
	}
	w.seen[pr.Value] = struct{}{}
	return w.fn(ptr, pr)
}
