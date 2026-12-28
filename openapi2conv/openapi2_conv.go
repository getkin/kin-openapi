package openapi2conv

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi3"
)

// ToV3 converts an OpenAPIv2 spec to an OpenAPIv3 spec
func ToV3(doc2 *openapi2.T) (*openapi3.T, error) {
	return ToV3WithLoader(doc2, openapi3.NewLoader(), nil)
}

func ToV3WithLoader(doc2 *openapi2.T, loader *openapi3.Loader, location *url.URL) (*openapi3.T, error) {
	doc3 := &openapi3.T{
		OpenAPI:      "3.0.3",
		Info:         &doc2.Info,
		Components:   &openapi3.Components{},
		Tags:         doc2.Tags,
		Extensions:   stripNonExtensions(doc2.Extensions),
		ExternalDocs: doc2.ExternalDocs,
	}

	if host := doc2.Host; host != "" {
		if strings.Contains(host, "/") {
			err := fmt.Errorf("invalid host %q. This MUST be the host only and does not include the scheme nor sub-paths", host)
			return nil, err
		}
		schemes := doc2.Schemes
		if len(schemes) == 0 {
			schemes = []string{"https"}
		}
		basePath := doc2.BasePath
		if basePath == "" {
			basePath = "/"
		}
		for _, scheme := range schemes {
			u := url.URL{
				Scheme: scheme,
				Host:   host,
				Path:   basePath,
			}
			doc3.AddServer(&openapi3.Server{URL: u.String()})
		}
	} else if basePath := doc2.BasePath; basePath != "" {
		// Swagger 2.0 makes `host` optional, in which case the host serving
		// the documentation is to be used. There is then no host to build an
		// absolute URL from, but `basePath` still applies, and OpenAPI 3
		// allows a relative server URL. Emit the base path on its own rather
		// than dropping it: with no servers the default server URL of "/" is
		// assumed, so `/v1` used to disappear (issue #1284).
		//
		// The path goes through url.URL, as it does when there is a host, so
		// that it is escaped the same way in both cases. Written out as it
		// came, a base path holding a percent-escape or a control character
		// made a server URL that reads back as a different path, or as no
		// path at all because it no longer parses.
		doc3.AddServer(&openapi3.Server{URL: (&url.URL{Path: basePath}).String()})
	}

	doc3.Components.Schemas = make(map[string]*openapi3.SchemaRef)
	if parameters := doc2.Parameters; len(parameters) != 0 {
		doc3.Components.Parameters = make(map[string]*openapi3.ParameterRef)
		doc3.Components.RequestBodies = make(map[string]*openapi3.RequestBodyRef)
		for k, parameter := range parameters {
			v3Parameter, v3RequestBody, v3SchemaMap, err := ToV3Parameter(doc3.Components, parameter, doc2.Consumes)
			switch {
			case err != nil:
				return nil, err
			case v3RequestBody != nil:
				doc3.Components.RequestBodies[k] = v3RequestBody
			case v3SchemaMap != nil:
				for _, v3Schema := range v3SchemaMap {
					doc3.Components.Schemas[k] = v3Schema
				}
			default:
				doc3.Components.Parameters[k] = v3Parameter
			}
		}
	}

	pathsExtensions := stripNonExtensions(maps.Clone(doc2.PathsExtensions))
	if paths := doc2.Paths; len(paths) != 0 || len(pathsExtensions) != 0 {
		doc3.Paths = openapi3.NewPathsWithCapacity(len(paths))
		doc3.Paths.Extensions = pathsExtensions
		for path, pathItem := range paths {
			r, err := ToV3PathItem(doc2, doc3.Components, pathItem, doc2.Consumes)
			if err != nil {
				return nil, err
			}
			doc3.Paths.Set(path, r)
		}
	}

	if responses := doc2.Responses; len(responses) != 0 {
		doc3.Components.Responses = make(openapi3.ResponseBodies, len(responses))
		for k, response := range responses {
			r, err := ToV3Response(response, doc2.Produces)
			if err != nil {
				return nil, err
			}
			doc3.Components.Responses[k] = r
		}
	}

	maps.Copy(doc3.Components.Schemas, ToV3Schemas(doc2.Definitions))

	if m := doc2.SecurityDefinitions; len(m) != 0 {
		doc3SecuritySchemes := make(map[string]*openapi3.SecuritySchemeRef)
		for k, v := range m {
			r, err := ToV3SecurityScheme(v)
			if err != nil {
				return nil, err
			}
			doc3SecuritySchemes[k] = r
		}
		doc3.Components.SecuritySchemes = doc3SecuritySchemes
	}

	doc3.Security = ToV3SecurityRequirements(doc2.Security)

	if err := loader.ResolveRefsIn(doc3, location); err != nil {
		return nil, err
	}

	return doc3, nil
}

func ToV3PathItem(doc2 *openapi2.T, components *openapi3.Components, pathItem *openapi2.PathItem, consumes []string) (*openapi3.PathItem, error) {
	if pathItem == nil {
		return nil, nil
	}
	doc3 := &openapi3.PathItem{
		Extensions: stripNonExtensions(pathItem.Extensions),
	}
	// A path at the document root keeps its JSON Pointer when converted to v3.
	// An external path item may still contain Swagger 2.0 operations and parameters.
	if target, ok := strings.CutPrefix(pathItem.Ref, "#/paths/"); ok && target != "" && !strings.ContainsRune(target, '/') {
		doc3.Ref = pathItem.Ref
	}
	for method, operation := range pathItem.Operations() {
		// The produces of the document applies to an operation declaring
		// none. An empty list clears it.
		if operation.Produces == nil && doc2 != nil {
			inherited := *operation
			inherited.Produces = doc2.Produces
			operation = &inherited
		}
		doc3Operation, err := ToV3Operation(components, pathItem, operation, consumes)
		if err != nil {
			return nil, err
		}
		doc3.SetOperation(method, doc3Operation)
	}
	for _, parameter := range pathItem.Parameters {
		v3Parameter, v3RequestBody, v3Schema, err := ToV3Parameter(components, parameter, consumes)
		switch {
		case err != nil:
			return nil, err
		case v3RequestBody != nil, v3Schema != nil:
			// OpenAPI 3 has no path-level request body: these are applied to
			// every operation of the path item by ToV3Operation.
		default:
			doc3.Parameters = append(doc3.Parameters, v3Parameter)
		}
	}
	return doc3, nil
}

func ToV3Operation(components *openapi3.Components, pathItem *openapi2.PathItem, operation *openapi2.Operation, consumes []string) (*openapi3.Operation, error) {
	if operation == nil {
		return nil, nil
	}
	doc3 := &openapi3.Operation{
		OperationID:  operation.OperationID,
		Summary:      operation.Summary,
		Description:  operation.Description,
		Deprecated:   operation.Deprecated,
		Tags:         operation.Tags,
		Extensions:   stripNonExtensions(operation.Extensions),
		ExternalDocs: operation.ExternalDocs,
	}
	if v := operation.Security; v != nil {
		doc3Security := ToV3SecurityRequirements(*v)
		doc3.Security = &doc3Security
	}

	if len(operation.Consumes) > 0 {
		consumes = operation.Consumes
	}

	reqBodies, formDataSchemas, err := inheritedRequestBodyParams(components, pathItem, operation, consumes)
	if err != nil {
		return nil, err
	}
	for _, parameter := range operation.Parameters {
		v3Parameter, v3RequestBody, v3SchemaMap, err := ToV3Parameter(components, parameter, consumes)
		switch {
		case err != nil:
			return nil, err
		case v3RequestBody != nil:
			reqBodies = append(reqBodies, v3RequestBody)
		case v3SchemaMap != nil:
			maps.Copy(formDataSchemas, v3SchemaMap)
		default:
			doc3.Parameters = append(doc3.Parameters, v3Parameter)
		}
	}
	if doc3.RequestBody, err = onlyOneReqBodyParam(reqBodies, formDataSchemas, components, consumes); err != nil {
		return nil, err
	}

	if responses := operation.Responses; responses != nil {
		doc3.Responses = openapi3.NewResponsesWithCapacity(responses.Len())
		doc3.Responses.Extensions = stripNonExtensions(responses.Extensions)
		for k, response := range responses.Map() {
			responseRef3, err := ToV3Response(response, operation.Produces)
			if err != nil {
				return nil, err
			}
			doc3.Responses.Set(k, responseRef3)
		}
	}
	return doc3, nil
}

