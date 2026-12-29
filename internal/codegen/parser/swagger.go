package parser

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"
	highbase "github.com/pb33f/libopenapi/datamodel/high/base"
	v2 "github.com/pb33f/libopenapi/datamodel/high/v2"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/pb33f/libopenapi/orderedmap"
)

var versionSegmentPattern = regexp.MustCompile(`^v\d+$`)

// SwaggerParser parses Swagger/OpenAPI documents into the shared codegen IR.
type SwaggerParser struct{}

var _ Parser = (*SwaggerParser)(nil)

// NewSwaggerParser creates a Swagger/OpenAPI parser instance.
func NewSwaggerParser() *SwaggerParser {
	return &SwaggerParser{}
}

// Parse converts Swagger/OpenAPI bytes into the codegen intermediate representation.
func (p *SwaggerParser) Parse(ctx context.Context, data []byte) (*codegen.Spec, error) {
	document, err := libopenapi.NewDocumentWithConfiguration(data, &datamodel.DocumentConfiguration{SkipCircularReferenceCheck: true})
	if err != nil {
		return nil, fmt.Errorf("create swagger document: %w", err)
	}

	specInfo := document.GetSpecInfo()
	if specInfo == nil {
		return nil, fmt.Errorf("inspect swagger document: missing spec info")
	}

	if specInfo.VersionNumeric >= 3 {
		return parseV3Document(document, &swaggerReader{interrupted: ctx.Err})
	}

	return parseV2Document(document, &swaggerReader{interrupted: ctx.Err})
}

// The limits of the parts, which are fields, elements and values, that schemas
// and examples have once every reference is followed. A small document whose
// schemas name each other in turn has more parts than any memory holds. For
// comparison, the description of Kubernetes has 1316 parts in its largest body
// and 50440 in all.
const (
	// maxSchemaParts is for one body or parameter. A body with more is left out,
	// and a parameter with more has no value.
	maxSchemaParts = 50_000
	// maxDocumentParts is for all of them. Past it, the same happens to every
	// body and parameter that follows.
	maxDocumentParts = 2_000_000
)

// swaggerReader reads the operations of one document.
type swaggerReader struct {
	// consumes are the content types of a Swagger 2 document.
	consumes []string
	warnings []string
	// interrupted returns an error once nobody waits for the document.
	interrupted func() error
	// parts is the number of parts built so far.
	parts int
}

// warn reports a part of a request that is not carried over.
func (r *swaggerReader) warn(label string, format string, args ...any) {
	r.warnings = append(r.warnings, label+": "+fmt.Sprintf(format, args...))
}

func parseV2Document(document libopenapi.Document, reader *swaggerReader) (*codegen.Spec, error) {
	model, err := document.BuildV2Model()
	if err != nil {
		return nil, fmt.Errorf("build swagger v2 model: %w", err)
	}

	spec := &codegen.Spec{
		BasePath: model.Model.BasePath,
	}
	if model.Model.Info != nil {
		spec.Title = model.Model.Info.Title
		spec.Version = model.Model.Info.Version
	}

	spec.AuthSchemes = extractAuthSchemes(model.Model.SecurityDefinitions)

	reader.consumes = model.Model.Consumes
	groups, err := reader.extractGroups(model.Model.Paths)
	if err != nil {
		return nil, err
	}
	spec.Groups = groups
	spec.Warnings = reader.warnings

	return spec, nil
}

func parseV3Document(document libopenapi.Document, reader *swaggerReader) (*codegen.Spec, error) {
	model, err := document.BuildV3Model()
	if err != nil {
		return nil, fmt.Errorf("build openapi v3 model: %w", err)
	}

	spec := &codegen.Spec{
		BasePath: basePathFromServers(model.Model.Servers),
	}
	if model.Model.Info != nil {
		spec.Title = model.Model.Info.Title
		spec.Version = model.Model.Info.Version
	}

	if model.Model.Components != nil {
		spec.AuthSchemes = extractAuthSchemesV3(model.Model.Components.SecuritySchemes)
	}

	groups, err := reader.extractGroupsV3(model.Model.Paths)
	if err != nil {
		return nil, err
	}
	spec.Groups = groups
	spec.Warnings = reader.warnings

	return spec, nil
}

