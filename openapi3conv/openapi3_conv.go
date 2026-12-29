package openapi3conv

import (
	"fmt"
	"io"

	"github.com/getkin/kin-openapi/openapi3"
)

// latestTargetVersion is the OpenAPI version string written into doc.OpenAPI
// after canonicalization. Always the latest 3.x patch release the package
// knows about; bump when a new minor lands. The OAI guarantees strict
// compatibility for 3.x going forward (3.2.x, 3.3.x, ...), so a tool that
// handles 3.1 correctly handles later 3.x versions correctly too.
const latestTargetVersion = "3.2.1"

// Option configures an Upgrade pass. See WithWriter.
type Option func(*upgradeOptions)

// upgradeOptions is the internal carrier for Option functions. Kept private
// so the surface stays small and additive — new options are added by
// introducing a new WithX function.
type upgradeOptions struct {
	verbose io.Writer
}

// WithWriter routes one debug line per applied rewrite to w.
func WithWriter(w io.Writer) Option {
	return func(o *upgradeOptions) { o.verbose = w }
}

// Upgrade canonicalizes doc into the latest 3.x representation in place.
//
// The schema-level rewrites the walker applies (nullable → type array,
// boolean exclusive bounds → numeric, example → examples) are idempotent
// and convergent on the 3.1+ form. Calling Upgrade on an already-3.1 (or
// later) document is a no-op aside from the version string bump.
//
// Cross-major upgrades (3 → 4 if/when v4 ships) are not handled here; that
// belongs in a dedicated package mirroring the openapi2conv pattern.
//
// doc must be Validate()'d before calling Upgrade; passing an invalid
// document is undefined behaviour.
func Upgrade(doc *openapi3.T, opts ...Option) {
	if doc == nil {
		return
	}

	o := upgradeOptions{}
	for _, apply := range opts {
		apply(&o)
	}

	r := &rewriter{opts: o}
	_ = doc.WalkSchemas(r.rewrite) // rewrite never fails

	if doc.OpenAPI != latestTargetVersion {
		r.logf("openapi: %s -> %s", doc.OpenAPI, latestTargetVersion)
		doc.OpenAPI = latestTargetVersion
	}
}

// UpgradeSchema canonicalizes a single schema (and its descendants) in place.
// Exposed for callers that need to upgrade a sub-tree rather than a full
// document — e.g., a diff tool comparing isolated schemas.
func UpgradeSchema(s *openapi3.Schema) {
	if s == nil {
		return
	}
	r := &rewriter{}
	_ = openapi3.NewSchemaRef("", s).WalkSubtree(r.rewrite) // rewrite never fails
}

// rewriter applies the schema-level rewrites and carries the verbose output.
type rewriter struct {
	opts upgradeOptions
}

func (r *rewriter) logf(format string, args ...any) {
	if r.opts.verbose == nil {
		return
	}
	fmt.Fprintf(r.opts.verbose, format, args...)
	fmt.Fprintln(r.opts.verbose)
}

// rewrite is an openapi3.WalkSchemasFunc that rewrites one schema in place.
// Order doesn't matter, the transformations are independent.
func (r *rewriter) rewrite(_ string, sr *openapi3.SchemaRef) error {
	r.rewriteNullable(sr.Value)
	r.rewriteExclusiveBounds(sr.Value)
	r.rewriteExample(sr.Value)
	return nil
}

// rewriteNullable converts `nullable: true` into a type-array form.
//
//   - With a non-empty Type: append "null" (deduped).
//   - Without a Type: drop nullable; the spec then accepts any type (no Type
//     restriction), which subsumes null. This matches the OAI guide's silence
//     on the "no type" edge case while keeping the rewrite lossless.
func (r *rewriter) rewriteNullable(s *openapi3.Schema) {
	if !s.Nullable {
		return
	}
	if !s.Type.IsEmpty() {
		// s.Type may be shared with other schemas: copy it before adding null.
		types := s.Type.Clone()
		types.With(openapi3.TypeNull)
		s.Type = &types
	}
	r.logf("nullable: true -> dropped (Types=%v)", s.Type)
	s.Nullable = false
}

// rewriteExclusiveBounds converts the 3.0 boolean modifier into the 3.1
// numeric form:
//
//	minimum: x, exclusiveMinimum: true   ->  exclusiveMinimum: x  (Min cleared)
//	exclusiveMinimum: false              ->  field dropped (default)
//
// Mirror logic for maximum.
func (r *rewriter) rewriteExclusiveBounds(s *openapi3.Schema) {
	// Lower bound.
	if s.ExclusiveMin.Bool != nil {
		if *s.ExclusiveMin.Bool && s.Min != nil {
			v := *s.Min
			s.ExclusiveMin = openapi3.ExclusiveBound{Value: &v}
			s.Min = nil
			r.logf("exclusiveMinimum: true + minimum: %v -> exclusiveMinimum: %v (numeric)", v, v)
		} else {
			// false, or true without paired minimum — either way, the
			// boolean form has no meaning in 3.1. Drop it.
			s.ExclusiveMin = openapi3.ExclusiveBound{}
			r.logf("exclusiveMinimum: <bool> -> dropped")
		}
	}

	// Upper bound.
	if s.ExclusiveMax.Bool != nil {
		if *s.ExclusiveMax.Bool && s.Max != nil {
			v := *s.Max
			s.ExclusiveMax = openapi3.ExclusiveBound{Value: &v}
			s.Max = nil
			r.logf("exclusiveMaximum: true + maximum: %v -> exclusiveMaximum: %v (numeric)", v, v)
		} else {
			s.ExclusiveMax = openapi3.ExclusiveBound{}
			r.logf("exclusiveMaximum: <bool> -> dropped")
		}
	}
}

// rewriteExample converts the singular `example` field into the plural
// `examples` array on Schema Objects. The plural form is required in 3.1.
//
// Note: `example`/`examples` on Parameter and MediaType objects use a
// different shape (a map of named Example refs in 3.0+ that did not change
// for 3.1) and are not touched here.
func (r *rewriter) rewriteExample(s *openapi3.Schema) {
	if s.Example == nil {
		return
	}
	// Preserve the existing examples array; append to it. Some 3.0 specs
	// do set both example and examples (the latter as a vendor-flavored
	// extension); we keep both.
	s.Examples = append(s.Examples, s.Example)
	s.Example = nil
	r.logf("example: <v> -> examples: [..., <v>]")
}