// inheritedRequestBodyParams converts the body and formData parameters declared
// on pathItem so that they can be applied to operation. OpenAPI 3 has no
// path-level request body, so a Swagger 2.0 path item declaring one has to push
// it down into each of its operations. Parameters that operation redeclares are
// skipped: Swagger 2.0 lets operations override path-level parameters.
func inheritedRequestBodyParams(components *openapi3.Components, pathItem *openapi2.PathItem, operation *openapi2.Operation, consumes []string) ([]*openapi3.RequestBodyRef, map[string]*openapi3.SchemaRef, error) {
	reqBodies := []*openapi3.RequestBodyRef{}
	formDataSchemas := map[string]*openapi3.SchemaRef{}
	if pathItem == nil {
		return reqBodies, formDataSchemas, nil
	}

	overridden := make(map[string]bool, len(operation.Parameters))
	for _, parameter := range operation.Parameters {
		overridden[parameterIdentity(parameter)] = true
	}

	for _, parameter := range pathItem.Parameters {
		if overridden[parameterIdentity(parameter)] {
			continue
		}
		_, v3RequestBody, v3SchemaMap, err := ToV3Parameter(components, parameter, consumes)
		switch {
		case err != nil:
			return nil, nil, err
		case v3RequestBody != nil:
			reqBodies = append(reqBodies, v3RequestBody)
		case v3SchemaMap != nil:
			maps.Copy(formDataSchemas, v3SchemaMap)
		}
	}
	return reqBodies, formDataSchemas, nil
}

// parameterIdentity returns the key a parameter is known by inside a path item:
// a reference keeps its reference, an inline parameter its location and name.
// A parameter written as null has no identity and overrides nothing.
func parameterIdentity(parameter *openapi2.Parameter) string {
	if parameter == nil {
		return ""
	}
	if parameter.Ref != "" {
		return parameter.Ref
	}
	return parameter.In + " " + parameter.Name
}

func getParameterNameFromOldRef(ref string) string {
	cleanPath := strings.TrimPrefix(ref, "#/parameters/")
	pathSections := strings.SplitN(cleanPath, "/", 1)

	return pathSections[0]
}

func ToV3Parameter(components *openapi3.Components, parameter *openapi2.Parameter, consumes []string) (*openapi3.ParameterRef, *openapi3.RequestBodyRef, map[string]*openapi3.SchemaRef, error) {
	if parameter == nil {
		return nil, nil, nil, nil
	}
	if ref := parameter.Ref; ref != "" {
		if strings.HasPrefix(ref, "#/parameters/") {
			name := getParameterNameFromOldRef(ref)
			if _, ok := components.RequestBodies[name]; ok {
				v3Ref := strings.Replace(ref, "#/parameters/", "#/components/requestBodies/", 1)
				return nil, &openapi3.RequestBodyRef{Ref: v3Ref}, nil, nil
			} else if schema, ok := components.Schemas[name]; ok {
				schemaRefMap := make(map[string]*openapi3.SchemaRef)
				if val, ok := schema.Value.Extensions["x-formData-name"]; ok {
					name = val.(string)
				}
				v3Ref := strings.Replace(ref, "#/parameters/", "#/components/schemas/", 1)
				schemaRefMap[name] = &openapi3.SchemaRef{Ref: v3Ref}
				return nil, nil, schemaRefMap, nil
			}
		}
		return &openapi3.ParameterRef{Ref: ToV3Ref(ref)}, nil, nil, nil
	}

	switch parameter.In {
	case "body":
		result := &openapi3.RequestBody{
			Description: parameter.Description,
			Required:    parameter.Required,
			Extensions:  stripNonExtensions(parameter.Extensions),
		}
		if parameter.Name != "" {
			if result.Extensions == nil {
				result.Extensions = make(map[string]any, 1)
			}
			result.Extensions["x-originalParamName"] = parameter.Name
		}

		if schemaRef := parameter.Schema; schemaRef != nil {
			result.WithSchemaRef(ToV3SchemaRef(schemaRef), consumes)
		}
		return nil, &openapi3.RequestBodyRef{Value: result}, nil, nil

	case "formData":
		format, typ := parameter.Format, parameter.Type
		if typ.Is("file") {
			format, typ = "binary", &openapi3.Types{"string"}
		}
		if parameter.Extensions == nil {
			parameter.Extensions = make(map[string]any, 1)
		}
		parameter.Extensions["x-formData-name"] = parameter.Name
		var required []string
		if parameter.Required {
			required = []string{parameter.Name}
		}
		schemaRef := &openapi3.SchemaRef{Value: &openapi3.Schema{
			Description:     parameter.Description,
			Type:            typ,
			Extensions:      stripNonExtensions(parameter.Extensions),
			Format:          format,
			Enum:            parameter.Enum,
			Min:             parameter.Minimum,
			Max:             parameter.Maximum,
			ExclusiveMin:    openapi3.ExclusiveBound{Bool: boolPtr(parameter.ExclusiveMin)},
			ExclusiveMax:    openapi3.ExclusiveBound{Bool: boolPtr(parameter.ExclusiveMax)},
			MinLength:       parameter.MinLength,
			MaxLength:       parameter.MaxLength,
			Default:         parameter.Default,
			MinItems:        parameter.MinItems,
			MaxItems:        parameter.MaxItems,
			Pattern:         parameter.Pattern,
			AllowEmptyValue: parameter.AllowEmptyValue,
			UniqueItems:     parameter.UniqueItems,
			MultipleOf:      parameter.MultipleOf,
			Required:        required,
		}}
		if parameter.Items != nil {
			schemaRef.Value.Items = ToV3SchemaRef(parameter.Items)
		}

		schemaRefMap := make(map[string]*openapi3.SchemaRef, 1)
		schemaRefMap[parameter.Name] = schemaRef
		return nil, nil, schemaRefMap, nil

	default:
		required := parameter.Required
		if parameter.In == openapi3.ParameterInPath {
			required = true
		}

		var schemaRefRef string
		if schemaRef := parameter.Schema; schemaRef != nil && schemaRef.Ref != "" {
			schemaRefRef = schemaRef.Ref
		}
		result := &openapi3.Parameter{
			In:              parameter.In,
			AllowEmptyValue: parameter.AllowEmptyValue,
			Name:            parameter.Name,
			Description:     parameter.Description,
			Required:        required,
			Extensions:      stripNonExtensions(parameter.Extensions),
			Schema: ToV3SchemaRef(&openapi2.SchemaRef{Value: &openapi2.Schema{
				Type:         parameter.Type,
				Format:       parameter.Format,
				Enum:         parameter.Enum,
				Min:          parameter.Minimum,
				Max:          parameter.Maximum,
				ExclusiveMin: parameter.ExclusiveMin,
				ExclusiveMax: parameter.ExclusiveMax,
				MinLength:    parameter.MinLength,
				MaxLength:    parameter.MaxLength,
				Default:      parameter.Default,
				Items:        parameter.Items,
				MinItems:     parameter.MinItems,
				MaxItems:     parameter.MaxItems,
				Pattern:      parameter.Pattern,
				UniqueItems:  parameter.UniqueItems,
				MultipleOf:   parameter.MultipleOf,
			},
				Ref: schemaRefRef,
			}),
		}
		if parameter.In == openapi3.ParameterInQuery && parameter.Type.Is("array") {
			result.Style, result.Explode = toV3QueryStyle(parameter.CollectionFormat)
		}
		return &openapi3.ParameterRef{Value: result}, nil, nil, nil
	}
}

// toV3QueryStyle maps a query parameter's collectionFormat to the equivalent style and explode.
// A missing collectionFormat is csv, its default in Swagger 2.0.
// tsv has no OpenAPI 3 equivalent.
func toV3QueryStyle(collectionFormat string) (string, *bool) {
	switch collectionFormat {
	case "", "csv":
		return openapi3.SerializationForm, new(false)
	case "ssv":
		return openapi3.SerializationSpaceDelimited, new(false)
	case "pipes":
		return openapi3.SerializationPipeDelimited, new(false)
	case "multi":
		return openapi3.SerializationForm, new(true)
	}
	return "", nil
}

func formDataBody(bodies map[string]*openapi3.SchemaRef, reqs map[string]bool, consumes []string) *openapi3.RequestBodyRef {
	if len(bodies) != len(reqs) {
		panic(`request bodies and them being required must match`)
	}
	requireds := make([]string, 0, len(reqs))
	for propName, req := range reqs {
		if _, ok := bodies[propName]; !ok {
			panic(`request bodies and them being required must match`)
		}
		if req {
			requireds = append(requireds, propName)
		}
	}
	for s, ref := range bodies {
		if ref.Value != nil && len(ref.Value.Required) > 0 {
			ref.Value.Required = nil
			bodies[s] = ref
		}
	}
	slices.Sort(requireds)
	schema := &openapi3.Schema{
		Type:       &openapi3.Types{"object"},
		Properties: bodies,
		Required:   requireds,
	}
	return &openapi3.RequestBodyRef{
		Value: openapi3.NewRequestBody().WithSchema(schema, consumes),
	}
}

