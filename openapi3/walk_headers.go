package openapi3

import (
	"maps"
	"slices"
)

// HeaderContainer is the part of a document that holds a header.
type HeaderContainer int

const (
	// HeaderInComponents is a header under components.headers.
	HeaderInComponents HeaderContainer = iota
	// HeaderInResponses is a header of a response, declared under an
	// operation or under components.responses.
	HeaderInResponses
	// HeaderInEncodings is a header of an encoding of a media type, in a
	// request body or in a response.
	HeaderInEncodings
)

// HeaderVisit is one header visited by WalkHeaders.
type HeaderVisit struct {
	// Container says which part of the document holds the header, so that a
	// callback can skip the parts it has no use for.
	Container HeaderContainer
	// Name is the name of the header.
	Name string
	// Header is non-nil and Header.Value is non-nil. The callback may modify
	// Header.Value in place.
	Header *HeaderRef
}

// WalkHeadersFunc is called once for each header visited by WalkHeaders.
//
// jsonPointer is the RFC 6901 JSON Pointer of the header within the
// document, e.g. "/components/headers/RateLimit" or
// "/paths/~1pets/get/responses/200/headers/X-Rate-Limit".
//
// Returning a non-nil error aborts the walk and is returned by WalkHeaders.
type WalkHeadersFunc func(jsonPointer string, visit HeaderVisit) error

// WalkHeaders visits every header of the document exactly once, invoking fn
// for each. Maps are visited in sorted key order, so the traversal is
// deterministic.
//
// It covers components.headers, the headers of responses and of the
// encodings of request bodies and responses, under components and under
// every operation that WalkOperations visits. Components are visited first,
// so a header that several places reference is reported at its definition.
func (doc *T) WalkHeaders(fn WalkHeadersFunc) error {
	if doc == nil {
		return nil
	}
	w := headerWalker{fn: fn, seen: make(map[*Header]struct{})}
	if c := doc.Components; c != nil {
		if err := w.headers("/components/headers/", HeaderInComponents, c.Headers); err != nil {
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(c.RequestBodies)) {
			if err := w.requestBody("/components/requestBodies/"+escapeRefString(name), c.RequestBodies[name]); err != nil {
				return err
			}
		}
		for _, name := range slices.Sorted(maps.Keys(c.Responses)) {
			if err := w.response("/components/responses/"+escapeRefString(name), c.Responses[name]); err != nil {
				return err
			}
		}
	}
	return doc.WalkOperations(func(jsonPointer string, visit OperationVisit) error {
		op := visit.Operation
		if err := w.requestBody(jsonPointer+"/requestBody", op.RequestBody); err != nil {
			return err
		}
		if op.Responses == nil {
			return nil
		}
		responses := op.Responses.Map()
		for _, code := range slices.Sorted(maps.Keys(responses)) {
			if err := w.response(jsonPointer+"/responses/"+escapeRefString(code), responses[code]); err != nil {
				return err
			}
		}
		return nil
	})
}

type headerWalker struct {
	fn   WalkHeadersFunc
	seen map[*Header]struct{}
}

func (w *headerWalker) requestBody(ptr string, rbr *RequestBodyRef) error {
	if rbr == nil || rbr.Value == nil {
		return nil
	}
	return w.content(ptr+"/content", rbr.Value.Content)
}

func (w *headerWalker) response(ptr string, rr *ResponseRef) error {
	if rr == nil || rr.Value == nil {
		return nil
	}
	if err := w.headers(ptr+"/headers/", HeaderInResponses, rr.Value.Headers); err != nil {
		return err
	}
	return w.content(ptr+"/content", rr.Value.Content)
}

func (w *headerWalker) content(ptr string, content Content) error {
	for _, mediaType := range slices.Sorted(maps.Keys(content)) {
		media := content[mediaType]
		if media == nil {
			continue
		}
		for _, property := range slices.Sorted(maps.Keys(media.Encoding)) {
			encoding := media.Encoding[property]
			if encoding == nil {
				continue
			}
			prefix := ptr + "/" + escapeRefString(mediaType) + "/encoding/" + escapeRefString(property) + "/headers/"
			if err := w.headers(prefix, HeaderInEncodings, encoding.Headers); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *headerWalker) headers(prefix string, container HeaderContainer, headers Headers) error {
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		hr := headers[name]
		if hr == nil || hr.Value == nil {
			continue
		}
		if _, ok := w.seen[hr.Value]; ok {
			continue
		}
		w.seen[hr.Value] = struct{}{}
		if err := w.fn(prefix+escapeRefString(name), HeaderVisit{Container: container, Name: name, Header: hr}); err != nil {
			return err
		}
	}
	return nil
}