// extractAuthSchemes returns the schemes in the order of the source document.
// libopenapi builds them concurrently and keeps them in the order they were
// finished, so that order is not used. A model built without a source document
// keeps its own order.
func extractAuthSchemes(definitions *v2.SecurityDefinitions) []codegen.AuthScheme {
	if definitions == nil || definitions.Definitions == nil {
		return nil
	}

	authSchemes := make([]codegen.AuthScheme, 0)
	for key, scheme := range definitions.Definitions.FromOldest() {
		authSchemes = append(authSchemes, codegen.AuthScheme{
			Key:      key,
			Type:     normalizeAuthType(scheme),
			Name:     scheme.Name,
			Location: scheme.In,
		})
	}

	positions := authSchemePositions(definitions)
	slices.SortStableFunc(authSchemes, func(a, b codegen.AuthScheme) int {
		return cmp.Or(
			cmp.Compare(positions[a.Key].line, positions[b.Key].line),
			cmp.Compare(positions[a.Key].column, positions[b.Key].column),
		)
	})

	return authSchemes
}

// sourcePosition is a place in the source document.
type sourcePosition struct {
	line   int
	column int
}

// authSchemePositions returns the place of every scheme key in the source
// document, and nothing for a model built without one.
func authSchemePositions(definitions *v2.SecurityDefinitions) map[string]sourcePosition {
	source := definitions.GoLow()
	if source == nil {
		return nil
	}

	positions := make(map[string]sourcePosition)
	for key := range source.Definitions.KeysFromOldest() {
		positions[key.Value] = sourcePosition{line: key.KeyNode.Line, column: key.KeyNode.Column}
	}

	return positions
}

func extractAuthSchemesV3(definitions *orderedmap.Map[string, *v3.SecurityScheme]) []codegen.AuthScheme {
	if definitions == nil {
		return nil
	}

	authSchemes := make([]codegen.AuthScheme, 0)
	for key, scheme := range definitions.FromOldest() {
		authSchemes = append(authSchemes, codegen.AuthScheme{
			Key:      key,
			Type:     normalizeAuthTypeV3(scheme),
			Name:     scheme.Name,
			Location: scheme.In,
		})
	}

	return authSchemes
}

func (r *swaggerReader) extractGroups(paths *v2.Paths) ([]codegen.Group, error) {
	if paths == nil || paths.PathItems == nil {
		return nil, nil
	}

	groupIndex := make(map[string]int)
	groups := make([]codegen.Group, 0)

	for path, pathItem := range paths.PathItems.FromOldest() {
		if pathItem == nil {
			continue
		}

		for method, operation := range pathItem.GetOperations().FromOldest() {
			if operation == nil {
				continue
			}

			groupName := groupNameFor(path, operation)
			idx, ok := groupIndex[groupName]
			if !ok {
				groupIndex[groupName] = len(groups)
				groups = append(groups, codegen.Group{Name: groupName})
				idx = len(groups) - 1
			}

			request, err := r.buildRequest(method, path, pathItem, operation)
			if err != nil {
				return nil, fmt.Errorf("build request for %s %s: %w", strings.ToUpper(method), path, err)
			}
			groups[idx].Requests = append(groups[idx].Requests, request)
		}
	}

	if len(groups) == 0 {
		return nil, nil
	}

	return groups, nil
}

func (r *swaggerReader) extractGroupsV3(paths *v3.Paths) ([]codegen.Group, error) {
	if paths == nil || paths.PathItems == nil {
		return nil, nil
	}

	groupIndex := make(map[string]int)
	groups := make([]codegen.Group, 0)

	for path, pathItem := range paths.PathItems.FromOldest() {
		if pathItem == nil {
			continue
		}

		for method, operation := range pathItem.GetOperations().FromOldest() {
			if operation == nil {
				continue
			}

			groupName := groupNameForV3(path, operation)
			idx, ok := groupIndex[groupName]
			if !ok {
				groupIndex[groupName] = len(groups)
				groups = append(groups, codegen.Group{Name: groupName})
				idx = len(groups) - 1
			}

			request, err := r.buildRequestV3(method, path, pathItem, operation)
			if err != nil {
				return nil, fmt.Errorf("build request for %s %s: %w", strings.ToUpper(method), path, err)
			}
			groups[idx].Requests = append(groups[idx].Requests, request)
		}
	}

	if len(groups) == 0 {
		return nil, nil
	}

	return groups, nil
}

