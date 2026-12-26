package openapi2

import (
	"encoding/json"
	"maps"

	"github.com/getkin/kin-openapi/openapi3"
)

type SecurityRequirements []map[string][]string

type SecurityScheme struct {
	Extensions map[string]any `json:"-" yaml:"-"`
	// ScopesExtensions holds the x- fields of the Scopes Object, alongside its scopes.
	ScopesExtensions map[string]any `json:"-" yaml:"-"`

	Ref string `json:"$ref,omitempty,case:strict" yaml:"$ref,omitempty"`

	Description      string            `json:"description,omitempty,case:strict" yaml:"description,omitempty"`
	Type             string            `json:"type,omitempty,case:strict" yaml:"type,omitempty"`
	In               string            `json:"in,omitempty,case:strict" yaml:"in,omitempty"`
	Name             string            `json:"name,omitempty,case:strict" yaml:"name,omitempty"`
	Flow             string            `json:"flow,omitempty,case:strict" yaml:"flow,omitempty"`
	AuthorizationURL string            `json:"authorizationUrl,omitempty,case:strict" yaml:"authorizationUrl,omitempty"`
	TokenURL         string            `json:"tokenUrl,omitempty,case:strict" yaml:"tokenUrl,omitempty"`
	Scopes           map[string]string `json:"scopes,omitempty,case:strict" yaml:"scopes,omitempty"`
	Tags             openapi3.Tags     `json:"tags,omitempty,case:strict" yaml:"tags,omitempty"`
}

// MarshalJSON returns the JSON encoding of SecurityScheme.
func (securityScheme SecurityScheme) MarshalJSON() ([]byte, error) {
	if ref := securityScheme.Ref; ref != "" {
		return json.Marshal(openapi3.Ref{Ref: ref})
	}

	m := make(map[string]any, 10+len(securityScheme.Extensions))
	maps.Copy(m, securityScheme.Extensions)
	if x := securityScheme.Description; x != "" {
		m["description"] = x
	}
	if x := securityScheme.Type; x != "" {
		m["type"] = x
	}
	if x := securityScheme.In; x != "" {
		m["in"] = x
	}
	if x := securityScheme.Name; x != "" {
		m["name"] = x
	}
	if x := securityScheme.Flow; x != "" {
		m["flow"] = x
	}
	if x := securityScheme.AuthorizationURL; x != "" {
		m["authorizationUrl"] = x
	}
	if x := securityScheme.TokenURL; x != "" {
		m["tokenUrl"] = x
	}
	if len(securityScheme.ScopesExtensions) != 0 {
		m["scopes"] = mapWithExtensions[string]{m: securityScheme.Scopes, Extensions: securityScheme.ScopesExtensions}
	} else if len(securityScheme.Scopes) != 0 {
		m["scopes"] = securityScheme.Scopes
	}
	if x := securityScheme.Tags; len(x) != 0 {
		m["tags"] = x
	}
	return json.Marshal(m)
}

// UnmarshalJSON sets SecurityScheme to a copy of data.
func (securityScheme *SecurityScheme) UnmarshalJSON(data []byte) error {
	type Fields SecurityScheme
	type SecuritySchemeBis struct {
		*Fields
		Scopes *scopesObject `json:"scopes,case:strict" yaml:"scopes"`
	}
	var x Fields
	wire := SecuritySchemeBis{Fields: &x}
	if err := unmarshalJSON(data, &wire); err != nil {
		return unmarshalError(err)
	}
	if wire.Scopes != nil {
		x.Scopes = wire.Scopes.m
		x.ScopesExtensions = wire.Scopes.Extensions
	}
	if err := unmarshalJSON(data, &x.Extensions); err != nil {
		return unmarshalError(err)
	}
	delete(x.Extensions, "$ref")
	delete(x.Extensions, "description")
	delete(x.Extensions, "type")
	delete(x.Extensions, "in")
	delete(x.Extensions, "name")
	delete(x.Extensions, "flow")
	delete(x.Extensions, "authorizationUrl")
	delete(x.Extensions, "tokenUrl")
	delete(x.Extensions, "scopes")
	delete(x.Extensions, "tags")
	if len(x.Extensions) == 0 {
		x.Extensions = nil
	}
	*securityScheme = SecurityScheme(x)
	return nil
}
