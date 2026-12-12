package openapi3

import (
	"fmt"
	"net/url"
	"strings"
)

// A schema's $id identifies a resource, not necessarily a file. Index the
// resources before following references so the target can appear later in the
// document. Only references inside a resource need a base of their own.
type schemaResources struct {
	doc      *T
	location *url.URL
	base     *url.URL
	byID     map[string]*SchemaRef
	bases    map[*SchemaRef]*url.URL
}

func (r *schemaResources) walker() *schemaWalker {
	return &schemaWalker{resources: r, seen: make(map[*Schema]struct{}), seenCallbacks: make(map[*Callback]struct{})}
}

func (r *schemaResources) register(sr *SchemaRef, id string) error {
	u, err := url.Parse(id)
	if err != nil {
		return fmt.Errorf("cannot parse schema $id %q: %w", id, err)
	}
	if u.Fragment != "" {
		return fmt.Errorf("schema $id %q has a non-empty fragment", id)
	}
	base := r.base
	if base == nil {
		base = r.location
	}
	r.base = schemaURI(base, u)
	if r.byID == nil {
		r.byID = make(map[string]*SchemaRef)
		r.bases = make(map[*SchemaRef]*url.URL)
	}
	key := r.base.String()
	if prev := r.byID[key]; prev != nil && prev != sr {
		return fmt.Errorf("duplicate schema $id %q", key)
	}
	r.byID[key] = sr
	return nil
}

func schemaURI(base, ref *url.URL) *url.URL {
	if ref.IsAbs() {
		return ref
	}
	if base == nil {
		base = new(url.URL)
	}
	if base.IsAbs() || strings.HasPrefix(base.Path, "/") {
		return base.ResolveReference(ref)
	}
	// ResolveReference roots relative filenames at /, but the loader also
	// accepts paths relative to the working directory.
	if ref.Host != "" || strings.HasPrefix(ref.Path, "/") {
		return ref
	}
	if ref.Path == "" {
		ref.Path = base.Path
		if ref.RawQuery == "" && !ref.ForceQuery {
			ref.RawQuery = base.RawQuery
		}
	} else {
		dir := strings.HasSuffix(ref.Path, "/")
		ref.Path = defaultJoin(base, ref).Path
		if dir {
			ref.Path += "/"
		}
	}
	return ref
}

// lookup returns the resource and its canonical URI. A URI alone means a
// relative reference changed its destination; two nils leave the ordinary
// document resolver in charge.
func (r *schemaResources) lookup(sr *SchemaRef, location *url.URL) (*SchemaRef, *url.URL, error) {
	if len(r.byID) == 0 {
		return nil, nil, nil
	}
	base := r.bases[sr]
	if base == nil && strings.HasPrefix(sr.Ref, "#") {
		return nil, nil, nil
	}
	ref, err := url.Parse(sr.Ref)
	if err != nil {
		return nil, nil, err
	}
	if base == nil {
		base = location
	}
	uri := schemaURI(base, ref)
	target := r.byID[documentIdentity(uri)]
	if target == nil {
		if base == location || ref.IsAbs() {
			return nil, nil, nil
		}
		// An identifier does not authorize a new network destination.
		if !is_file(uri) {
			if location != nil && location.ResolveReference(ref).String() == uri.String() {
				return nil, nil, nil
			}
			return nil, nil, &DisallowedExternalRefError{Ref: sr.Ref}
		}
		return nil, uri, nil
	}
	if uri.Fragment != "" {
		if !strings.HasPrefix(uri.Fragment, "/") {
			return nil, nil, fmt.Errorf("expected fragment prefix '#/' in URI %q", sr.Ref)
		}
		cursor, err := fragmentDriller(sr.Ref, uri.Fragment)(target)
		if err != nil {
			return nil, nil, err
		}
		var ok bool
		if target, ok = cursor.(*SchemaRef); !ok {
			return nil, nil, fmt.Errorf("bad data in %q (expecting schema)", sr.Ref)
		}
	}
	return target, uri, nil
}