func (r *swaggerReader) buildRequest(method string, path string, pathItem *v2.PathItem, operation *v2.Operation) (codegen.Request, error) {
	request := codegen.Request{
		Method:  strings.ToUpper(method),
		Path:    path,
		Name:    requestNameFor(method, path, operation),
		Summary: operation.Summary,
	}

	consumes := operation.Consumes
	if len(consumes) == 0 {
		consumes = r.consumes
	}
	parameters := mergeParameters(pathItem.Parameters, operation.Parameters, func(parameter *v2.Parameter) string {
		return parameterKey(parameter.In, parameter.Name)
	})
	for _, parameter := range parameters {
		if parameter.In != "body" {
			addParameter(&request, buildParameter(parameter))
			continue
		}

		mediaType := requestMediaType(selectMediaType(consumes))
		body, err := r.buildBody(mediaType, parameter.Schema, parameter.Required != nil && *parameter.Required, nil)
		if reason, over := errors.AsType[partsError](err); over {
			r.warn(request.Method+" "+request.Path, "the body is not generated: %s", reason)
			continue
		}
		if err != nil {
			return codegen.Request{}, fmt.Errorf("build body schema: %w", err)
		}
		request.MediaType = mediaType
		if codegen.IsForm(request.MediaType) && body != nil {
			r.addForm(&request, body)
			continue
		}
		request.Body = body
	}
	if form := formMediaType(request.Params, consumes); form != "" {
		request.MediaType = form
	}

	if operation.Responses != nil {
		if operation.Responses.Codes != nil {
			for code, response := range operation.Responses.Codes.FromOldest() {
				request.Responses = append(request.Responses, codegen.Response{
					StatusCode:  code,
					Description: response.Description,
				})
			}
		}
		if operation.Responses.Default != nil {
			request.Responses = append(request.Responses, codegen.Response{
				StatusCode:  "default",
				Description: operation.Responses.Default.Description,
			})
		}
	}

	return request, nil
}

func (r *swaggerReader) buildRequestV3(method string, path string, pathItem *v3.PathItem, operation *v3.Operation) (codegen.Request, error) {
	request := codegen.Request{
		Method:  strings.ToUpper(method),
		Path:    path,
		Name:    requestNameForV3(method, path, operation),
		Summary: operation.Summary,
	}

	parameters := mergeParameters(pathItem.Parameters, operation.Parameters, func(parameter *v3.Parameter) string {
		return parameterKey(parameter.In, parameter.Name)
	})
	for _, parameter := range parameters {
		param, err := r.buildParameterV3(request.Method+" "+request.Path, parameter)
		if err != nil {
			return codegen.Request{}, err
		}
		addParameter(&request, param)
	}

	if operation.RequestBody != nil {
		if err := r.addRequestBodyV3(&request, operation.RequestBody); err != nil {
			return codegen.Request{}, fmt.Errorf("build request body: %w", err)
		}
	}

	if operation.Responses != nil {
		if operation.Responses.Codes != nil {
			for code, response := range operation.Responses.Codes.FromOldest() {
				request.Responses = append(request.Responses, codegen.Response{
					StatusCode:  code,
					Description: response.Description,
				})
			}
		}
		if operation.Responses.Default != nil {
			request.Responses = append(request.Responses, codegen.Response{
				StatusCode:  "default",
				Description: operation.Responses.Default.Description,
			})
		}
	}

	return request, nil
}