func getParameterNameFromNewRef(ref string) string {
	cleanPath := strings.TrimPrefix(ref, "#/components/schemas/")
	pathSections := strings.SplitN(cleanPath, "/", 1)

	return pathSections[0]
}

func onlyOneReqBodyParam(bodies []*openapi3.RequestBodyRef, formDataSchemas map[string]*openapi3.SchemaRef, components *openapi3.Components, consumes []string) (*openapi3.RequestBodyRef, error) {
	if len(bodies) > 1 {
		return nil, errors.New("multiple body parameters cannot exist for the same operation")
	}

	if len(bodies) != 0 && len(formDataSchemas) != 0 {
		return nil, errors.New("body and form parameters cannot exist together for the same operation")
	}

	for _, requestBodyRef := range bodies {
		return requestBodyRef, nil
	}

	if len(formDataSchemas) > 0 {
		formDataParams := make(map[string]*openapi3.SchemaRef, len(formDataSchemas))
		formDataReqs := make(map[string]bool, len(formDataSchemas))
		for formDataName, formDataSchema := range formDataSchemas {
			if formDataSchema.Ref != "" {
				name := getParameterNameFromNewRef(formDataSchema.Ref)
				if schema := components.Schemas[name]; schema != nil && schema.Value != nil {
					if tempName, ok := schema.Value.Extensions["x-formData-name"]; ok {
						name = tempName.(string)
					}
					formDataParams[name] = formDataSchema
					formDataReqs[name] = false
					for _, req := range schema.Value.Required {
						if name == req {
							formDataReqs[name] = true
						}
					}
				}
			} else if formDataSchema.Value != nil {
				formDataParams[formDataName] = formDataSchema
				formDataReqs[formDataName] = false
				for _, req := range formDataSchema.Value.Required {
					if formDataName == req {
						formDataReqs[formDataName] = true
					}
				}
			}
		}

		return formDataBody(formDataParams, formDataReqs, consumes), nil
	}

	return nil, nil
}

func ToV3Response(response *openapi2.Response, produces []string) (*openapi3.ResponseRef, error) {
	if response == nil {
		return nil, nil
	}
	if ref := response.Ref; ref != "" {
		return &openapi3.ResponseRef{Ref: ToV3Ref(ref)}, nil
	}
	result := &openapi3.Response{
		Description: &response.Description,
		Extensions:  stripNonExtensions(response.Extensions),
	}

	// Default to "application/json" if "produces" is not specified.
	if len(produces) == 0 {
		produces = []string{"application/json"}
	}

	if schemaRef := response.Schema; schemaRef != nil {
		schema := ToV3SchemaRef(schemaRef)
		result.Content = make(openapi3.Content, len(produces))
		for _, mime := range produces {
			result.Content[mime] = openapi3.NewMediaType().WithSchemaRef(schema)
		}
	}
	if examples := response.Examples; len(examples) > 0 {
		if result.Content == nil {
			result.Content = make(openapi3.Content, len(examples))
		}
		for mime, example := range examples {
			if result.Content[mime] == nil {
				result.Content[mime] = openapi3.NewMediaType()
			}
			result.Content[mime].Example = example
		}
	}
	if headers := response.Headers; len(headers) > 0 {
		result.Headers = ToV3Headers(headers)
	}
	return &openapi3.ResponseRef{Value: result}, nil
}

func ToV3Headers(defs map[string]*openapi2.Header) openapi3.Headers {
	headers := make(openapi3.Headers, len(defs))
	for name, header := range defs {
		if header == nil {
			headers[name] = nil
			continue
		}
		// On a copy: a header's in and name are dropped on the way to a
		// v3 header, and the document being converted keeps its own.
		h := *header
		h.In = ""
		h.Name = ""
		if ref := h.Ref; ref != "" {
			headers[name] = &openapi3.HeaderRef{Ref: ToV3Ref(ref)}
			continue
		}
		parameter, _, _, _ := ToV3Parameter(nil, &h.Parameter, nil)
		if parameter == nil || parameter.Value == nil {
			headers[name] = nil
			continue
		}
		headers[name] = &openapi3.HeaderRef{Value: &openapi3.Header{
			Parameter: *parameter.Value,
		}}
	}
	return headers
}

func ToV3Schemas(defs map[string]*openapi2.SchemaRef) map[string]*openapi3.SchemaRef {
	schemas := make(map[string]*openapi3.SchemaRef, len(defs))
	for name, schema := range defs {
		schemas[name] = ToV3SchemaRef(schema)
	}
	return schemas
}

func ToV3SchemaRef(schema *openapi2.SchemaRef) *openapi3.SchemaRef {
	if schema == nil {
		return &openapi3.SchemaRef{}
	}

	if ref := schema.Ref; ref != "" {
		return &openapi3.SchemaRef{Ref: ToV3Ref(ref)}
	}

	if schema.Value == nil {
		return &openapi3.SchemaRef{
			Extensions: schema.Extensions,
		}
	}

	v3Schema := &openapi3.Schema{
		Extensions:           maps.Clone(schema.Value.Extensions),
		Type:                 schema.Value.Type,
		Title:                schema.Value.Title,
		Format:               schema.Value.Format,
		Description:          schema.Value.Description,
		Enum:                 schema.Value.Enum,
		Default:              schema.Value.Default,
		Example:              schema.Value.Example,
		ExternalDocs:         schema.Value.ExternalDocs,
		UniqueItems:          schema.Value.UniqueItems,
		ExclusiveMin:         openapi3.ExclusiveBound{Bool: boolPtr(schema.Value.ExclusiveMin)},
		ExclusiveMax:         openapi3.ExclusiveBound{Bool: boolPtr(schema.Value.ExclusiveMax)},
		ReadOnly:             schema.Value.ReadOnly,
		WriteOnly:            schema.Value.WriteOnly,
		AllowEmptyValue:      schema.Value.AllowEmptyValue,
		Deprecated:           schema.Value.Deprecated,
		XML:                  schema.Value.XML,
		Min:                  schema.Value.Min,
		Max:                  schema.Value.Max,
		MultipleOf:           schema.Value.MultipleOf,
		MinLength:            schema.Value.MinLength,
		MaxLength:            schema.Value.MaxLength,
		Pattern:              schema.Value.Pattern,
		MinItems:             schema.Value.MinItems,
		MaxItems:             schema.Value.MaxItems,
		Required:             schema.Value.Required,
		MinProps:             schema.Value.MinProps,
		MaxProps:             schema.Value.MaxProps,
		AllOf:                make(openapi3.SchemaRefs, len(schema.Value.AllOf)),
		Properties:           make(openapi3.Schemas),
		AdditionalProperties: toV3AdditionalProperties(schema.Value.AdditionalProperties),
	}

	if schema.Value.Discriminator != "" {
		v3Schema.Discriminator = &openapi3.Discriminator{
			PropertyName: schema.Value.Discriminator,
		}
	}

	if schema.Value.Items != nil {
		v3Schema.Items = ToV3SchemaRef(schema.Value.Items)
	}
	if schema.Value.Type.Is("file") {
		v3Schema.Format, v3Schema.Type = "binary", &openapi3.Types{"string"}
	}
	for k, v := range schema.Value.Properties {
		v3Schema.Properties[k] = ToV3SchemaRef(v)
	}
	for i, v := range schema.Value.AllOf {
		v3Schema.AllOf[i] = ToV3SchemaRef(v)
	}
	if val, ok := v3Schema.Extensions["x-nullable"]; ok {
		if nullable, valid := val.(bool); valid {
			v3Schema.Nullable = nullable
			delete(v3Schema.Extensions, "x-nullable")
		}
	}

	return &openapi3.SchemaRef{
		Extensions: schema.Extensions,
		Value:      v3Schema,
	}
}

func toV3AdditionalProperties(from openapi3.AdditionalProperties) openapi3.AdditionalProperties {
	return convertAdditionalPropertiesRefs(from, ToV3Ref, false)
}

func fromV3AdditionalProperties(from openapi3.AdditionalProperties) openapi3.AdditionalProperties {
	return convertAdditionalPropertiesRefs(from, FromV3Ref, true)
}

