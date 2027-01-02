package openapi3

import (
	"maps"
	"slices"
)

// pathItemWalker visits the path items of a document and their operations:
// those of components.callbacks, then of paths, then of webhooks, each with
// the callbacks of its operations. It is the traversal that WalkSchemas,
// WalkParameters and WalkOperations share, so that they agree on the order,
// on the JSON pointers, and on visiting a callback once.
type pathItemWalker struct {
	// pathItem, if set, is called for each path item, before its operations.
	pathItem func(ptr string, item *PathItem) error
	// operation, if set, is called for each operation, before its callbacks.
	operation func(ptr string, visit OperationVisit) error
	// A callback's operations can list the same callback, so a callback can
	// reach itself.
	seenCallbacks map[*Callback]struct{}
}

func (w *pathItemWalker) document(doc *T) error {
	if w.seenCallbacks == nil {
		w.seenCallbacks = make(map[*Callback]struct{})
	}
	if c := doc.Components; c != nil {
		if err := w.callbacks("/components/callbacks/", c.Callbacks); err != nil {
			return err
		}
	}
	if doc.Paths != nil {
		items := doc.Paths.Map()
		for _, path := range slices.Sorted(maps.Keys(items)) {
			if err := w.item("/paths/"+escapeRefString(path), OperationInPaths, path, items[path]); err != nil {
				return err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Webhooks)) {
		if err := w.item("/webhooks/"+escapeRefString(name), OperationInWebhooks, name, doc.Webhooks[name]); err != nil {
			return err
		}
	}
	return nil
}

func (w *pathItemWalker) item(ptr string, container OperationContainer, key string, item *PathItem) error {
	if item == nil {
		return nil
	}
	if w.pathItem != nil {
		if err := w.pathItem(ptr, item); err != nil {
			return err
		}
	}
	for _, entry := range item.operationEntries() {
		opPtr := ptr + entry.pointerSuffix
		if w.operation != nil {
			visit := OperationVisit{
				Container: container,
				Key:       key,
				Method:    entry.method,
				PathItem:  item,
				Operation: entry.operation,
			}
			if err := w.operation(opPtr, visit); err != nil {
				return err
			}
		}
		if err := w.callbacks(opPtr+"/callbacks/", entry.operation.Callbacks); err != nil {
			return err
		}
	}
	return nil
}

func (w *pathItemWalker) callbacks(prefix string, callbacks Callbacks) error {
	for _, name := range slices.Sorted(maps.Keys(callbacks)) {
		cbr := callbacks[name]
		if cbr == nil || cbr.Value == nil {
			continue
		}
		if _, ok := w.seenCallbacks[cbr.Value]; ok {
			continue
		}
		w.seenCallbacks[cbr.Value] = struct{}{}
		items := cbr.Value.Map()
		for _, expr := range slices.Sorted(maps.Keys(items)) {
			ptr := prefix + escapeRefString(name) + "/" + escapeRefString(expr)
			if err := w.item(ptr, OperationInCallbacks, expr, items[expr]); err != nil {
				return err
			}
		}
	}
	return nil
}