// addRequestBodyV3 adds the body of an operation to request: the fields of a form
// as parameters, anything else as a body.
func (r *swaggerReader) addRequestBodyV3(request *codegen.Request, requestBody *v3.RequestBody) error {
	name, mediaType := selectRequestBodyMediaType(requestBody.Content)
	if mediaType == nil {
		return nil
	}
	sources := valueSources{}.addExamples(&highbase.Example{Value: mediaType.Example}, mediaType.Examples)
	if mediaType.Schema == nil && len(sources) == 0 {
		r.warn(request.Method+" "+request.Path, "the body %s has no schema and no example and is not generated", name)
		return nil
	}

	contentType := requestMediaType(name)
	body, err := r.buildBody(contentType, mediaType.Schema, requestBody.Required != nil && *requestBody.Required, sources)
	if reason, over := errors.AsType[partsError](err); over {
		r.warn(request.Method+" "+request.Path, "the body is not generated: %s", reason)
		return nil
	}
	if err != nil {
		return err
	}
	request.MediaType = contentType
	if codegen.IsForm(request.MediaType) {
		r.addForm(request, body)
		return nil
	}
	request.Body = body

	return nil
}

// addForm adds the fields of a form to request as parameters.
func (r *swaggerReader) addForm(request *codegen.Request, form *codegen.BodySchema) {
	label := request.Method + " " + request.Path
	if len(form.Fields) == 0 {
		r.warn(label, "the form has no fields and is not generated")
	}
	for _, field := range form.Fields {
		param := formParam(field)
		if param.Type == "object" {
			r.warn(label, "the form field %q is an object and is not generated", field.Name)
			continue
		}
		request.Params = append(request.Params, param)
	}
}

// formParam returns a field of a form as a parameter. A binary text is a file.
func formParam(field codegen.BodySchema) codegen.Param {
	param := paramOf(field.Name, &field)
	param.In = "formData"
	param.Required = field.Required
	if param.Format == "binary" {
		param.Type, param.Format = "file", ""
	}

	return param
}

// buildBody returns the body of a request. A body that is no JSON and no form is
// one text; without an example, it has a type only when its schema is no object
// and no file.
func (r *swaggerReader) buildBody(mediaType string, proxy *highbase.SchemaProxy, required bool, given valueSources) (*codegen.BodySchema, error) {
	if proxy == nil && (codegen.IsJSON(mediaType) || codegen.IsForm(mediaType)) {
		if len(given) == 0 {
			return nil, nil
		}
		return given.schema("", required, r.newWalk().enter)
	}

	var body *codegen.BodySchema
	if proxy != nil {
		built, err := r.buildBodySchema(proxy, "", required, given...)
		if err != nil {
			return nil, err
		}
		if codegen.IsJSON(mediaType) || codegen.IsForm(mediaType) {
			return built, nil
		}
		body = built
		if schema := proxy.Schema(); schema != nil {
			given = given.addSchema(schema)
		}
	}

	if value := given.scalar(); value.Origin != "" {
		return &codegen.BodySchema{Type: "string", Required: required, Value: value}, nil
	}
	if body == nil || body.Items != nil || body.Type == "object" || body.Type == "array" || body.Format == "binary" {
		return &codegen.BodySchema{Required: required}, nil
	}

	return body, nil
}

// requestMediaType returns the content type a request is sent with, empty for
// JSON. A range of types gives way to one of them.
func requestMediaType(name string) string {
	switch base := codegen.BaseMediaType(name); {
	case base == "application/*+json", codegen.IsJSON(base) && !strings.HasSuffix(base, "+json"):
		return ""
	case base == "text/*":
		return "text/plain"
	case strings.Contains(base, "*"):
		return "application/octet-stream"
	default:
		return strings.TrimSpace(name)
	}
}

// selectMediaType returns the JSON of the content types, or else the first one.
func selectMediaType(names []string) string {
	for _, name := range names {
		if requestMediaType(name) == "" {
			return name
		}
	}
	if len(names) == 0 {
		return ""
	}

	return names[0]
}

// formMediaType returns the content type of a Swagger 2 form, or nothing without
// one. A form is a form whatever consumes says.
func formMediaType(params []codegen.Param, consumes []string) string {
	form := ""
	for _, param := range params {
		if param.In != "formData" {
			continue
		}
		if param.Type == "file" {
			return codegen.MediaTypeMultipart
		}
		form = codegen.MediaTypeForm
	}
	if form != "" && slices.ContainsFunc(consumes, func(name string) bool {
		return codegen.BaseMediaType(name) == codegen.MediaTypeMultipart
	}) {
		return codegen.MediaTypeMultipart
	}

	return form
}

