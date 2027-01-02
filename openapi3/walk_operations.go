package openapi3

import (
	"maps"
	"slices"
)

// OperationContainer is the part of a document that holds an operation.
type OperationContainer int

const (
	// OperationInPaths is an operation of a path item under paths.
	OperationInPaths OperationContainer = iota
	// OperationInWebhooks is an operation of a webhook.
	OperationInWebhooks
	// OperationInCallbacks is an operation of a callback, declared under an
	// operation or under components.callbacks.
	OperationInCallbacks
)

// OperationVisit is one operation visited by WalkOperations.
type OperationVisit struct {
	// Container says which part of the document holds the operation, so that
	// a callback can skip the parts it has no use for.
	Container OperationContainer
	// Key is the key of the path item: the path template under paths, the
	// name of the webhook, or the runtime expression of the callback.
	Key string
	// Method is the HTTP method, in upper case for the fixed fields and as
	// written for an additional operation.
	Method string
	// PathItem holds the operation, and the parameters, servers, summary and
	// description that the operation shares with its siblings.
	PathItem *PathItem
	// Operation is non-nil. The callback may modify it in place.
	Operation *Operation
}

// WalkOperationsFunc is called once for each operation visited by
// WalkOperations.
//
// jsonPointer is the RFC 6901 JSON Pointer of the operation within the
// document, e.g. "/paths/~1pets/get", "/webhooks/newPet/post" or
// "/paths/~1pets/post/callbacks/onEvent/{$request.body#~1url}/post".
//
// Returning a non-nil error aborts the walk and is returned by
// WalkOperations.
type WalkOperationsFunc func(jsonPointer string, visit OperationVisit) error

// WalkOperations visits every operation of the document, invoking fn for
// each. Maps are visited in sorted key order, so the traversal is
// deterministic.
//
// It covers components.callbacks, paths with the callbacks of their
// operations, and webhooks with theirs. A callback is visited once, at its
// first position, and components are visited first, so a callback that
// several operations reference is reported at its definition. A path item
// that two paths reference is visited under each path, since it declares an
// operation for each.
//
// It is the operation counterpart of WalkSchemas and WalkParameters: useful
// for validation, linting, transformation, and documentation, without
// re-deriving the traversal.
func (doc *T) WalkOperations(fn WalkOperationsFunc) error {
	if doc == nil {
		return nil
	}
	w := operationWalker{fn: fn, seenCallbacks: make(map[*Callback]struct{})}
	return w.document(doc)
}

type operationWalker struct {
	fn WalkOperationsFunc
	// A callback's operations can list the same callback, so a callback can
	// reach itself.
	seenCallbacks map[*Callback]struct{}
}

func (w *operationWalker) document(doc *T) error {
	if c := doc.Components; c != nil {
		for _, name := range slices.Sorted(maps.Keys(c.Callbacks)) {
			if cbr := c.Callbacks[name]; cbr != nil && cbr.Value != nil {
				if err := w.callback("/components/callbacks/"+escapeRefString(name), cbr.Value); err != nil {
					return err
				}
			}
		}
	}
	if doc.Paths != nil {
		items := doc.Paths.Map()
		for _, path := range slices.Sorted(maps.Keys(items)) {
			if err := w.pathItem("/paths/"+escapeRefString(path), OperationInPaths, path, items[path]); err != nil {
				return err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Webhooks)) {
		if err := w.pathItem("/webhooks/"+escapeRefString(name), OperationInWebhooks, name, doc.Webhooks[name]); err != nil {
			return err
		}
	}
	return nil
}

func (w *operationWalker) pathItem(ptr string, container OperationContainer, key string, item *PathItem) error {
	if item == nil {
		return nil
	}
	for _, entry := range item.operationEntries() {
		opPtr := ptr + entry.pointerSuffix
		visit := OperationVisit{
			Container: container,
			Key:       key,
			Method:    entry.method,
			PathItem:  item,
			Operation: entry.operation,
		}
		if err := w.fn(opPtr, visit); err != nil {
			return err
		}
		callbacks := entry.operation.Callbacks
		for _, name := range slices.Sorted(maps.Keys(callbacks)) {
			if cbr := callbacks[name]; cbr != nil && cbr.Value != nil {
				if err := w.callback(opPtr+"/callbacks/"+escapeRefString(name), cbr.Value); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (w *operationWalker) callback(ptr string, cb *Callback) error {
	if _, ok := w.seenCallbacks[cb]; ok {
		return nil
	}
	w.seenCallbacks[cb] = struct{}{}
	items := cb.Map()
	for _, expr := range slices.Sorted(maps.Keys(items)) {
		if err := w.pathItem(ptr+"/"+escapeRefString(expr), OperationInCallbacks, expr, items[expr]); err != nil {
			return err
		}
	}
	return nil
}