// convertAdditionalPropertiesRefs returns a copy of from in which every
// reference, however deeply nested, is rewritten by convert. The schema of
// additionalProperties is of the same type in both versions, so its references
// are all there is to convert. When stripV3Only is set, the anyOf, oneOf and
// not keywords are dropped at every level: OpenAPI 2.0 does not allow them,
// they were only introduced in OpenAPI 3.
func convertAdditionalPropertiesRefs(from openapi3.AdditionalProperties, convert func(string) string, stripV3Only bool) openapi3.AdditionalProperties {
	return openapi3.AdditionalProperties{
		Has:    from.Has,
		Schema: convertRefsInV3SchemaRef(from.Schema, convert, stripV3Only),
	}
}

func convertRefsInV3SchemaRef(from *openapi3.SchemaRef, convert func(string) string, stripV3Only bool) *openapi3.SchemaRef {
	if from == nil {
		return nil
	}
	to := *from
	if to.Ref != "" {
		// The target is converted where it is defined. Walking into it
		// would never end on a recursive schema.
		to.Ref = convert(to.Ref)
		return &to
	}
	if to.Value != nil {
		v := *from.Value
		to.Value = &v
		v.Items = convertRefsInV3SchemaRef(v.Items, convert, stripV3Only)
		if stripV3Only {
			v.Not = nil
			v.AnyOf = nil
			v.OneOf = nil
		} else {
			v.Not = convertRefsInV3SchemaRef(v.Not, convert, stripV3Only)
			v.AnyOf = convertRefsInV3SchemaRefs(v.AnyOf, convert, stripV3Only)
			v.OneOf = convertRefsInV3SchemaRefs(v.OneOf, convert, stripV3Only)
		}
		v.AllOf = convertRefsInV3SchemaRefs(v.AllOf, convert, stripV3Only)
		if v.Properties != nil {
			properties := make(openapi3.Schemas, len(v.Properties))
			for name, property := range v.Properties {
				properties[name] = convertRefsInV3SchemaRef(property, convert, stripV3Only)
			}
			v.Properties = properties
		}
		v.AdditionalProperties = convertAdditionalPropertiesRefs(v.AdditionalProperties, convert, stripV3Only)
	}
	return &to
}

func convertRefsInV3SchemaRefs(from openapi3.SchemaRefs, convert func(string) string, stripV3Only bool) openapi3.SchemaRefs {
	if from == nil {
		return nil
	}
	to := make(openapi3.SchemaRefs, len(from))
	for i, schemaRef := range from {
		to[i] = convertRefsInV3SchemaRef(schemaRef, convert, stripV3Only)
	}
	return to
}

var ref2To3 = map[string]string{
	"#/definitions/": "#/components/schemas/",
	"#/responses/":   "#/components/responses/",
	"#/parameters/":  "#/components/parameters/",
}

func ToV3Ref(ref string) string {
	for old, new := range ref2To3 {
		if strings.HasPrefix(ref, old) {
			ref = strings.Replace(ref, old, new, 1)
		}
	}
	return ref
}

func FromV3Ref(ref string) string {
	for new, old := range ref2To3 {
		if strings.HasPrefix(ref, old) {
			ref = strings.Replace(ref, old, new, 1)
		} else if strings.HasPrefix(ref, "#/components/requestBodies/") {
			ref = strings.Replace(ref, "#/components/requestBodies/", "#/parameters/", 1)
		}
	}
	return ref
}

func ToV3SecurityRequirements(requirements openapi2.SecurityRequirements) openapi3.SecurityRequirements {
	if requirements == nil {
		return nil
	}
	result := make(openapi3.SecurityRequirements, len(requirements))
	for i, item := range requirements {
		result[i] = item
	}
	return result
}

func ToV3SecurityScheme(securityScheme *openapi2.SecurityScheme) (*openapi3.SecuritySchemeRef, error) {
	if securityScheme == nil {
		return nil, nil
	}
	result := &openapi3.SecurityScheme{
		Description: securityScheme.Description,
		Extensions:  stripNonExtensions(securityScheme.Extensions),
	}
	switch securityScheme.Type {
	case "basic":
		result.Type = "http"
		result.Scheme = "basic"
	case "apiKey":
		result.Type = "apiKey"
		result.In = securityScheme.In
		result.Name = securityScheme.Name
	case "oauth2":
		result.Type = "oauth2"
		flows := &openapi3.OAuthFlows{}
		result.Flows = flows
		scopesMap := make(map[string]string)
		maps.Copy(scopesMap, securityScheme.Scopes)
		flow := &openapi3.OAuthFlow{
			AuthorizationURL: securityScheme.AuthorizationURL,
			TokenURL:         securityScheme.TokenURL,
			Scopes:           scopesMap,
		}
		switch securityScheme.Flow {
		case "implicit":
			flows.Implicit = flow
		case "accessCode":
			flows.AuthorizationCode = flow
		case "password":
			flows.Password = flow
		case "application":
			flows.ClientCredentials = flow
		default:
			return nil, fmt.Errorf("unsupported flow %q", securityScheme.Flow)
		}
	}
	return &openapi3.SecuritySchemeRef{
		Ref:   ToV3Ref(securityScheme.Ref),
		Value: result,
	}, nil
}

// FromV3 converts an OpenAPIv3 spec to an OpenAPIv2 spec
func FromV3(doc3 *openapi3.T) (*openapi2.T, error) {
	// A document need not declare components.
	components := doc3.Components
	if components == nil {
		components = &openapi3.Components{}
	}
	doc2Responses, err := FromV3Responses(components.Responses, components)
	if err != nil {
		return nil, err
	}
	schemas, parameters := FromV3Schemas(components.Schemas, components)
	doc2 := &openapi2.T{
		Swagger:      "2.0",
		Info:         *doc3.Info,
		Definitions:  schemas,
		Parameters:   parameters,
		Responses:    doc2Responses,
		Tags:         doc3.Tags,
		Extensions:   stripNonExtensions(doc3.Extensions),
		ExternalDocs: doc3.ExternalDocs,
	}

	isHTTPS := false
	isHTTP := false
	servers := doc3.Servers
	for i, server := range servers {
		parsedURL, err := url.Parse(server.URL)
		if err != nil {
			// A URL that does not parse is still the only thing said about
			// where the API lives, and basePath is the one field of the two
			// that can hold it as it was written. Dropping it lost the server
			// altogether, and converting back then produced no server at all.
			if i == 0 {
				doc2.BasePath = server.URL
			}
			continue
		}
		switch parsedURL.Scheme {
		case "https":
			isHTTPS = true
		case "http":
			isHTTP = true
		}
		// The first server is assumed to provide the base path
		if i == 0 {
			doc2.Host = parsedURL.Host
			doc2.BasePath = parsedURL.Path
		}
	}

	if isHTTPS {
		doc2.Schemes = append(doc2.Schemes, "https")
	}
	if isHTTP {
		doc2.Schemes = append(doc2.Schemes, "http")
	}

	if doc3.Paths != nil {
		doc2.PathsExtensions = stripNonExtensions(maps.Clone(doc3.Paths.Extensions))
	}
	for path, pathItem := range doc3.Paths.Map() {
		if pathItem == nil {
			continue
		}
		doc2.AddOperation(path, "GET", nil)
		addPathExtensions(doc2, path, stripNonExtensions(pathItem.Extensions))
		for method, operation := range pathItem.Operations() {
			if operation == nil {
				continue
			}
			if err := checkV2Method(method); err != nil {
				return nil, fmt.Errorf("path %q: %w", path, err)
			}
			doc2Operation, err := FromV3Operation(doc3, operation)
			if err != nil {
				return nil, err
			}
			doc2.AddOperation(path, method, doc2Operation)
		}
		params := openapi2.Parameters{}
		for _, param := range pathItem.Parameters {
			p, err := FromV3Parameter(param, components)
			if err != nil {
				return nil, err
			}
			params = append(params, p)
		}
		slices.SortFunc(params, compareParameters)
		doc2.Paths[path].Parameters = params
	}

	for name, param := range components.Parameters {
		if doc2.Parameters[name], err = FromV3Parameter(param, components); err != nil {
			return nil, err
		}
	}

	for name, requestBodyRef := range components.RequestBodies {
		bodyOrRefParameters, formDataParameters, consumes, err := fromV3RequestBodies(name, requestBodyRef, components)
		if err != nil {
			return nil, err
		}
		if len(formDataParameters) != 0 {
			for _, param := range formDataParameters {
				doc2.Parameters[param.Name] = param
			}
		} else if len(bodyOrRefParameters) != 0 {
			for _, param := range bodyOrRefParameters {
				doc2.Parameters[name] = param
			}
		}

		if len(consumes) != 0 {
			doc2.Consumes = consumesToArray(consumes)
		}
	}

	if m := components.SecuritySchemes; m != nil {
		doc2SecuritySchemes := make(map[string]*openapi2.SecurityScheme)
		for id, securityScheme := range m {
			v, err := FromV3SecurityScheme(securityScheme)
			if err != nil {
				return nil, err
			}
			doc2SecuritySchemes[id] = v
		}
		doc2.SecurityDefinitions = doc2SecuritySchemes
	}
	doc2.Security = FromV3SecurityRequirements(doc3.Security)

	return doc2, nil
}