// errRecursiveSchema reports a schema that contains itself.
var errRecursiveSchema = errors.New("recursive schema")

// buildBodySchema returns the tree of a schema, or nil without one. A field that
// repeats a schema it is part of is left out; a schema that is nothing but its
// own repeat has no type.
// given are the values given from outside the schema.
func (r *swaggerReader) buildBodySchema(proxy *highbase.SchemaProxy, name string, required bool, given ...valueSource) (*codegen.BodySchema, error) {
	if proxy == nil {
		return nil, nil
	}

	body, err := r.newWalk().build(proxy, name, required, given)
	if errors.Is(err, errRecursiveSchema) {
		return &codegen.BodySchema{Name: name, Required: required}, nil
	}

	return body, err
}

// schemaWalk builds one body or parameter.
type schemaWalk struct {
	reader *swaggerReader
	// parts is the number of parts built so far, shared by the whole walk.
	parts *int
	// references lead to the current schema.
	references []string
}

func (r *swaggerReader) newWalk() schemaWalk {
	return schemaWalk{reader: r, parts: new(int)}
}

// stopError ends a whole walk, whatever part it was in.
type stopError struct{ error }

func (e stopError) Unwrap() error {
	return e.error
}

// partsError says why a body or a parameter has too many parts to be generated.
type partsError string

func (e partsError) Error() string {
	return string(e)
}

// inPart adds the part to its error. The part where a walk stopped says nothing.
func inPart(name string, err error) error {
	if _, stopped := errors.AsType[stopError](err); stopped {
		return err
	}

	return fmt.Errorf("build %s: %w", name, err)
}

// enter counts one more part. It returns a stopError once nobody waits for the
// result and, with a partsError, past the limits.
func (w schemaWalk) enter() error {
	*w.parts++
	w.reader.parts++
	if err := w.reader.interrupted(); err != nil {
		return stopError{err}
	}
	if *w.parts > maxSchemaParts {
		return stopError{partsError(fmt.Sprintf("the schema or the example has more than %d fields, elements and values with its references followed", maxSchemaParts))}
	}
	if w.reader.parts > maxDocumentParts {
		return stopError{partsError(fmt.Sprintf("the schemas and the examples of the document have more than %d fields, elements and values with their references followed", maxDocumentParts))}
	}

	return nil
}

