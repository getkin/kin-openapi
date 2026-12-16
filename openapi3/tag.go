package openapi3

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
)

// Tags contains the tag definitions for an OpenAPI document.
type Tags []*Tag

func (tags Tags) Get(name string) *Tag {
	for _, tag := range tags {
		if tag.Name == name {
			return tag
		}
	}
	return nil
}

// Validate returns an error if Tags does not comply with the OpenAPI spec.
func (tags Tags) Validate(ctx context.Context, opts ...ValidationOption) error {
	ctx = WithValidationOptions(ctx, opts...)
	me := newErrCollector(ctx)

	// Each tag name in the list MUST be unique (OpenAPI Object). Empty names
	// are left to per-tag validation, not flagged as duplicates here.
	seen := make(map[string]*Tag, len(tags))
	hasParents := false

	for _, v := range tags {
		if v == nil {
			v = &Tag{} // equivalent + fails soon after
		}
		if v.Name != "" {
			if _, dup := seen[v.Name]; dup {
				if err := me.emit(&DuplicateTagError{Name: v.Name, Origin: v.Origin}); err != nil {
					return err
				}
			}
			if _, exists := seen[v.Name]; !exists {
				seen[v.Name] = v
			}
		}
		hasParents = hasParents || v.Parent != ""
		wrap := func(e error) error { return &TagValidationError{Name: v.Name, Cause: e} }
		if err := me.emitWrapped(wrap, v.Validate(ctx)); err != nil {
			return err
		}
	}
	if hasParents && getValidationOptions(ctx).isOpenAPI32OrLater {
		// Each tag has at most one parent. Mark each chain as visited so
		// forward references work without repeatedly walking shared parents.
		visited := make(map[string]*Tag, len(seen))
		for _, tag := range tags {
			if tag == nil || tag.Name == "" || seen[tag.Name] != tag || tag.Parent == "" {
				continue
			}
			if _, ok := visited[tag.Name]; ok {
				continue
			}
			for v := tag; v.Parent != ""; {
				if start, ok := visited[v.Name]; ok {
					if start == tag {
						err := &TagValidationError{Name: v.Name, Cause: fmt.Errorf("circular tag parent reference to %q", v.Name)}
						if err := me.emit(err); err != nil {
							return err
						}
					}
					break
				}
				visited[v.Name] = tag
				parent, ok := seen[v.Parent]
				if !ok {
					err := &TagValidationError{Name: v.Name, Cause: fmt.Errorf("parent tag %q does not exist", v.Parent)}
					if err := me.emit(err); err != nil {
						return err
					}
					break
				}
				v = parent
			}
		}
	}
	return me.result()
}

// Tag is specified by the OpenAPI standard.
// See https://github.com/OAI/OpenAPI-Specification/blob/main/versions/3.2.0.md#tag-object
type Tag struct {
	Extensions map[string]any `json:"-" yaml:"-"`
	Origin     *Origin        `json:"-" yaml:"-"`

	Summary      string        `json:"summary,omitempty,case:strict" yaml:"summary,omitempty"` // OpenAPI >=3.2
	Parent       string        `json:"parent,omitempty,case:strict" yaml:"parent,omitempty"`   // OpenAPI >=3.2
	Kind         string        `json:"kind,omitempty,case:strict" yaml:"kind,omitempty"`       // OpenAPI >=3.2
	Name         string        `json:"name,omitempty,case:strict" yaml:"name,omitempty"`
	Description  string        `json:"description,omitempty,case:strict" yaml:"description,omitempty"`
	ExternalDocs *ExternalDocs `json:"externalDocs,omitempty,case:strict" yaml:"externalDocs,omitempty"`
}

// MarshalJSON returns the JSON encoding of Tag.
func (t Tag) MarshalJSON() ([]byte, error) {
	x, err := t.MarshalYAML()
	if err != nil {
		return nil, err
	}
	return json.Marshal(x)
}

// MarshalYAML returns the YAML encoding of Tag.
func (t Tag) MarshalYAML() (any, error) {
	m := make(map[string]any, 6+len(t.Extensions))
	maps.Copy(m, t.Extensions)
	if x := t.Name; x != "" {
		m["name"] = x
	}
	if x := t.Description; x != "" {
		m["description"] = x
	}
	if x := t.Summary; x != "" {
		m["summary"] = x
	}
	if x := t.Parent; x != "" {
		m["parent"] = x
	}
	if x := t.Kind; x != "" {
		m["kind"] = x
	}
	if x := t.ExternalDocs; x != nil {
		m["externalDocs"] = x
	}
	return m, nil
}

// UnmarshalJSON sets Tag to a copy of data.
func (t *Tag) UnmarshalJSON(data []byte) error {
	type TagBis Tag
	var x TagBis
	if err := unmarshalJSON(data, &x); err != nil {
		return unmarshalError(err)
	}
	if err := unmarshalExtensions(data, &x.Extensions); err != nil {
		return unmarshalError(err)
	}
	delete(x.Extensions, "name")
	delete(x.Extensions, "description")
	delete(x.Extensions, "externalDocs")
	delete(x.Extensions, "summary")
	delete(x.Extensions, "parent")
	delete(x.Extensions, "kind")
	if len(x.Extensions) == 0 {
		x.Extensions = nil
	}
	*t = Tag(x)
	return nil
}

// Validate returns an error if Tag does not comply with the OpenAPI spec.
func (t *Tag) Validate(ctx context.Context, opts ...ValidationOption) error {
	ctx = WithValidationOptions(ctx, opts...)
	me := newErrCollector(ctx)

	if !getValidationOptions(ctx).isOpenAPI32OrLater {
		for _, field := range []struct{ name, value string }{
			{"summary", t.Summary},
			{"parent", t.Parent},
			{"kind", t.Kind},
		} {
			if field.value != "" {
				if err := me.emit(errFieldFor32Plus(field.name, t.Origin)); err != nil {
					return err
				}
			}
		}
	}

	if v := t.ExternalDocs; v != nil {
		wrap := func(e error) error { return &SectionValidationError{Section: "external docs", Cause: e} }
		if err := me.emitWrapped(wrap, v.Validate(ctx)); err != nil {
			return err
		}
	}

	return me.finalize(validateExtensions(ctx, t.Extensions, t.Origin))
}