func consumesToArray(consumes map[string]struct{}) []string {
	consumesArr := make([]string, 0, len(consumes))
	for key := range consumes {
		consumesArr = append(consumesArr, key)
	}
	slices.Sort(consumesArr)
	return consumesArr
}

func fromV3RequestBodies(name string, requestBodyRef *openapi3.RequestBodyRef, components *openapi3.Components) (
	bodyOrRefParameters openapi2.Parameters,
	formParameters openapi2.Parameters,
	consumes map[string]struct{},
	err error,
) {
	if ref := requestBodyRef.Ref; ref != "" && isSharedBodyParameter(requestBodyRef.Value) {
		bodyOrRefParameters = append(bodyOrRefParameters, &openapi2.Parameter{Ref: FromV3Ref(ref)})
		return
	}

	// Only select one formData or request body for an individual requestBody as OpenAPI 2 does not support multiples
	if requestBodyRef.Value != nil {
		for contentType, mediaType := range requestBodyRef.Value.Content {
			if consumes == nil {
				consumes = make(map[string]struct{})
			}
			consumes[contentType] = struct{}{}
			if isFormContentType(contentType) {
				formParameters = FromV3RequestBodyFormData(mediaType)
				continue
			}

			paramName := name
			if originalName, ok := requestBodyRef.Value.Extensions["x-originalParamName"]; ok {
				paramName = originalName.(string)
			}

			var r *openapi2.Parameter
			if r, err = FromV3RequestBody(paramName, requestBodyRef, mediaType, components); err != nil {
				return
			}

			bodyOrRefParameters = append(bodyOrRefParameters, r)
		}
	}
	return
}

// isSharedBodyParameter reports whether FromV3 keeps a request body from
// components as one parameter under the body's name, which operations can refer
// to. It doesn't when the body is a form, as each of its fields is a parameter
// of its own, or when the body has no content.
func isSharedBodyParameter(body *openapi3.RequestBody) bool {
	if body == nil {
		return true
	}
	var hasOtherContent bool
	for contentType, mediaType := range body.Content {
		if !isFormContentType(contentType) {
			hasOtherContent = true
		} else if mediaType != nil && mediaType.Schema != nil && mediaType.Schema.Value != nil &&
			len(mediaType.Schema.Value.Properties) != 0 {
			return false
		}
	}
	return hasOtherContent
}

func isFormContentType(contentType string) bool {
	return contentType == "application/x-www-form-urlencoded" || contentType == "multipart/form-data"
}

func FromV3Schemas(schemas map[string]*openapi3.SchemaRef, components *openapi3.Components) (map[string]*openapi2.SchemaRef, map[string]*openapi2.Parameter) {
	v2Defs := make(map[string]*openapi2.SchemaRef)
	v2Params := make(map[string]*openapi2.Parameter)
	for name, schema := range schemas {
		schemaConv, parameterConv := FromV3SchemaRef(schema, components)
		if schemaConv != nil {
			v2Defs[name] = schemaConv
		} else if parameterConv != nil {
			if parameterConv.Name == "" {
				parameterConv.Name = name
			}
			v2Params[name] = parameterConv
		}
	}
	return v2Defs, v2Params
}

func FromV3SchemaRef(schema *openapi3.SchemaRef, components *openapi3.Components) (*openapi2.SchemaRef, *openapi2.Parameter) {
	// A media type need not carry a schema.
	if schema == nil {
		return nil, nil
	}
	if ref := schema.Ref; ref != "" {
		// FromV3RequestBodyFormData (and other recursive call sites in
		// this file) pass components=nil when recursing into array
		// items and nested refs. Without guarding, components.Schemas
		// nil-derefs before we even have a chance to look up the
		// component, so a ref like '#/components/schemas/CreateEmbeddingRequest'
		// inside an array schema crashes the converter (#1062).
		// Treat a missing components table the same as 'the target
		// schema is not known locally': emit a plain $ref and move on.
		name := getParameterNameFromNewRef(ref)
		if components != nil {
			if val, ok := components.Schemas[name]; ok && val != nil && val.Value != nil {
				if val.Value.Format == "binary" {
					v2Ref := strings.Replace(ref, "#/components/schemas/", "#/parameters/", 1)
					return nil, &openapi2.Parameter{Ref: v2Ref}
				}
			}
		}

		// OpenAPI 2 can only point at its definitions: a reference into any
		// other part of the document, e.g. the schema of a request body
		// under #/components/requestBodies, would dangle once converted, so
		// the schema it resolves to is inlined. References to other
		// documents are left alone.
		if schema.Value == nil || !strings.HasPrefix(ref, "#/") || strings.HasPrefix(ref, "#/components/schemas/") {
			return &openapi2.SchemaRef{Ref: FromV3Ref(ref)}, nil
		}
		schema = &openapi3.SchemaRef{Value: schema.Value, Extensions: schema.Extensions}
	}
	if schema.Value == nil {
		return &openapi2.SchemaRef{
			Extensions: schema.Extensions,
		}, nil
	}

	if schema.Value != nil {
		if schema.Value.Type.Is("string") && schema.Value.Format == "binary" {
			paramType := &openapi3.Types{"file"}

			value := schema.Value.Extensions["x-formData-name"]
			originalName, _ := value.(string)
			required := slices.Contains(schema.Value.Required, originalName)
			return nil, &openapi2.Parameter{
				In:           "formData",
				Name:         originalName,
				Description:  schema.Value.Description,
				Type:         paramType,
				Enum:         schema.Value.Enum,
				Minimum:      effectiveMin(schema.Value.Min, schema.Value.ExclusiveMin),
				Maximum:      effectiveMax(schema.Value.Max, schema.Value.ExclusiveMax),
				ExclusiveMin: exclusiveBoundToBool(schema.Value.ExclusiveMin),
				ExclusiveMax: exclusiveBoundToBool(schema.Value.ExclusiveMax),
				MinLength:    schema.Value.MinLength,
				MaxLength:    schema.Value.MaxLength,
				Default:      schema.Value.Default,
				// Items:           schema.Value.Items,
				MinItems:        schema.Value.MinItems,
				MaxItems:        schema.Value.MaxItems,
				AllowEmptyValue: schema.Value.AllowEmptyValue,
				UniqueItems:     schema.Value.UniqueItems,
				MultipleOf:      schema.Value.MultipleOf,
				Extensions:      stripNonExtensions(schema.Value.Extensions),
				Required:        required,
			}
		}
	}

	v2Schema := &openapi2.Schema{
		Extensions:           maps.Clone(schema.Value.Extensions),
		Type:                 schema.Value.Type,
		Title:                schema.Value.Title,
		Format:               schema.Value.Format,
		Description:          schema.Value.Description,
		Enum:                 schema.Value.Enum,
		Default:              schema.Value.Default,
		Example:              schema.Value.Example,
		ExternalDocs:         schema.Value.ExternalDocs,
		UniqueItems:          schema.Value.UniqueItems,
		ExclusiveMin:         exclusiveBoundToBool(schema.Value.ExclusiveMin),
		ExclusiveMax:         exclusiveBoundToBool(schema.Value.ExclusiveMax),
		ReadOnly:             schema.Value.ReadOnly,
		WriteOnly:            schema.Value.WriteOnly,
		AllowEmptyValue:      schema.Value.AllowEmptyValue,
		Deprecated:           schema.Value.Deprecated,
		XML:                  schema.Value.XML,
		Min:                  effectiveMin(schema.Value.Min, schema.Value.ExclusiveMin),
		Max:                  effectiveMax(schema.Value.Max, schema.Value.ExclusiveMax),
		MultipleOf:           schema.Value.MultipleOf,
		MinLength:            schema.Value.MinLength,
		MaxLength:            schema.Value.MaxLength,
		Pattern:              schema.Value.Pattern,
		MinItems:             schema.Value.MinItems,
		MaxItems:             schema.Value.MaxItems,
		Required:             schema.Value.Required,
		MinProps:             schema.Value.MinProps,
		MaxProps:             schema.Value.MaxProps,
		Properties:           make(openapi2.Schemas),
		AllOf:                make(openapi2.SchemaRefs, len(schema.Value.AllOf)),
		AdditionalProperties: fromV3AdditionalProperties(schema.Value.AdditionalProperties),
		Discriminator:        fromV3Discriminator(schema.Value),
	}

	if v := schema.Value.Items; v != nil {
		v2Schema.Items = fromV3NonFormSchemaRef(v, components)
	}

	keys := make([]string, 0, len(schema.Value.Properties))
	for k := range schema.Value.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, key := range keys {
		property := fromV3NonFormSchemaRef(schema.Value.Properties[key], components)
		if property != nil {
			v2Schema.Properties[key] = property
		}
	}

	for i, v := range schema.Value.AllOf {
		v2Schema.AllOf[i] = fromV3NonFormSchemaRef(v, components)
	}
	if schema.Value.PermitsNull() {
		if v2Schema.Extensions == nil {
			v2Schema.Extensions = make(map[string]any)
		}
		v2Schema.Extensions["x-nullable"] = true
	}

	return &openapi2.SchemaRef{
		Extensions: schema.Extensions,
		Value:      v2Schema,
	}, nil
}