func (w schemaWalk) build(proxy *highbase.SchemaProxy, name string, required bool, given valueSources) (*codegen.BodySchema, error) {
	if err := w.enter(); err != nil {
		return nil, err
	}
	if proxy.IsReference() {
		reference := proxy.GetReference()
		if slices.Contains(w.references, reference) {
			return nil, errRecursiveSchema
		}
		w.references = append(slices.Clip(w.references), reference)
	}

	schema := proxy.Schema()
	if schema == nil {
		if err := proxy.GetBuildError(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("schema resolved to nil")
	}

	sources := given.addSchema(schema)
	body := &codegen.BodySchema{
		Name:     name,
		Type:     schemaType(schema),
		Format:   schema.Format,
		Required: required,
	}
	if schema.ContentMediaType == "application/octet-stream" {
		body.Format = "binary"
	}
	hasItems := schema.Items != nil && schema.Items.IsA() && schema.Items.A != nil

	switch {
	case schema.Properties != nil:
		return w.buildFields(body, schema, sources)
	case hasItems:
		items, err := w.build(schema.Items.A, "", false, sources.element())
		if err != nil {
			return nil, inPart("array items", err)
		}
		body.Items = items
	case body.Type == "" || body.Type == "object" || body.Type == "array":
		described, err := sources.schema(name, required, w.enter)
		if err != nil {
			return nil, err
		}
		if body.Type == "" || described.Type == body.Type {
			described.Format = body.Format
			return described, nil
		}
	default:
		body.Value = sources.scalar()
		body.Minimum, body.Maximum = numberLimits(schema, body.Type)
	}

	return body, nil
}

// buildFields adds the fields of schema to body.
func (w schemaWalk) buildFields(body *codegen.BodySchema, schema *highbase.Schema, sources valueSources) (*codegen.BodySchema, error) {
	for fieldName, fieldProxy := range schema.Properties.FromOldest() {
		field, err := w.build(fieldProxy, fieldName, slices.Contains(schema.Required, fieldName), sources.field(fieldName))
		if errors.Is(err, errRecursiveSchema) {
			continue
		}
		if err != nil {
			return nil, inPart(fmt.Sprintf("field %q", fieldName), err)
		}
		body.Fields = append(body.Fields, *field)
	}

	return body, nil
}

// numberLimits returns the least and the greatest value of a number. The limits
// an integer must not reach are moved to the next integer.
func numberLimits(schema *highbase.Schema, schemaType string) (*float64, *float64) {
	return numberLimit(schema.Minimum, schema.ExclusiveMinimum, schemaType, 1),
		numberLimit(schema.Maximum, schema.ExclusiveMaximum, schemaType, -1)
}

func numberLimit(limit *float64, exclusive *highbase.DynamicValue[bool, float64], schemaType string, step float64) *float64 {
	excluded := false
	if exclusive != nil {
		if exclusive.IsB() {
			limit, excluded = &exclusive.B, true
		} else {
			excluded = exclusive.A
		}
	}
	if limit == nil || !excluded || schemaType != "integer" {
		return limit
	}
	moved := *limit + step

	return &moved
}

// buildParameterV3 returns a parameter with the type and the value of its schema.
func (r *swaggerReader) buildParameterV3(label string, parameter *v3.Parameter) (codegen.Param, error) {
	sources := valueSources{}.addExamples(&highbase.Example{Value: parameter.Example}, parameter.Examples)
	proxy := parameter.Schema
	if proxy == nil {
		if _, mediaType := selectRequestBodyMediaType(parameter.Content); mediaType != nil {
			sources = sources.addExamples(&highbase.Example{Value: mediaType.Example}, mediaType.Examples)
			proxy = mediaType.Schema
		}
	}

	var schema *codegen.BodySchema
	var err error
	if proxy == nil {
		schema, err = sources.schema("", false, r.newWalk().enter)
	} else {
		schema, err = r.buildBodySchema(proxy, "", false, sources...)
	}
	if reason, over := errors.AsType[partsError](err); over {
		r.warn(label, "the %s parameter %q has no value: %s", parameter.In, parameter.Name, reason)
		schema, err = &codegen.BodySchema{}, nil
	}
	if err != nil {
		return codegen.Param{}, fmt.Errorf("build parameter %q: %w", parameter.Name, err)
	}

	param := paramOf(parameter.Name, schema)
	param.In = parameter.In
	param.Required = parameter.Required != nil && *parameter.Required
	if param.Type == "object" {
		r.warn(label, "the %s parameter %q is an object and has no value", parameter.In, parameter.Name)
	}

	return param, nil
}

// paramOf returns a parameter with the element of the lists of schema.
func paramOf(name string, schema *codegen.BodySchema) codegen.Param {
	for schema.Items != nil {
		schema = schema.Items
	}

	return codegen.Param{
		Name: name, Type: schema.Type, Format: schema.Format, Value: schema.Value, Minimum: schema.Minimum, Maximum: schema.Maximum,
	}
}

// buildParameter returns a Swagger 2 parameter with its type and value.
func buildParameter(parameter *v2.Parameter) codegen.Param {
	param := codegen.Param{
		Name:     parameter.Name,
		In:       parameter.In,
		Type:     parameter.Type,
		Format:   parameter.Format,
		Required: parameter.Required != nil && *parameter.Required,
	}
	schema := &highbase.Schema{Default: parameter.Default, Enum: parameter.Enum}
	schema.Minimum, schema.Maximum = floatOf(parameter.Minimum), floatOf(parameter.Maximum)
	schema.ExclusiveMinimum = exclusiveOf(parameter.ExclusiveMinimum)
	schema.ExclusiveMaximum = exclusiveOf(parameter.ExclusiveMaximum)

	sources := valueSources{}.addSchema(schema)
	for items := parameter.Items; items != nil && param.Type == "array"; items = items.Items {
		param.Type, param.Format = items.Type, items.Format
		sources = sources.element().addSchema(&highbase.Schema{Default: items.Default, Enum: items.Enum})
	}
	param.Value = sources.scalar()
	param.Minimum, param.Maximum = numberLimits(schema, param.Type)

	return param
}

func floatOf(value *int) *float64 {
	if value == nil {
		return nil
	}
	result := float64(*value)

	return &result
}

func exclusiveOf(value *bool) *highbase.DynamicValue[bool, float64] {
	if value == nil {
		return nil
	}

	return &highbase.DynamicValue[bool, float64]{A: *value}
}

// addParameter puts a parameter where it is sent. An Accept or a Content-Type
// without a value is left to the generated code, as OpenAPI says to ignore them.
func addParameter(request *codegen.Request, param codegen.Param) {
	if param.In != "header" {
		request.Params = append(request.Params, param)
		return
	}

	switch strings.ToLower(param.Name) {
	case "accept", "content-type":
		if param.Value.Origin == "" {
			return
		}
	}
	request.Headers = append(request.Headers, codegen.Header{
		Name: param.Name, Type: param.Type, Format: param.Format, Required: param.Required,
		Value: param.Value, Minimum: param.Minimum, Maximum: param.Maximum,
	})
}

// mergeParameters returns the parameters of a path with those of its operation.
// The operation replaces a parameter that key says is the same.
func mergeParameters[P any](shared []*P, own []*P, key func(*P) string) []*P {
	var merged []*P
	positions := make(map[string]int)
	for _, parameter := range slices.Concat(shared, own) {
		if parameter == nil {
			continue
		}
		name := key(parameter)
		if position, found := positions[name]; found {
			merged[position] = parameter
			continue
		}
		positions[name] = len(merged)
		merged = append(merged, parameter)
	}

	return merged
}

// parameterKey tells parameters apart: by their place and name, whose case a
// header does not tell.
func parameterKey(in string, name string) string {
	if in == "header" {
		name = strings.ToLower(name)
	}

	return in + " " + name
}

// selectRequestBodyMediaType returns the JSON of the content, also one with
// parameters, or else the first type.
func selectRequestBodyMediaType(content *orderedmap.Map[string, *v3.MediaType]) (string, *v3.MediaType) {
	if content == nil {
		return "", nil
	}

	for _, mediaTypeName := range []string{"application/json", "application/*+json"} {
		if mediaType, ok := content.Get(mediaTypeName); ok {
			return mediaTypeName, mediaType
		}
	}

	for mediaTypeName, mediaType := range content.FromOldest() {
		if codegen.BaseMediaType(mediaTypeName) == "application/json" {
			return mediaTypeName, mediaType
		}
	}

	for mediaTypeName, mediaType := range content.FromOldest() {
		return mediaTypeName, mediaType
	}

	return "", nil
}

func schemaType(schema *highbase.Schema) string {
	if len(schema.Type) > 0 {
		for _, candidate := range schema.Type {
			if !strings.EqualFold(candidate, "null") {
				return candidate
			}
		}
		return schema.Type[0]
	}
	if schema.Properties != nil {
		return "object"
	}
	if schema.Items != nil && schema.Items.IsA() {
		return "array"
	}
	return ""
}

func normalizeAuthType(scheme *v2.SecurityScheme) string {
	if scheme == nil {
		return ""
	}

	switch strings.ToLower(scheme.Type) {
	case "basic":
		return "basic"
	case "apikey":
		if strings.EqualFold(scheme.In, "header") &&
			strings.EqualFold(scheme.Name, "Authorization") &&
			strings.Contains(strings.ToLower(scheme.Description), "bearer") {
			return "bearer"
		}
		return "apikey"
	default:
		return strings.ToLower(scheme.Type)
	}
}

func normalizeAuthTypeV3(scheme *v3.SecurityScheme) string {
	if scheme == nil {
		return ""
	}

	switch strings.ToLower(scheme.Type) {
	case "apikey":
		return "apikey"
	case "http":
		switch strings.ToLower(scheme.Scheme) {
		case "bearer":
			return "bearer"
		case "basic":
			return "basic"
		}
		return strings.ToLower(scheme.Scheme)
	case "oauth2":
		return "oauth2"
	default:
		return strings.ToLower(scheme.Type)
	}
}

func groupNameFor(path string, operation *v2.Operation) string {
	if operation != nil {
		for _, tag := range operation.Tags {
			if strings.TrimSpace(tag) != "" {
				return codegen.LowerCamel(tag)
			}
		}
	}

	segments := meaningfulSegments(path)
	if len(segments) == 0 {
		return "default"
	}

	return codegen.LowerCamel(segments[0])
}

func groupNameForV3(path string, operation *v3.Operation) string {
	if operation != nil {
		for _, tag := range operation.Tags {
			if strings.TrimSpace(tag) != "" {
				return codegen.LowerCamel(tag)
			}
		}
	}

	segments := meaningfulSegments(path)
	if len(segments) == 0 {
		return "default"
	}

	return codegen.LowerCamel(segments[0])
}

func requestNameFromOperation(method string, path string, operationID string) string {
	if strings.TrimSpace(operationID) != "" {
		return codegen.LowerCamel(operationID)
	}

	segments := meaningfulSegments(path)
	if len(segments) == 0 {
		return codegen.LowerCamel(method + " request")
	}

	words := make([]string, 0, len(segments)+1)
	words = append(words, strings.ToLower(method))
	words = append(words, segments...)

	return codegen.LowerCamel(strings.Join(words, " "))
}

func requestNameFor(method string, path string, operation *v2.Operation) string {
	if operation == nil {
		return requestNameFromOperation(method, path, "")
	}
	return requestNameFromOperation(method, path, operation.OperationId)
}

func requestNameForV3(method string, path string, operation *v3.Operation) string {
	if operation == nil {
		return requestNameFromOperation(method, path, "")
	}
	return requestNameFromOperation(method, path, operation.OperationId)
}

// basePathFromServers returns the path of the first server whose address can be
// read. When none can, as with a variable that has no default in the host, it is
// the first path that stands after a host.
func basePathFromServers(servers []*v3.Server) string {
	unread := ""
	for _, server := range servers {
		if server == nil || strings.TrimSpace(server.URL) == "" {
			continue
		}

		serverURL := strings.TrimSpace(server.URL)
		if server.Variables != nil {
			for name, variable := range server.Variables.FromOldest() {
				serverURL = strings.ReplaceAll(serverURL, "{"+name+"}", variable.Default)
			}
		}
		parsed, err := url.Parse(serverURL)
		if err != nil {
			if strings.HasPrefix(serverURL, "/") {
				return strings.TrimRight(serverURL, "/")
			}
			if unread == "" {
				unread = pathAfterHost(serverURL)
			}
			continue
		}

		if parsed.Path == "" {
			return ""
		}

		path := strings.TrimRight(parsed.Path, "/")
		if path == "" {
			return "/"
		}
		return path
	}

	return unread
}

// pathAfterHost returns the path of an address url.Parse refuses.
func pathAfterHost(address string) string {
	if end := strings.IndexAny(address, "?#"); end >= 0 {
		address = address[:end]
	}
	if _, rest, found := strings.Cut(address, "://"); found {
		address = rest
	}
	_, path, _ := strings.Cut(address, "/")
	if path = strings.TrimRight(path, "/"); path == "" {
		return ""
	}

	return "/" + path
}

func meaningfulSegments(path string) []string {
	parts := strings.Split(path, "/")
	segments := make([]string, 0, len(parts))

	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || strings.HasPrefix(part, "{") || strings.HasPrefix(part, ":") {
			continue
		}

		normalized := strings.ToLower(strings.Trim(part, "/"))
		if normalized == "api" || versionSegmentPattern.MatchString(normalized) {
			continue
		}

		segments = append(segments, part)
	}

	return segments
}