// fromV3NonFormSchemaRef converts a schema that is not the one of a form field.
// FromV3SchemaRef makes a formData parameter of a binary string, which only a
// form field may become: anywhere else it stays a string of format binary.
func fromV3NonFormSchemaRef(schema *openapi3.SchemaRef, components *openapi3.Components) *openapi2.SchemaRef {
	result, parameter := FromV3SchemaRef(schema, components)
	if parameter == nil {
		return result
	}
	value := schema.Value
	if parameter.Ref != "" {
		value = components.Schemas[getParameterNameFromNewRef(schema.Ref)].Value
		if !value.Type.Is("string") {
			// FromV3Schemas keeps this one as a definition.
			return &openapi2.SchemaRef{Ref: FromV3Ref(schema.Ref)}
		}
	}
	// A binary component has no definition to refer to, so it is written out,
	// without what ToV3 records on the schema of a form field and without the
	// subschemas, which say nothing about a string and may be recursive.
	binary := *value
	binary.Format = ""
	binary.Extensions = formFieldExtensions(value.Extensions)
	binary.Required, binary.Properties, binary.Items, binary.AllOf = nil, nil, nil, nil
	result, _ = FromV3SchemaRef(&openapi3.SchemaRef{Value: &binary}, components)
	result.Value.Format = value.Format
	return result
}

// fromV3Discriminator returns the name of the property that tells the schemas
// built on this one apart, or "" when the discriminator has no counterpart in
// Swagger 2.0. There the property's value is the name of a definition, so a
// mapping can't give a schema another name. And a property that only the
// members of a oneOf or an anyOf have goes away with them. Whether the property
// is required is not checked, as ToV3SchemaRef doesn't either.
func fromV3Discriminator(schema *openapi3.Schema) string {
	discriminator := schema.Discriminator
	if discriminator == nil {
		return ""
	}
	for name, target := range discriminator.Mapping {
		if target.Ref != name && target.Ref != "#/components/schemas/"+name {
			return ""
		}
	}
	if len(schema.OneOf) != 0 || len(schema.AnyOf) != 0 {
		if _, ok := schema.Properties[discriminator.PropertyName]; !ok {
			return ""
		}
	}
	return discriminator.PropertyName
}

func FromV3SecurityRequirements(requirements openapi3.SecurityRequirements) openapi2.SecurityRequirements {
	if requirements == nil {
		return nil
	}
	result := make([]map[string][]string, 0, len(requirements))
	for _, item := range requirements {
		result = append(result, item)
	}
	return result
}

// openapi2Methods are the HTTP methods Swagger 2.0's Path Item Object is able
// to express. Anything else - the OpenAPI 3.2 QUERY field, CONNECT, TRACE, or a
// custom method held in additionalOperations - has no v2 counterpart.
var openapi2Methods = map[string]struct{}{
	http.MethodDelete:  {},
	http.MethodGet:     {},
	http.MethodHead:    {},
	http.MethodOptions: {},
	http.MethodPatch:   {},
	http.MethodPost:    {},
	http.MethodPut:     {},
}

// checkV2Method reports whether an operation registered under method can be
// carried over to a Swagger 2.0 document. Calling openapi2's SetOperation with
// an unsupported method panics, so callers must guard with this first.
func checkV2Method(method string) error {
	if _, ok := openapi2Methods[method]; !ok {
		return fmt.Errorf("unsupported HTTP method %q: it cannot be expressed in OpenAPI 2.0 (Swagger)", method)
	}
	return nil
}

func FromV3PathItem(doc3 *openapi3.T, pathItem *openapi3.PathItem) (*openapi2.PathItem, error) {
	result := &openapi2.PathItem{
		Extensions: stripNonExtensions(pathItem.Extensions),
	}
	for method, operation := range pathItem.Operations() {
		if err := checkV2Method(method); err != nil {
			return nil, err
		}
		r, err := FromV3Operation(doc3, operation)
		if err != nil {
			return nil, err
		}
		result.SetOperation(method, r)
	}
	for _, parameter := range pathItem.Parameters {
		p, err := FromV3Parameter(parameter, doc3.Components)
		if err != nil {
			return nil, err
		}
		result.Parameters = append(result.Parameters, p)
	}
	return result, nil
}

func findNameForRequestBody(operation *openapi3.Operation) string {
nameSearch:
	for _, name := range attemptedBodyParameterNames {
		for _, parameterRef := range operation.Parameters {
			parameter := parameterRef.Value
			if parameter != nil && parameter.Name == name {
				continue nameSearch
			}
		}
		return name
	}
	return ""
}

func FromV3RequestBodyFormData(mediaType *openapi3.MediaType) openapi2.Parameters {
	parameters := openapi2.Parameters{}
	if mediaType == nil || mediaType.Schema == nil || mediaType.Schema.Value == nil {
		// The schema is optional. Without one there are no fields to name.
		return parameters
	}
	schema := mediaType.Schema.Value
	for propName, schemaRef := range schema.Properties {
		if ref := schemaRef.Ref; ref != "" {
			v2Ref := strings.Replace(ref, "#/components/schemas/", "#/parameters/", 1)
			parameters = append(parameters, &openapi2.Parameter{Ref: v2Ref})
			continue
		}
		val := schemaRef.Value
		typ, format := val.Type, val.Format
		if val.Format == "binary" {
			// Swagger 2.0 writes a file upload as type file, which has no
			// format of its own, so the format is spent on naming the type.
			typ, format = &openapi3.Types{"file"}, ""
		}
		// required lists the names of the required properties and belongs to
		// the object holding them, which is where ToV3 puts it. Reading only
		// the property's own list therefore lost the flag on the way back. A
		// document that does carry it on the property is still honoured, as
		// that is how a form field kept in components records it.
		required := slices.Contains(schema.Required, propName) ||
			slices.Contains(val.Required, propName)

		var v2Items *openapi2.SchemaRef
		if val.Items != nil {
			v2Items = fromV3NonFormSchemaRef(val.Items, nil)
		}
		parameter := &openapi2.Parameter{
			Name:         propName,
			Description:  val.Description,
			Type:         typ,
			In:           "formData",
			Extensions:   formFieldExtensions(val.Extensions),
			Enum:         val.Enum,
			ExclusiveMin: exclusiveBoundToBool(val.ExclusiveMin),
			ExclusiveMax: exclusiveBoundToBool(val.ExclusiveMax),
			MinLength:    val.MinLength,
			MaxLength:    val.MaxLength,
			Default:      val.Default,
			Items:        v2Items,
			MinItems:     val.MinItems,
			MaxItems:     val.MaxItems,
			Maximum:      effectiveMax(val.Max, val.ExclusiveMax),
			Minimum:      effectiveMin(val.Min, val.ExclusiveMin),
			Pattern:      val.Pattern,
			Format:       format,
			// CollectionFormat: val.CollectionFormat,
			AllowEmptyValue: val.AllowEmptyValue,
			Required:        required,
			UniqueItems:     val.UniqueItems,
			MultipleOf:      val.MultipleOf,
		}
		parameters = append(parameters, parameter)
	}
	return parameters
}

func FromV3Operation(doc3 *openapi3.T, operation *openapi3.Operation) (*openapi2.Operation, error) {
	if operation == nil {
		return nil, nil
	}
	result := &openapi2.Operation{
		OperationID:  operation.OperationID,
		Summary:      operation.Summary,
		Description:  operation.Description,
		Deprecated:   operation.Deprecated,
		Tags:         operation.Tags,
		Extensions:   stripNonExtensions(operation.Extensions),
		ExternalDocs: operation.ExternalDocs,
	}
	if v := operation.Security; v != nil {
		resultSecurity := FromV3SecurityRequirements(*v)
		result.Security = &resultSecurity
	}
	for _, parameter := range operation.Parameters {
		r, err := FromV3Parameter(parameter, doc3.Components)
		if err != nil {
			return nil, err
		}
		result.Parameters = append(result.Parameters, r)
	}
	if v := operation.RequestBody; v != nil {
		// Find parameter name that we can use for the body
		name := findNameForRequestBody(operation)
		if name == "" {
			return nil, errors.New("could not find a name for request body")
		}

		bodyOrRefParameters, formDataParameters, consumes, err := fromV3RequestBodies(name, v, doc3.Components)
		if err != nil {
			return nil, err
		}
		if len(formDataParameters) != 0 {
			result.Parameters = append(result.Parameters, formDataParameters...)
		} else if len(bodyOrRefParameters) != 0 {
			for _, param := range bodyOrRefParameters {
				result.Parameters = append(result.Parameters, param)
				break // add a single request body
			}

		}

		if len(consumes) != 0 {
			result.Consumes = consumesToArray(consumes)
		}
	}
	slices.SortFunc(result.Parameters, compareParameters)

	if responses := operation.Responses; responses != nil {
		v3Responses := responses.Map()
		resultResponses, err := FromV3Responses(v3Responses, doc3.Components)
		if err != nil {
			return nil, err
		}
		result.Responses = openapi2.NewResponsesWithCapacity(len(resultResponses))
		result.Responses.Extensions = stripNonExtensions(responses.Extensions)
		for k, response := range resultResponses {
			result.Responses.Set(k, response)
		}
		result.Produces = fromV3ResponseExampleProduces(v3Responses, doc3.Components)
	}
	return result, nil
}

func fromV3ResponseExampleProduces(responses map[string]*openapi3.ResponseRef, components *openapi3.Components) []string {
	var mediaTypes map[string]struct{}
	hasJSONSchema := false
	for _, ref := range responses {
		response := responseValueForExamples(ref, components)
		if response == nil {
			continue
		}
		if json := response.Content["application/json"]; json != nil && json.Schema != nil {
			hasJSONSchema = true
		}
		// A response that documents no JSON keeps its schema, so name the
		// media types it is written under: the conversion would otherwise
		// read it back as JSON, the implied default.
		for mime, mediaType := range response.Content {
			if mime == "application/json" || mediaType == nil || mediaType.Schema == nil {
				continue
			}
			if mediaTypes == nil {
				mediaTypes = make(map[string]struct{})
			}
			mediaTypes[mime] = struct{}{}
		}
		for mime := range directResponseExamples(response.Content) {
			if mediaTypes == nil {
				mediaTypes = make(map[string]struct{})
			}
			mediaTypes[mime] = struct{}{}
		}
	}
	// Adding produces for examples must not drop the default JSON MIME type
	// used by a schema. Leave schema-only operations unchanged.
	if mediaTypes != nil && hasJSONSchema {
		mediaTypes["application/json"] = struct{}{}
	}
	return slices.Sorted(maps.Keys(mediaTypes))
}

// responseSchemaMediaType names the media type a Swagger 2 response takes its
// schema from, and returns it. OpenAPI 3 gives a response one schema per media
// type where Swagger 2 gives it a single schema, so one of them has to be
// picked: application/json when it has a schema, as the implied default of a
// document that declares no produces, and otherwise the first media type that
// has one, in a stable order so that conversion stays deterministic.
func responseSchemaMediaType(content openapi3.Content) (string, *openapi3.MediaType) {
	if mediaType := content["application/json"]; mediaType != nil && mediaType.Schema != nil {
		return "application/json", mediaType
	}
	for _, mime := range slices.Sorted(maps.Keys(content)) {
		if mediaType := content[mime]; mediaType != nil && mediaType.Schema != nil {
			return mime, mediaType
		}
	}
	return "", nil
}

// directResponseExamples visits only examples that Swagger can represent
// without choosing an arbitrary member of a named OpenAPI 3 example set.
func directResponseExamples(content openapi3.Content) iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for mime, mediaType := range content {
			if mediaType != nil && mediaType.Example != nil && !yield(mime, mediaType.Example) {
				return
			}
		}
	}
}

func responseValueForExamples(ref *openapi3.ResponseRef, components *openapi3.Components) *openapi3.Response {
	// Document generators can pass unresolved local component references.
	// A chain cannot visit more distinct entries than there are components.
	if ref == nil {
		return nil
	}
	if ref.Value != nil {
		return ref.Value
	}
	if components == nil {
		return nil
	}
	for remaining := len(components.Responses); remaining > 0; remaining-- {
		name, local := strings.CutPrefix(ref.Ref, "#/components/responses/")
		if !local {
			return nil
		}
		ref = components.Responses[name]
		if ref == nil {
			return nil
		}
		if ref.Value != nil {
			return ref.Value
		}
	}
	return nil
}

func FromV3RequestBody(name string, requestBodyRef *openapi3.RequestBodyRef, mediaType *openapi3.MediaType, components *openapi3.Components) (*openapi2.Parameter, error) {
	requestBody := requestBodyRef.Value

	result := &openapi2.Parameter{
		In:          "body",
		Name:        name,
		Description: requestBody.Description,
		Required:    requestBody.Required,
		Extensions:  stripNonExtensions(requestBody.Extensions),
	}

	if mediaType != nil {
		result.Schema = fromV3NonFormSchemaRef(mediaType.Schema, components)
	}
	return result, nil
}

func FromV3Parameter(ref *openapi3.ParameterRef, components *openapi3.Components) (*openapi2.Parameter, error) {
	if ref := ref.Ref; ref != "" {
		return &openapi2.Parameter{Ref: FromV3Ref(ref)}, nil
	}
	parameter := ref.Value
	if parameter == nil {
		return nil, nil
	}
	result := &openapi2.Parameter{
		Description:     parameter.Description,
		In:              parameter.In,
		Name:            parameter.Name,
		AllowEmptyValue: parameter.AllowEmptyValue,
		Required:        parameter.Required,
		Extensions:      stripNonExtensions(parameter.Extensions),
	}
	if schemaRef := parameter.Schema; schemaRef != nil {
		schemaRefV2, parameterV2 := FromV3SchemaRef(schemaRef, components)
		if schemaRefV2 == nil {
			if parameter.In == "formData" {
				return parameterV2, nil
			}
			// A binary schema converts to a formData file, which only a
			// request body property may become. Anywhere else the parameter
			// keeps its location and name and stays a binary string.
			return fromV3BinaryParameter(result, schemaRef, components), nil
		}
		if ref := schemaRefV2.Ref; ref != "" {
			result.Schema = &openapi2.SchemaRef{Ref: FromV3Ref(ref)}
			return result, nil
		}
		schema := schemaRefV2.Value
		if schema == nil {
			return result, nil
		}
		result.Type = schema.Type
		result.Format = schema.Format
		result.Enum = schema.Enum
		result.Minimum = schema.Min
		result.Maximum = schema.Max
		result.ExclusiveMin = schema.ExclusiveMin
		result.ExclusiveMax = schema.ExclusiveMax
		result.MinLength = schema.MinLength
		result.MaxLength = schema.MaxLength
		result.Pattern = schema.Pattern
		result.Default = schema.Default
		result.Items = schema.Items
		result.MinItems = schema.MinItems
		result.MaxItems = schema.MaxItems
		result.UniqueItems = schema.UniqueItems
		result.MultipleOf = schema.MultipleOf
		if parameter.In == openapi3.ParameterInQuery && result.Type.Is("array") {
			result.CollectionFormat = fromV3QueryStyle(parameter)
		}
	}
	return result, nil
}

// fromV3BinaryParameter fills result, a parameter outside formData, from its
// binary schema. Swagger 2.0 allows type file only in formData, so the schema
// is kept as a string of format binary.
func fromV3BinaryParameter(result *openapi2.Parameter, schemaRef *openapi3.SchemaRef, components *openapi3.Components) *openapi2.Parameter {
	schema := schemaRef.Value
	if schema == nil && components != nil {
		if val, ok := components.Schemas[getParameterNameFromNewRef(schemaRef.Ref)]; ok && val != nil {
			schema = val.Value
		}
	}
	result.Type = &openapi3.Types{"string"}
	result.Format = "binary"
	if schema == nil {
		return result
	}
	result.Enum = schema.Enum
	result.Minimum = effectiveMin(schema.Min, schema.ExclusiveMin)
	result.Maximum = effectiveMax(schema.Max, schema.ExclusiveMax)
	result.ExclusiveMin = exclusiveBoundToBool(schema.ExclusiveMin)
	result.ExclusiveMax = exclusiveBoundToBool(schema.ExclusiveMax)
	result.MinLength = schema.MinLength
	result.MaxLength = schema.MaxLength
	result.Pattern = schema.Pattern
	result.Default = schema.Default
	return result
}

// fromV3QueryStyle maps a query parameter's style and explode to the equivalent collectionFormat.
// Without them the parameter is style form with explode, the OpenAPI 3 default: that is multi,
// as no collectionFormat would mean csv in Swagger 2.0.
func fromV3QueryStyle(parameter *openapi3.Parameter) string {
	sm, err := parameter.SerializationMethod()
	if err != nil {
		return ""
	}
	switch {
	case sm.Style == openapi3.SerializationForm && sm.Explode:
		return "multi"
	case sm.Style == openapi3.SerializationForm:
		return "csv"
	case sm.Style == openapi3.SerializationSpaceDelimited && !sm.Explode:
		return "ssv"
	case sm.Style == openapi3.SerializationPipeDelimited && !sm.Explode:
		return "pipes"
	}
	return ""
}

func FromV3Responses(responses map[string]*openapi3.ResponseRef, components *openapi3.Components) (map[string]*openapi2.Response, error) {
	v2Responses := make(map[string]*openapi2.Response, len(responses))
	for k, response := range responses {
		r, err := FromV3Response(response, components)
		if err != nil {
			return nil, err
		}
		v2Responses[k] = r
	}
	return v2Responses, nil
}

func FromV3Response(ref *openapi3.ResponseRef, components *openapi3.Components) (*openapi2.Response, error) {
	if ref := ref.Ref; ref != "" {
		return &openapi2.Response{Ref: FromV3Ref(ref)}, nil
	}

	response := ref.Value
	if response == nil {
		return nil, nil
	}
	description := ""
	if desc := response.Description; desc != nil {
		description = *desc
	}
	result := &openapi2.Response{
		Description: description,
		Extensions:  stripNonExtensions(response.Extensions),
	}
	if _, mediaType := responseSchemaMediaType(response.Content); mediaType != nil {
		result.Schema = fromV3NonFormSchemaRef(mediaType.Schema, components)
		// Swagger 2.0 writes a response that is a file as type file.
		if schema := result.Schema; schema != nil && schema.Value != nil && schema.Value.Type.Is("string") && schema.Value.Format == "binary" {
			schema.Value.Type, schema.Value.Format = &openapi3.Types{"file"}, ""
		}
	}
	for mime, example := range directResponseExamples(response.Content) {
		if result.Examples == nil {
			result.Examples = make(map[string]any)
		}
		result.Examples[mime] = example
	}
	if headers := response.Headers; len(headers) > 0 {
		var err error
		if result.Headers, err = FromV3Headers(headers, components); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func FromV3Headers(defs openapi3.Headers, components *openapi3.Components) (map[string]*openapi2.Header, error) {
	headers := make(map[string]*openapi2.Header, len(defs))
	for name, header := range defs {
		// Swagger 2.0 has no reusable headers and a Header Object cannot be a $ref, so inline it.
		if header.Value == nil {
			return nil, fmt.Errorf("unresolved reference %q for header %q", header.Ref, name)
		}
		ref := openapi3.ParameterRef{Value: &header.Value.Parameter}
		parameter, err := FromV3Parameter(&ref, components)
		if err != nil {
			return nil, err
		}
		parameter.In = ""
		parameter.Name = ""
		headers[name] = &openapi2.Header{Parameter: *parameter}
	}
	return headers, nil
}

func FromV3SecurityScheme(ref *openapi3.SecuritySchemeRef) (*openapi2.SecurityScheme, error) {
	securityScheme := ref.Value
	if securityScheme == nil {
		return nil, nil
	}
	result := &openapi2.SecurityScheme{
		Ref:         FromV3Ref(ref.Ref),
		Description: securityScheme.Description,
		Extensions:  stripNonExtensions(securityScheme.Extensions),
	}
	switch securityScheme.Type {
	case "http":
		// Scheme names are case-insensitive (RFC 7235).
		switch strings.ToLower(securityScheme.Scheme) {
		case "basic":
			result.Type = "basic"
		default:
			result.Type = "apiKey"
			result.In = "header"
			result.Name = "Authorization"
		}
	case "apiKey":
		result.Type = "apiKey"
		result.In = securityScheme.In
		result.Name = securityScheme.Name
	case "oauth2":
		result.Type = "oauth2"
		flows := securityScheme.Flows
		if flows != nil {
			var flow *openapi3.OAuthFlow
			// TODO: Is this the right priority? What if multiple defined?
			switch {
			case flows.Implicit != nil:
				result.Flow = "implicit"
				flow = flows.Implicit
				result.AuthorizationURL = flow.AuthorizationURL

			case flows.AuthorizationCode != nil:
				result.Flow = "accessCode"
				flow = flows.AuthorizationCode
				result.AuthorizationURL = flow.AuthorizationURL
				result.TokenURL = flow.TokenURL

			case flows.Password != nil:
				result.Flow = "password"
				flow = flows.Password
				result.TokenURL = flow.TokenURL

			case flows.ClientCredentials != nil:
				result.Flow = "application"
				flow = flows.ClientCredentials
				result.TokenURL = flow.TokenURL

			default:
				return nil, nil
			}

			result.Scopes = make(map[string]string, len(flow.Scopes))
			maps.Copy(result.Scopes, flow.Scopes)
		}
	default:
		return nil, fmt.Errorf("unsupported security scheme type %q", securityScheme.Type)
	}
	return result, nil
}

var attemptedBodyParameterNames = []string{
	"body",
	"requestBody",
}

// stripNonExtensions removes invalid extensions: those not prefixed by "x-" and returns them
// formFieldExtensions returns the extensions of a form field without
// x-formData-name, which names the field for the conversion to OpenAPI 3,
// where the name has nowhere else to live, and is not part of the document
// being converted. A field kept in components keeps the marker, as the
// conversion back reads the name from it.
//
// The map is built fresh rather than filtered in place, so the schema the
// extensions came from keeps its own.
func formFieldExtensions(extensions map[string]any) map[string]any {
	result := make(map[string]any, len(extensions))
	for name, value := range extensions {
		if !strings.HasPrefix(name, "x-") || name == "x-formData-name" {
			continue
		}
		result[name] = value
	}
	return result
}

func stripNonExtensions(extensions map[string]any) map[string]any {
	for extName := range extensions {
		if !strings.HasPrefix(extName, "x-") {
			delete(extensions, extName)
		}
	}
	return extensions
}

func addPathExtensions(doc2 *openapi2.T, path string, extensions map[string]any) {
	if doc2.Paths == nil {
		doc2.Paths = make(map[string]*openapi2.PathItem)
	}
	pathItem := doc2.Paths[path]
	if pathItem == nil {
		pathItem = &openapi2.PathItem{}
		doc2.Paths[path] = pathItem
	}
	pathItem.Extensions = extensions
}

func compareParameters(a, b *openapi2.Parameter) int {
	if c := cmp.Compare(a.Name, b.Name); c != 0 {
		return c
	}
	if c := cmp.Compare(a.In, b.In); c != 0 {
		return c
	}
	return cmp.Compare(a.Ref, b.Ref)
}

// boolPtr returns a pointer to a bool, or nil if the value is false (to avoid storing empty values)
func boolPtr(b bool) *bool {
	if !b {
		return nil
	}
	return &b
}

// exclusiveBoundToBool converts an ExclusiveBound to a bool for OpenAPI 2.0 compatibility
// In OpenAPI 2.0, exclusiveMinimum/exclusiveMaximum are boolean modifiers
func exclusiveBoundToBool(eb openapi3.ExclusiveBound) bool {
	if eb.Bool != nil {
		return *eb.Bool
	}
	// If it's a number (OpenAPI 3.1 style), we return true to indicate exclusivity
	return eb.Value != nil
}

// effectiveMin returns the minimum value for OAS 2.0 conversion, considering ExclusiveBound.
// In OAS 3.1, exclusiveMinimum is a number. In OAS 2.0, it must be in the minimum field.
func effectiveMin(min *float64, eb openapi3.ExclusiveBound) *float64 {
	if min != nil {
		return min
	}
	// If OAS 3.1 style numeric exclusive bound with no minimum, use the bound value as minimum
	return eb.Value
}

// effectiveMax returns the maximum value for OAS 2.0 conversion, considering ExclusiveBound.
func effectiveMax(max *float64, eb openapi3.ExclusiveBound) *float64 {
	if max != nil {
		return max
	}
	return eb.Value
}
